// TICK-1970, Build 9 (a bug from S87): reading the record types must not run into the API's own rate limit.
// The real WorkflowClient over @nava/sdk and a stubbed server.
import * as React from "react"
import { describe, expect, it } from "vitest"
import { page } from "vitest/browser"
import { createClient } from "@nava/sdk"

import { createWorkflowClient } from "~/admin/workflows/api"
import { BuilderPage } from "~/admin/workflows/BuilderPage"
import { writeBody, FORMAT } from "~/admin/workflows/model"
import { WorkflowsPage } from "~/admin/workflows/WorkflowsPage"
import { fakeApi, ME, renderState } from "./harness"
import { STEP_TYPES } from "./workflows-fake/stepTypes"

const WORDS = { yes: "Yes", no: "No", assignee: "Assignee", requester: "Requester" }
const BODY = writeBody({ format: FORMAT, trigger: { on: "record.created", entity: "type_01" }, start: "", steps: [] })
const DRAFT = `{"key":"a_b","body":${BODY},"layout":null,"name":"Escalation","labels":{},"result_labels":{},"base_version":0}`

const typeKey = (n: number) => `type_${String(n).padStart(2, "0")}`

/** `limited` answers 429 that many times for one type. `open` and `most` count the requests under way. */
function server(opts: { types: number; limited?: { key: string; times: number; after?: number }; once?: string; noDraft?: boolean; delay?: number }) {
  const asked: string[] = []
  const count = { open: 0, most: 0 }
  let refused = 0
  const json = (body: unknown, status = 200, headers: Record<string, string> = {}) => new Response(typeof body === "string" ? body : JSON.stringify(body), { status, headers })
  const api = createClient({
    baseUrl: "http://nava.test",
    getToken: async () => "t",
    fetch: (async (req: Request) => {
      const path = decodeURIComponent(new URL(req.url).pathname).replace("/api/v1/", "")
      asked.push(path)
      count.most = Math.max(count.most, ++count.open)
      try {
        await new Promise((r) => setTimeout(r, opts.delay ?? 2))
        if (path === opts.once && asked.filter((p) => p === path).length === 1) return json({ code: "rate_limited" }, 429, { "Retry-After": "0" })
        if (opts.noDraft && path.endsWith("/draft")) return json({ code: "not_found" }, 404)
        if (path === "workflow-definitions/a_b/versions") return json({ items: [{ version: 1 }] })
        if (path === "workflow-definitions/a_b/versions/1") return json(DRAFT)
        if (path === "me") return json({ ...ME, group_paths: [{ id: "a", path: "admins" }] })
        if (path === "groups") return json({ items: [] })
        if (path === "workflow-step-types") return json({ step_types: STEP_TYPES })
        if (path === "workflow-definitions") return json({ items: [] })
        if (path.endsWith("/draft")) return json(DRAFT, 200, { ETag: '"e1"' })
        if (path === "entity-types") return json({ items: Array.from({ length: opts.types }, (_, i) => ({ key: typeKey(i + 1), name: `Type ${i + 1}` })) })
        if (path === `entity-types/${opts.limited?.key}` && refused < opts.limited!.times) {
          refused++
          return json({ code: "rate_limited" }, 429, { "Retry-After": String(opts.limited!.after ?? 0) })
        }
        return json({ schema: { properties: {} }, fixed_columns: {}, states: {} })
      } finally {
        count.open--
      }
    }) as typeof globalThis.fetch,
  })
  /** The requests for one type each. */
  const reads = () => asked.filter((p) => p.startsWith("entity-types/"))
  return { api, client: createWorkflowClient(api, WORDS), asked, reads, count }
}

const builder = (client: ReturnType<typeof createWorkflowClient>) => renderState(fakeApi().api, <BuilderPage client={client} workflowKey="a_b" onBack={() => {}} />)
const opened = () => expect.element(page.getByRole("heading", { level: 1, name: "Escalation" }), { timeout: 10_000 }).toBeVisible()

