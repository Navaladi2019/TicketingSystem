// TICK-1903 (S87): the real WorkflowClient, over @nava/sdk and a stubbed server.
import { createClient } from "@nava/sdk"
import { describe, expect, it } from "vitest"

import { createWorkflowClient, rawMembers, recordFields } from "~/admin/workflows/api"
import { WorkflowError } from "~/admin/workflows/client"
import { literalText, plainText, readBody, writeBody } from "~/admin/workflows/model"

const BIG = "9007199254740993"
const WORDS = { yes: "Yes", no: "No", assignee: "Assignee", requester: "Requester" }
const BODY = `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"incident"},"start":"step_1","steps":[{"key":"step_1","type":"condition","value":${BIG},"note":"a } , \\" b"}]}`
const DRAFT = `{"key":"a_b","body":${BODY},"layout":null,"name":"Big numbers","labels":{},"result_labels":{},"base_version":2,"version":1,"updated_by":{"id":"u","display_name":null},"updated_at":"2026-01-01T00:00:00Z"}`

type Call = { method: string; path: string; headers: Headers; body: string }
function server(answer: (call: Call) => { status?: number; body?: unknown; etag?: string }) {
  const calls: Call[] = []
  const api = createClient({
    baseUrl: "http://nava.test",
    getToken: async () => "t",
    fetch: (async (req: Request) => {
      const call = { method: req.method, path: decodeURIComponent(new URL(req.url).pathname).replace("/api/v1/", ""), headers: req.headers, body: await req.clone().text() }
      calls.push(call)
      const { status = 200, body = {}, etag } = answer(call)
      return new Response(status === 204 ? null : typeof body === "string" ? body : JSON.stringify(body), { status, headers: etag ? { ETag: etag } : {} })
    }) as typeof globalThis.fetch,
  })
  return { client: createWorkflowClient(api, WORDS), calls }
}
const caught = (work: Promise<unknown>) => work.then(() => expect.unreachable(), (e: unknown) => e as WorkflowError)

