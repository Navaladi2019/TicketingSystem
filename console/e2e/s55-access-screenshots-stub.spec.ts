// TICK-1429 (S55): one screenshot per approved Stitch state, for the UX Design Lead's design check. Not part of CI:
// it runs only with S55_SHOTS=<output dir> (npx playwright test s55-access-screenshots-stub --project stub-chromium).
import { fileURLToPath } from "node:url"
import { join } from "node:path"

import { ADMINS } from "./admin/api.ts"
import { expect, test } from "./guards/fixture.ts"
import { startStub, type Stub } from "./stub-server.ts"

const out = process.env.S55_SHOTS
const dist = fileURLToPath(new URL("../dist", import.meta.url))
const at = "2026-12-01T10:00:00Z"
const ME = "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff"
const BOB = "b0b00000-0000-4000-8000-000000000002"
const CONTRACTORS = "33333333-3333-4333-8333-333333333333"
let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())
test.skip(!out, "set S55_SHOTS to take the design-check screenshots")

const schema = { type: "object", required: ["short_description"], properties: { short_description: { type: "string", title: "Short description" }, salary: { type: "integer", title: "Salary" } } }
const rules = { format: 2, conditions: [], policies: [{ name: "requester_read", ops: ["read", "write"], when: { cmp: { column: "requester_id", op: "eq", caller: "self" } } }] }
const ops = (b: [number, number, number], a: [number, number, number]) => ({ before: { all: b[0], conditional: b[1], none: b[2] }, after: { all: a[0], conditional: a[1], none: a[2] } })
const T = 1840 // every row sums to the tenant's people
const none = ops([18, 0, T - 18], [18, 0, T - 18])
const impact = (approximate: boolean) => ({ approximate, principals_total: 1840, ops: { read: ops([1822, 0, 18], [T, 0, 0]), write: none, internal: none, transition: none }, masks: [{ field: "salary", op: "read", before: { hidden_from: 1826 }, after: { hidden_from: 1826 } }] })
const WIDENING = { problems: [], classification: { kind: "widening", reasons: [{ code: "subject_added", pointer: "/rules/policies/0", op: "read" }] }, impact: impact(false) }
const NARROWING = { problems: [], classification: { kind: "narrowing", reasons: [] }, impact: { ...impact(false), ops: { read: ops([T, 0, 0], [14, 0, T - 14]), write: none, internal: none, transition: none }, masks: [{ field: "salary", op: "read", before: { hidden_from: 0 }, after: { hidden_from: 1826 } }] } }
const PROBLEM = { problems: [{ pointer: "/policies/0/when", code: "bad", message: "This rule never matches any ticket." }], classification: null, impact: null }
// What the request would publish: the published rules plus a rule that lets /Contractors read.
const proposed = { ...rules, policies: [...rules.policies, { name: "contractors_read", ops: ["read"], when: { member_of: { groups: [CONTRACTORS], users: [] } } }] }
const req = (id: string, over: Record<string, unknown> = {}) => ({ id, kind: "acl", entity_type: "incident", base_acl_version: 3, document: proposed, masks: [], setting_value: null, reasons: [{ code: "subject_added", pointer: "/rules/policies/1", op: "read" }], requested_by: BOB, ai_run_id: null, state: "pending", created_at: "2026-12-18T10:00:00Z", expires_at: "2026-12-25T10:00:00Z", expired: false, stale: false, decided_by: null, decided_at: null, applied_version: null, ...over })
const problem = (status: number, code: string, extra: object = {}) => ({ status, body: { type: `urn:nava:problem:${code}`, title: code, status, code, detail: "raw server text", instance: "urn:x", ...extra } })