describe("reading the record types", () => {
  it("repeats only the request that was refused, after Retry-After, and the builder opens", async () => {
    const { client, reads } = server({ types: 8, limited: { key: "type_03", times: 1, after: 1 } })
    const from = performance.now()
    await builder(client)
    await opened()
    expect(performance.now() - from).toBeGreaterThanOrEqual(1000)
    expect(reads().filter((p) => p === "entity-types/type_03")).toHaveLength(2)
    expect(reads()).toHaveLength(9)
  })

  it("has at most 5 requests open at once with 60 types", async () => {
    const { client, reads, count, asked } = server({ types: 60, delay: 15 })
    await client.recordTypes()
    expect(reads()).toHaveLength(60)
    expect(asked).toHaveLength(62)
    expect(count.most).toBe(5)
  })

  it("gives up after 3 repeats with today's error, and asks for no more types", async () => {
    const { client, reads } = server({ types: 30, limited: { key: "type_01", times: Infinity } })
    await builder(client)
    await expect.element(page.getByText("We couldn't load this draft")).toBeVisible()
    expect(reads().filter((p) => p === "entity-types/type_01")).toHaveLength(4)
    const soFar = reads().length
    await new Promise((r) => setTimeout(r, 300))
    expect(reads()).toHaveLength(soFar)
    expect(soFar).toBeLessThan(33)
  })

  it.each([
    ["the builder", (client: ReturnType<typeof createWorkflowClient>) => <BuilderPage client={client} workflowKey="a_b" onBack={() => {}} />],
    ["the list", (client: ReturnType<typeof createWorkflowClient>) => <WorkflowsPage client={client} onOpen={() => {}} />],
  ])("stops when %s is left", async (_name, ui) => {
    const { client, reads } = server({ types: 60, delay: 40 })
    const screen = await renderState(fakeApi().api, ui(client))
    await expect.poll(() => reads().length).toBeGreaterThan(0)
    await screen.unmount()
    await new Promise((r) => setTimeout(r, 100))
    const soFar = reads().length
    await new Promise((r) => setTimeout(r, 400))
    expect(reads()).toHaveLength(soFar)
    expect(soFar).toBeLessThan(60)
  })

  it("lets the builder reuse the types the list has just loaded, once", async () => {
    const { api, client, reads } = server({ types: 12 })
    const list = await renderState(fakeApi().api, <WorkflowsPage client={client} onOpen={() => {}} />)
    await expect.element(page.getByRole("heading", { level: 1 })).toBeVisible()
    await expect.poll(() => reads().length).toBe(12)
    await new Promise((r) => setTimeout(r, 100))
    await list.unmount()
    // The builder's route makes its own client over the same API.
    const second = await builder(createWorkflowClient(api, WORDS))
    await opened()
    expect(reads()).toHaveLength(12)
    await second.unmount()
    await builder(createWorkflowClient(api, WORDS))
    await opened()
    expect(reads()).toHaveLength(24)
  })

  // Review of PR #1638: with about 50 types the burst is used up before the builder's own first request.
  it.each(["me", "workflow-step-types", "workflow-definitions/a_b/draft"])("repeats %s after one 429, and the builder opens", async (path) => {
    const { client, asked } = server({ types: 3, once: path })
    await builder(client)
    await opened()
    expect(asked.filter((p) => p === path)).toHaveLength(2)
  })

  it.each(["workflow-definitions/a_b/versions", "workflow-definitions/a_b/versions/1"])("with no draft, repeats %s after one 429, and the builder opens", async (path) => {
    const { client, asked } = server({ types: 3, noDraft: true, once: path })
    await builder(client)
    await opened()
    expect(asked.filter((p) => p === path)).toHaveLength(2)
  })

  it.each(["me", "workflow-definitions"])("repeats %s after one 429, and the list opens", async (path) => {
    const { client, asked } = server({ types: 3, once: path })
    await renderState(fakeApi().api, <WorkflowsPage client={client} onOpen={() => {}} />)
    await expect.element(page.getByText("No workflows yet"), { timeout: 5000 }).toBeVisible()
    expect(asked.filter((p) => p === path)).toHaveLength(2)
  })

  it("says nothing about a load that was stopped", async () => {
    const { client } = server({ types: 3, delay: 100 })
    const never = { ...client, list: () => new Promise<never>(() => {}) }
    let swap = () => {}
    function Swapping() {
      const [shown, setShown] = React.useState(client)
      swap = () => setShown(never)
      return <WorkflowsPage client={shown} onOpen={() => {}} />
    }
    await renderState(fakeApi().api, <Swapping />)
    swap()
    await new Promise((r) => setTimeout(r, 500))
    expect(document.body.textContent).not.toContain("load your workflows")
  })
})
