// S87 (TICK-1880, TICK-1903): the workflow screens of the release build under the console's real CSP, in three engines,
// over a stubbed API. The guard fails the test on any CSP violation or page error; React Flow draws the 200 steps a
// workflow may have (SP-1), and a number too long for JavaScript is saved as it was read.
import { fileURLToPath } from "node:url"

import { expect, test } from "./guards/fixture.ts"
import { startStub, type Stub, type StubOptions } from "./stub-server.ts"

const dist = fileURLToPath(new URL("../dist", import.meta.url))
const BIG = "9007199254740993"

const steps = Array.from({ length: 200 }, (_, i) => (i === 199 ? { key: `step_${i + 1}`, type: "end" } : { key: `step_${i + 1}`, type: "timer", duration: "PT1S", next: `step_${i + 2}` }))
const draftText = (key: string, body: string) =>
  `{"key":"${key}","body":${body},"layout":null,"name":"${key === "large" ? "200 steps" : "Network incident escalation"}","labels":{},"result_labels":{},"base_version":0,"version":1,"updated_by":{"id":"0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff","display_name":"Ada Lovelace"},"updated_at":"2026-12-01T10:00:00Z"}`
const head = '{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"incident"},"start":"step_1","steps":'
const BODIES: Record<string, string> = {
  escalation: `${head}[{"key":"step_1","type":"condition","field":"/title","op":"eq","value":${BIG},"then":"step_2","else":"step_2"},{"key":"step_2","type":"end"}]}`,
  large: `${head}${JSON.stringify(steps)}}`,
}
const summary = (key: string, name: string) => ({ key, name, entity: "incident", enabled: true, current_version: 1, published_at: "2026-12-01T10:00:00Z", failed_runs: { count: 0, not_all_counted: false }, trigger: { on: "record.created" }, draft: { base_version: 1, updated_at: "2026-12-01T10:00:00Z" } })

const saved: string[] = []
const api: StubOptions["api"] = (path, _, req) => {
  // The bytes on the wire: the browser does not show Playwright the body of a request built by the SDK.
  if (req.method === "PUT") saved.push(req.text ?? "")
  if (req.method === "PUT") return { status: 200, body: {}, headers: { etag: '"e2"' } }
  if (path === "/api/v1/workflow-definitions") return { status: 200, body: { items: [summary("escalation", "Network incident escalation")] } }
  if (path === "/api/v1/workflow-step-types") return { status: 200, body: { step_types: [] } }
  if (path === "/api/v1/entity-types/incident") return { status: 200, body: { key: "incident", name: "Incident", version: 1, current: true, schema: { type: "object", properties: { title: { type: "string", title: "Title" } } }, fixed_columns: {}, states: {} } }
  if (path === "/api/v1/groups") return { status: 200, body: { items: [], truncated: false } }
  const key = /^\/api\/v1\/workflow-definitions\/(\w+)\/draft$/.exec(path)?.[1]
  if (key && BODIES[key]) return { status: 200, body: null, headers: { etag: '"e1"' }, raw: { contentType: "application/json", text: draftText(key, BODIES[key]) } }
  return undefined
}

let stub: Stub | undefined
test.afterEach(() => void stub?.server.close())

test("the list, the canvas with 200 steps, the outline and a save", async ({ guard }) => {
  // Two full loads (each signs in again) and three axe runs, one over a large canvas.
  test.setTimeout(180_000)
  const { page } = guard
  stub = await startStub({ dist, me: { group_paths: [{ id: "g0", path: "admins" }] }, api })
  guard.setOrigins(stub.url, `${stub.url}/realms/nava`)

  await page.goto(stub.url + "/admin/workflows")
  await expect(page.getByRole("row", { name: /Network incident escalation/ })).toBeVisible({ timeout: 30_000 })
  await guard.a11y(page, "workflow list")

  await page.getByRole("button", { name: "Network incident escalation", exact: true }).click()
  await expect(page.locator(".react-flow__node").first()).toBeVisible()
  await guard.a11y(page, "canvas")
  await page.getByText("Outline", { exact: true }).click()
  await expect(page.getByRole("region", { name: "Workflow outline" })).toBeVisible()
  await guard.a11y(page, "outline")

  await page.getByRole("button", { name: "Rename workflow" }).click()
  await page.getByRole("textbox", { name: "Workflow name" }).fill("Renamed")
  await page.keyboard.press("Enter")
  await expect.poll(() => saved.length).toBeGreaterThan(0)
  expect(saved.at(-1)).toContain(`"value":${BIG},`)

  await page.goto(stub.url + "/admin/workflows/large")
  await expect(page.getByText("This workflow has 200 steps")).toBeVisible({ timeout: 30_000 })
  await expect.poll(() => page.locator(".react-flow__node").count(), { timeout: 60_000 }).toBeGreaterThanOrEqual(201)
  await expect(page.getByRole("link", { name: /React Flow/ })).toBeAttached()
})
