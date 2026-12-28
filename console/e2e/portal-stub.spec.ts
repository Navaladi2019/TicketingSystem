// TICK-1382: the CI-C8 portal journey and the keyboard-only raise on the built console against the stub
// (a stateful stand-in for records and comments), in Chromium, Firefox and WebKit. The real-stack run of
// the same journey is portal-stack.spec.ts.
import { fileURLToPath } from "node:url"

import { expect, test } from "./guards/fixture.ts"
import { copyIdCheck, stubClipboard } from "./copy-id.ts"
import { keyboardRaise, portalJourney, requestViewA11y } from "./portal/journey.ts"
import { startStub, TENANTS, type Stub } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const ME = "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff"
const at = "2026-12-01T10:00:00Z"

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

/** records and comments in memory; a repeated Idempotency-Key returns the first answer. */
function portalApi(refusals: number[] = []) {
  const records: Record<string, unknown>[] = []
  const comments: Record<string, unknown>[] = []
  const stored = new Map<string, unknown>()
  // The shipped Incident type (internal/metadata/templates/incident.json): `state` is required, with a default.
  const schema = {
    type: "object",
    additionalProperties: false,
    required: ["short_description", "state"],
    properties: {
      short_description: { type: "string", title: "Short description", minLength: 1, maxLength: 160 },
      description: { type: "string", title: "Description", maxLength: 32000 },
      state: { type: "string", title: "State", enum: ["new", "in_progress", "resolved", "closed"], default: "new" },
      priority: { type: "integer", title: "Priority", enum: [1, 2, 3, 4], default: 3 },
      requester: { type: "string", format: "uuid", title: "Requester" },
      assignee: { type: "string", format: "uuid", title: "Assignee" },
      assignment_group: { type: "string", format: "uuid", title: "Assignment group" },
    },
  }
  const api: NonNullable<Parameters<typeof startStub>[0]["api"]> = (path, _q, req) => {
    const key = String(req.headers["idempotency-key"] ?? "")
    if (path === "/api/v1/entity-types/incident/capabilities") return { status: 200, body: { ops: ["read", "create", "write"], readable: Object.keys(schema.properties), writable: Object.keys(schema.properties) } }
    if (path === "/api/v1/entity-types/incident") return { status: 200, body: { key: "incident", name: "Incident", version: 1, current: true, schema } }
    if (path === "/api/v1/records/incident" && req.method === "POST") {
      // As the server does (ADR-010-E5): the form leaves out untouched defaults and the server fills them.
      const sent = (req.body as { data?: Record<string, unknown> }).data ?? {}
      if (sent.state !== undefined || sent.priority !== undefined || typeof sent.short_description !== "string") return { status: 422, body: { type: "urn:nava:problem:record_invalid", title: "invalid", status: 422, code: "record_invalid", detail: "", fields: [{ pointer: "/data/state" }] } }
      if (!stored.has(key)) {
        const n = records.length + 1
        records.push({ id: `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`, number: `INC${String(n).padStart(4, "0")}`, version: 1, schema_version: 1, state: "new", data: { state: "new", priority: 3, ...sent }, created_at: at, updated_at: at })
        stored.set(key, records[n - 1])
      }
      return { status: 201, body: stored.get(key) }
    }
    if (path === "/api/v1/records/incident") return { status: 200, body: { items: records, total: records.length, total_state: "exact" } }
    const m = /^\/api\/v1\/records\/incident\/([^/]+)(\/history|\/comments|\/transitions)?$/.exec(path)
    if (m) {
      const rec = records.find((r) => r.id === m[1])
      if (!rec) return { status: 404, body: { type: "urn:nava:problem:not_found", title: "not found", status: 404, code: "not_found", detail: "" } }
      if (m[2] === "/transitions" && req.method === "POST") {
        // A scripted refusal first: the record has moved on, so the re-read list differs.
        const status = refusals.shift()
        if (status !== undefined) {
          rec.state = "resolved"
          rec.version = Number(rec.version) + 1
          const code = status === 412 ? "version_conflict" : "forbidden"
          return { status, body: { type: `urn:nava:problem:${code}`, title: code, status, code, detail: "" } }
        }
        rec.state = (req.body as { to: string }).to
        rec.version = Number(rec.version) + 1
        return { status: 200, body: { record_id: rec.id, state: rec.state, version: rec.version } }
      }
      if (m[2] === "/transitions") {
        if (rec.state === "resolved") return { status: 200, body: [{ to: "in_progress", label: "Reopen" }] }
        return { status: 200, body: rec.state === "cancelled" ? [] : [{ to: "cancelled", label: "Cancel request" }] }
      }
      if (m[2] === "/history") return { status: 200, body: { items: [{ at, actor_id: ME, source: "api", action: "create", changed: [], after: rec.data }] } }
      if (m[2] === "/comments" && req.method === "POST") {
        if (!stored.has(key)) {
          const c = { id: `c${comments.length}`, record_id: rec.id, visibility: "public", body: (req.body as { body: string }).body, author_id: ME, created_at: at }
          comments.push(c)
          stored.set(key, c)
        }
        return { status: 201, body: stored.get(key) }
      }
      if (m[2] === "/comments") return { status: 200, body: { items: comments } }
      return { status: 200, body: rec }
    }
    if (path === "/api/v1/principals") return { status: 200, body: { items: [{ id: ME, kind: "user", display_name: "Ada Lovelace" }] } }
    return undefined
  }
  return api
}