function api() {
  const ctl = {
    evaluate: WIDENING as unknown,
    put409: false,
    requests: [] as ReturnType<typeof req>[],
    decide: undefined as undefined | ReturnType<typeof problem>,
    enabled: true,
  }
  const handler: NonNullable<Parameters<typeof startStub>[0]["api"]> = (path, q, r) => {
    const ok = (body: unknown, headers?: Record<string, string>) => ({ status: 200, body, ...(headers ? { headers } : {}) })
    if (path === "/api/v1/entity-types") return ok({ items: [{ key: "incident", name: "Incident", number_prefix: "INC", numbering_mode: "gaps", current_version: 2, updated_at: at }] })
    if (path === "/api/v1/entity-types/incident" && r.method === "GET") return ok({ key: "incident", name: "Incident", number_prefix: "INC", numbering_mode: "gaps", version: 2, current: true, schema, schema_sha256: "x", fixed_columns: {}, states: { initial: "new", states: ["new"], transitions: [] }, compat: "compatible", layout: null, published_at: at })
    if (path === "/api/v1/entity-types/incident/access" && r.method === "GET") return ok({ version: 3, rules, masks: [], published_at: at })
    if (path === "/api/v1/entity-types/incident/access" && r.method === "PUT") return ctl.put409 ? problem(409, "second_approval_required", { reasons: [{ code: "subject_added", pointer: "/rules/policies/0", op: "read" }] }) : ok({ version: 4, rules, masks: [], published_at: at })
    if (path === "/api/v1/entity-types/incident/access:evaluate") return ok(ctl.evaluate)
    if (path === "/api/v1/entity-types/incident/access-change-requests") return { status: 201, body: req("f1", { requested_by: ME }) }
    if (path === "/api/v1/groups") return ok({ items: [{ id: CONTRACTORS, name: "Contractors", path: "/Contractors" }, { id: ADMINS, name: "admins", path: "/admins" }], truncated: false })
    if (path === "/api/v1/principals") return ok({ items: [{ id: ME, kind: "user", display_name: "Alice Chen" }, { id: BOB, kind: "user", display_name: "Bob Patel" }] })
    if (path === "/api/v1/tenant/settings/access-two-person") return ok({ enabled: ctl.enabled }, { etag: '"s1"' })
    if (path === "/api/v1/access-change-requests" && r.method === "GET") {
      const s = q.get("state")
      return ok({ items: ctl.requests.filter((x) => !s || x.state === s) })
    }
    const one = /^\/api\/v1\/access-change-requests\/([^/:]+)(?::(approve|reject|withdraw))?$/.exec(path)
    if (one) {
      if (one[2]) return ctl.decide ?? ok({})
      const found = ctl.requests.find((x) => x.id === one[1])
      return found ? ok(found) : { status: 404, body: { type: "urn:nava:problem:not_found", title: "not found", status: 404, code: "not_found", detail: "" } }
    }
    return undefined
  }
  return { ctl, handler }
}