describe("the workflow client", () => {
  it("reads and writes a long number as it was written", async () => {
    const { client, calls } = server(() => ({ body: DRAFT, etag: '"e1"' }))
    const { draft, etag } = await client.draft("a_b")
    expect(etag).toBe('"e1"')
    expect(draft).toMatchObject({ body: BODY, name: "Big numbers", base_version: 2 })
    await client.saveDraft("a_b", { ...draft, body: writeBody(readBody(draft.body)) }, etag)
    expect(calls[1]!.body).toContain(`"value":${BIG},`)
    expect(rawMembers(calls[1]!.body).body).toBe(BODY)
    expect(plainText(literalText("x"))).toBe("x")
  })

  it("starts from the live version when there is no draft", async () => {
    const { client } = server(({ path }) => {
      if (path.endsWith("/draft")) return { status: 404, body: { code: "not_found" } }
      if (path.endsWith("/versions")) return { body: { items: [{ version: 4 }] } }
      return { body: `{"key":"a_b","version":4,"body":${BODY},"name":null,"labels":{"step_1":"One"},"result_labels":{},"layout":null}` }
    })
    const { draft, etag } = await client.draft("a_b")
    expect(etag).toBeNull()
    expect(draft).toMatchObject({ body: BODY, name: "a_b", base_version: 4, labels: { step_1: "One" } })
  })

  it("lists every page from the list's own answer, and reads no draft", async () => {
    const summary = { enabled: true, current_version: 0, published_at: null, trigger: null, entity: null, name: null, draft: { base_version: 0 }, failed_runs: null }
    const { client, calls } = server(({ path }) => {
      if (path.endsWith("/draft")) return { status: 429, body: { code: "rate_limited" } }
      return { body: { items: [{ ...summary, key: "a_b" }, { ...summary, key: "c_d", name: "Live", current_version: 3, published_at: "2026-01-01T00:00:00Z", entity: "request", trigger: { on: "record.updated" }, draft: null }] } }
    })
    expect(await client.list()).toEqual([
      { key: "a_b", name: "a_b", trigger: null, enabled: true, has_draft: true, published: null, failed_runs: null },
      { key: "c_d", name: "Live", trigger: { on: "record.updated", entity: "request" }, enabled: true, has_draft: false, published: { version: 3, at: "2026-01-01T00:00:00Z" }, failed_runs: null },
    ])
    expect(calls).toHaveLength(1)
  })

  it("reads the count of failed runs: a number, capped, or none for a draft", async () => {
    const summary = { enabled: true, current_version: 1, published_at: "2026-01-01T00:00:00Z", trigger: null, entity: null, name: null, draft: null }
    const counts = [{ count: 3, not_all_counted: false }, { count: null, not_all_counted: true }, null]
    const { client } = server(() => ({ body: { items: counts.map((failed_runs, i) => ({ ...summary, key: `w_${i}`, failed_runs })) } }))
    expect((await client.list()).map((r) => r.failed_runs)).toEqual([3, "capped", null])
  })

  it.each([
    ["no answer", undefined],
    ["a server error", 503],
  ])("tries a create again after %s under the same key, with the same request", async (_, status) => {
    let lost = true
    const { client, calls } = server(({ method }) => {
      // The first send was taken, so its key is in the list from then on.
      if (method === "GET") return { body: { items: lost ? [] : [{ key: "new_one" }] } }
      if (!lost) return { body: DRAFT, etag: '"e"' }
      lost = false
      if (status === undefined) throw new TypeError("connection lost")
      return { status, body: { code: "unavailable" } }
    })
    const create = () => client.createDraft({ name: "New one", entity: "incident", on: "record.created" })
    await expect(create()).rejects.toThrow()
    expect(await create()).toEqual({ key: "new_one" })
    const [first, second] = calls.filter((c) => c.method === "PUT")
    expect(second!.path).toBe(first!.path)
    expect(second!.body).toBe(first!.body)
    expect(second!.headers.get("Idempotency-Key")).toBe(first!.headers.get("Idempotency-Key"))
    expect(second!.headers.get("If-None-Match")).toBe("*")
  })

  it("shows a row whose draft names a trigger or a record type, but not both", async () => {
    const row = { enabled: true, current_version: 0, published_at: null, name: null, draft: { base_version: 0 }, failed_runs: null }
    const { client } = server(() => ({ body: { items: [{ ...row, key: "a_b", entity: null, trigger: { on: "record.created" } }, { ...row, key: "c_d", entity: "incident", trigger: null }] } }))
    expect((await client.list()).map((r) => r.trigger)).toEqual([null, null])
  })

  it("creates a date start on the day itself", async () => {
    const { client, calls } = server(({ method }) => (method === "GET" ? { body: { items: [] } } : { body: DRAFT, etag: '"e"' }))
    await client.createDraft({ name: "Dated", entity: "contract", on: "date.due", field: "end_date" })
    expect(readBody(rawMembers(calls.at(-1)!.body).body!).trigger).toEqual({ on: "date.due", entity: "contract", field: "end_date", offset: "P0D" })
  })

  it("passes the list's offset on", async () => {
    const row = { key: "a_b", name: "Dated", enabled: true, current_version: 0, published_at: null, draft: { base_version: 0 }, entity: "contract", trigger: { on: "date.due", field: "end_date", offset: "-P30D" }, failed_runs: null }
    const { client } = server(() => ({ body: { items: [row] } }))
    expect((await client.list())[0]!.trigger).toEqual({ on: "date.due", entity: "contract", field: "end_date", offset: "-P30D" })
  })

  it("reads the record types for an auditor, whom the teams answer 403", async () => {
    const { client } = server(({ path }) => {
      if (path.startsWith("groups")) return { status: 403, body: { code: "forbidden" } }
      if (path === "entity-types") return { body: { items: [{ key: "incident", name: "Incident" }] } }
      return { body: { schema: { properties: { title: { type: "string" } } }, fixed_columns: {}, states: {} } }
    })
    expect(await client.recordTypes()).toMatchObject([{ key: "incident", fields: [{ key: "title", kind: "text" }] }])
  })

  it("marks the plain texts a step can clear", () => {
    const text = (more: object) => ({ type: "string", ...more })
    const { fields } = recordFields(
      { schema: { properties: { note: text({}), free: text({ minLength: 0 }), day: text({ format: "date" }), code: text({ pattern: "^x" }), must: text({ minLength: 1 }), only: text({ const: "a" }), n: { type: "number" } } }, fixed_columns: {}, states: {} },
      [],
      WORDS,
    )
    expect(fields.filter((f) => f.clears).map((f) => f.key)).toEqual(["note", "free"])
  })

  it("says 404 for a key with neither a draft nor a version", async () => {
    const { client } = server(() => ({ status: 404, body: { code: "not_found" } }))
    expect(await caught(client.draft("a_b"))).toMatchObject({ status: 404 })
  })

  it("keeps a long number in the layout", async () => {
    const { client, calls } = server(() => ({ body: DRAFT.replace('"layout":null', `"layout":{"x":${BIG}}`), etag: '"e1"' }))
    const { draft, etag } = await client.draft("a_b")
    await client.saveDraft("a_b", draft, etag)
    expect(rawMembers(calls[1]!.body).layout).toBe(`{"x":${BIG}}`)
  })

  it("marks the fields no form can edit, those of categories included", () => {
    const fields = recordFields(
      {
        schema: { properties: { parent: { type: "string", format: "uuid", title: "Parent record" }, sites: { type: "array", title: "Affected sites" }, door: { type: "string", title: "Door code", "x-nava-secret": true } } },
        categories: { field: "kind", items: { a: { properties: { pin: { type: "string", title: "PIN", "x-nava-secret": true }, note: { type: "string", title: "Note" } } } } },
        fixed_columns: {},
        states: {},
      },
      [],
      WORDS,
    )
    expect(fields.fields.map((f) => [f.key, f.label, f.kind])).toEqual([
      ["parent", "Parent record", "value"],
      ["sites", "Affected sites", "value"],
      ["door", "Door code", "hidden"],
      ["pin", "PIN", "hidden"],
      ["note", "Note", "value"],
    ])
  })

  it("creates a draft under a key that is free, and passes on a refusal", async () => {
    let full = false
    const { client, calls } = server(({ method }) => {
      if (method === "GET") return { body: { items: [{ key: "new_one" }] } }
      return full ? { status: 422, body: { code: "too_many_drafts" } } : { body: DRAFT, etag: '"e"' }
    })
    expect(await client.createDraft({ name: "New one", entity: "incident", on: "record.created" })).toEqual({ key: "new_one_2" })
    expect(calls[1]!.headers.get("If-None-Match")).toBe("*")
    full = true
    expect(await caught(client.createDraft({ name: "7", entity: "incident", on: "record.created" }))).toMatchObject({ status: 422, code: "too_many_drafts" })
    expect(calls.at(-1)!.path).toBe("workflow-definitions/workflow/draft")
  })

  it("maps a refused publish to problems at their steps, and a refused secret to its place", async () => {
    let body: object = { code: "workflow_definition_invalid", errors: [{ pointer: "/steps/step_2/next", rule: "missing_target" }, { pointer: "/steps/3/key", rule: "key" }] }
    const { client } = server(() => ({ status: 422, body }))
    const publish = () => client.publishDraft("a_b", { etag: "e", idempotencyKey: "k", include_already_due: false })
    expect((await caught(publish())).detail.problems).toEqual([
      { step: "step_2", pointer: "/steps/step_2/next", code: "missing_target" },
      { step: null, pointer: "/steps/3/key", code: "key" },
    ])
    body = { code: "config_secret_in_content", errors: [{ pointer: "/steps/1/set/note", rule: "secret" }] }
    expect((await caught(publish())).detail).toEqual({ pointer: "/steps/1/set/note" })
    expect((await caught(client.checkDraft("a_b"))).detail).toEqual({ pointer: "/steps/1/set/note" })
  })

  it("says who changed the draft and who published meanwhile", async () => {
    const who = { id: "u2", display_name: "Omar" }
    let status = 412
    const { client } = server(() => ({ status, body: status === 412 ? { code: "version_conflict", updated_by: who, updated_at: "T" } : { code: "version_changed", current_version: 5, published_by: who, published_at: "T" } }))
    expect((await caught(client.saveDraft("a_b", { body: BODY, name: "n", labels: {}, base_version: 0 }, "e"))).detail).toEqual({ updated_by: who, updated_at: "T" })
    status = 409
    expect((await caught(client.publishDraft("a_b", { etag: "e", idempotencyKey: "k", include_already_due: false }))).detail).toEqual({ current_version: 5, published_by: who, published_at: "T" })
  })

  it("offers the fields of a record type, and marks a person as one it cannot pick", () => {
    const fields = recordFields(
      {
        schema: {
          properties: {
            state: { type: "string", title: "State" },
            assignee: { type: "string", format: "uuid" },
            requester: { type: "string", format: "uuid" },
            assignment_group: { type: "string", format: "uuid", title: "Team" },
            priority: { type: "integer" },
            vip: { type: "boolean" },
            risk: { type: "string", enum: ["low", "high"] },
            end_date: { type: "string", format: "date", "x-nava-filterable": true },
            token: { type: "string", "x-nava-secret": true },
            tags: { type: "array" },
          },
        },
        fixed_columns: { state: "state", assignee: "assignee_id", requester: "requester_id", assignment_group: "assignment_group_id" },
        states: { states: ["new", "in_progress"] },
      },
      [{ value: "g1", label: "service-desk" }],
      WORDS,
    )
    expect(fields.fields.map((f) => [f.key, f.label, f.kind])).toEqual([
      ["state", "State", "choice"],
      ["assignee", "Assignee", "person"],
      ["requester", "Requester", "person"],
      ["assignment_group", "Team", "choice"],
      ["priority", "priority", "number"],
      ["vip", "vip", "choice"],
      ["risk", "risk", "choice"],
      ["end_date", "end_date", "text"],
      ["token", "token", "hidden"],
      ["tags", "tags", "value"],
    ])
    expect(fields.date_fields).toEqual([{ key: "end_date", label: "end_date" }])
  })
})