async function begin(guard: import("./guards/fixture.ts").Guard, refusals: number[] = []) {
  stub = await startStub({ dist, ops: ["read", "create", "write"], api: portalApi(refusals) })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  guard.forbid(TENANTS.acme.tenant_display_name)
  return stub
}

test("CI-C8 portal journey (stub): raise, my requests, open, comment; double click creates one record; axe at every state", async ({ guard }) => {
  test.slow()
  const s = await begin(guard)
  await stubClipboard(guard.page)
  const { number } = await portalJourney({
    guard,
    base: s.url,
    title: "Printer on fire",
    signIn: async (page) => {
      await page.goto(s.url + "/portal")
      await expect(page.getByTestId("account-menu")).toBeVisible()
    },
  })
  expect(number).toBe("INC0001")
  // TICK-1387: Copy id on the comment author and the history actor.
  await guard.page.goto(`${s.url}/portal/requests/incident/00000000-0000-4000-8000-000000000001`)
  await expect(guard.page.getByTestId("request-view")).toBeVisible({ timeout: 15_000 })
  await copyIdCheck(guard, guard.page, "request-history", "Ada Lovelace", ME, "portal: copy id (history)")
  await copyIdCheck(guard, guard.page, "request-comments", "Ada Lovelace", ME, "portal: copy id (comments)")
})

test("CI-C7 portal: raise by keyboard alone", async ({ guard }) => {
  test.slow()
  const s = await begin(guard)
  // Let the home page finish loading before leaving: WebKit reports a request cut short by the next navigation as a
  // page error ("due to access control checks"). The capabilities answer starts the other two, so it isn't enough.
  const loaded = Promise.all(
    ["/api/v1/entity-types/incident/capabilities", "/api/v1/entity-types/incident", "/api/v1/records/incident"].map(async (path) => {
      const answer = await guard.page.waitForResponse((r) => new URL(r.url()).pathname === path)
      await answer.finished()
    }),
  )
  await guard.page.goto(s.url + "/portal")
  await expect(guard.page.getByTestId("account-menu")).toBeVisible()
  await loaded
  await keyboardRaise(guard, s.url, "From the keyboard")
})

// TICK-1412: the refusals of POST …/transitions, then the action that the re-read list offers.
for (const [status, message] of [
  [403, "You can no longer take that action on this request. Reloaded the latest version and available actions."],
  [412, "This request changed since you opened it. Reloaded the latest version and available actions."],
] as const) {
  test(`portal actions (stub): ${status} says so and shows the re-read actions`, async ({ guard }) => {
    test.slow()
    const s = await begin(guard, [status])
    const { page } = guard
    await page.goto(s.url + "/portal/raise/incident")
    await page.getByLabel(/Short description/).fill("Wi-Fi is down")
    await page.getByRole("button", { name: "Submit request" }).click()
    await expect(page.getByTestId("request-view")).toBeVisible()

    await page.getByRole("button", { name: "Cancel request" }).click()
    await page.getByRole("dialog").getByRole("button", { name: "Cancel request" }).click()
    await expect(page.getByRole("alert")).toContainText(message)
    await expect(page.getByRole("dialog")).toHaveCount(0)
    await expect(page.getByTestId("request-actions").getByRole("button")).toHaveText(["Reopen"])
    await requestViewA11y(guard, page, `portal: action refused (${status})`)

    await page.getByRole("button", { name: "Reopen" }).click()
    await expect(page.getByRole("alert")).toHaveCount(0)
    await page.getByRole("dialog").getByRole("button", { name: "Reopen" }).click()
    await expect(page.getByTestId("request-view")).toContainText("State: in_progress")
    await expect(page.getByTestId("request-actions").getByRole("button")).toHaveText(["Cancel request"])
  })
}