test("S55 access design-check screenshots", async ({ guard }) => {
  test.setTimeout(240_000)
  const s = api()
  stub = await startStub({ dist, api: s.handler, me: { groups: [ADMINS], group_paths: [{ id: ADMINS, path: "admins" }] } })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)
  const { page } = guard
  await page.setViewportSize({ width: 1280, height: 900 })
  const shot = (name: string) => page.screenshot({ path: join(out!, `${name.replace(/ \/ /g, " - ").replace(/[^A-Za-z0-9 ,-]/g, "")}.png`), fullPage: true })
  const edit = async () => {
    await page.goto(`${stub!.url}/admin/types/incident/access`)
    await page.getByRole("button", { name: "Edit rule requester_read" }).click()
    await page.getByLabel("Rule name").fill("requester_read")
    await page.getByRole("checkbox", { name: "internal" }).check()
  }

  await page.goto(`${stub.url}/admin`)
  await expect(page.getByRole("link", { name: "Access change requests" })).toBeVisible({ timeout: 15_000 })
  await shot("Admin / Entity types, with the sidebar links")
  await page.goto(`${stub.url}/admin/types/incident`)
  await expect(page.getByRole("tab", { name: "Layout" })).toBeVisible({ timeout: 15_000 })
  await shot("Admin / Entity type, tabs")

  await edit()
  await expect(page.getByTestId("classification")).toContainText("Widening", { timeout: 15_000 })
  await shot("Admin / Entity type, Access tab / Editing")
  s.ctl.evaluate = { ...WIDENING, impact: impact(true) }
  await page.getByLabel("Rule name").fill("requester_read2")
  await expect(page.getByTestId("approximate")).toBeVisible({ timeout: 15_000 })
  await shot("Admin / Entity type, Access tab / Editing, approximate")
  s.ctl.evaluate = NARROWING
  await page.getByLabel("Rule name").fill("requester_read3")
  await expect(page.getByTestId("classification")).toContainText("Narrowing", { timeout: 15_000 })
  await shot("Admin / Entity type, Access tab / Editing narrowing")
  s.ctl.evaluate = PROBLEM
  await page.getByLabel("Rule name").fill("requester_read4")
  await expect(page.getByText(/This rule never matches/)).toBeVisible({ timeout: 15_000 })
  await shot("Admin / Entity type, Access tab / Rule problem")

  s.ctl.evaluate = WIDENING
  s.ctl.put409 = true
  await page.getByLabel("Rule name").fill("requester_read5")
  await expect(page.getByTestId("classification")).toContainText("Widening", { timeout: 15_000 })
  await page.getByRole("button", { name: "Publish access" }).click()
  await expect(page.getByTestId("needs-approval")).toBeVisible()
  await shot("Admin / Entity type, Access tab / Needs second approval")
  await page.getByRole("button", { name: "Request approval" }).click()
  await expect(page.getByTestId("request-filed")).toBeVisible()
  await shot("Admin / Entity type, Access tab / Request filed")

  s.ctl.requests = [req("r1"), req("r2", { stale: true }), req("r3", { expired: true }), req("r4", { kind: "setting", entity_type: null, base_acl_version: null, document: null, masks: null, setting_value: false, reasons: [] })]
  await page.goto(`${stub.url}/admin/access-change-requests`)
  await expect(page.getByTestId("requests-list")).toBeVisible({ timeout: 15_000 })
  await shot("Admin / Access change requests / List")
  const all = s.ctl.requests
  s.ctl.requests = []
  await page.goto(`${stub.url}/admin/access-change-requests`)
  await expect(page.getByTestId("requests-empty")).toBeVisible({ timeout: 15_000 })
  await shot("Admin / Access change requests / Empty")
  s.ctl.requests = all

  const detail = async (id: string) => {
    await page.goto(`${stub!.url}/admin/access-change-requests/${id}`)
    await expect(page.getByRole("heading", { level: 1 })).toBeVisible({ timeout: 15_000 })
  }
  await detail("r1")
  await expect(page.getByTestId("impact")).toBeVisible()
  await shot("Admin / Access change requests / Detail")
  s.ctl.requests = [req("r5", { requested_by: ME }), ...all]
  await detail("r5")
  await shot("Admin / Access change requests / Detail requester")
  await detail("r2")
  await shot("Admin / Access change requests / Detail stale or expired")
  s.ctl.decide = problem(409, "approver_is_requester")
  await detail("r1")
  await page.getByRole("button", { name: "Approve" }).click()
  await expect(page.getByTestId("decision-error")).toBeVisible()
  await shot("Admin / Access change requests / Detail error")
  s.ctl.requests = [req("r6", { state: "approved", decided_by: ME, applied_version: 5, requested_by: BOB }), ...all]
  await detail("r6")
  await expect(page.getByTestId("approved-banner")).toBeVisible()
  await shot("Admin / Access change requests / Detail approved")

  s.ctl.requests = []
  await page.goto(`${stub.url}/admin/settings/two-person`)
  await expect(page.getByRole("switch")).toBeVisible({ timeout: 15_000 })
  await shot("Admin / Settings / Two-person approval")
  s.ctl.requests = [req("s1", { kind: "setting", entity_type: null, base_acl_version: null, document: null, masks: null, setting_value: false, reasons: [], requested_by: ME })]
  await page.goto(`${stub.url}/admin/settings/two-person`)
  await expect(page.getByTestId("setting-pending")).toBeVisible({ timeout: 15_000 })
  await shot("Admin / Settings / Two-person approval pending")
})
