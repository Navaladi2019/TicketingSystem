// TICK-1970 (ADR-024 D8): Retry against the real route, on the real stack (the console_e2e stack case). As tenant A's
// admin the test publishes, through the public API, a type and a workflow whose only change the type does not allow
// (open -> closed), so its run fails. The test then makes the change possible (state: pending); the console retries the
// run, lands on the new run, the new run finishes and closes the record, and the old run links to it.
import { randomInt } from "node:crypto"

import { call, token, userId, USERS, type Reply } from "./category/seed.ts"
import { expect, test } from "./guards/fixture.ts"
import { signInRequester } from "./portal/stack.ts"

/** A published type and workflow, and one record whose run failed. */
async function failedRun(): Promise<{ admin: string; record: string; run: string; workflow: string }> {
  const admin = await token(USERS.fulfiller)
  const me = await userId(admin)
  // Letters only: a number prefix takes nothing else.
  const mark = Array.from({ length: 6 }, () => String.fromCharCode(97 + randomInt(26))).join("")
  const type = `retry_e2e_${mark}`
  const post = async (path: string, body: unknown): Promise<Reply> => {
    const res = await call(admin, "POST", path, body)
    expect(res.status, `POST ${path}: ${res.text}`).toBe(201)
    return res
  }

  await post("/api/v1/entity-types", {
    key: type,
    name: `Retry e2e ${mark}`,
    number_prefix: `R${mark.slice(0, 5).toUpperCase()}`,
    definition: {
      schema: {
        $schema: "https://json-schema.org/draft/2020-12/schema",
        type: "object",
        additionalProperties: false,
        required: ["title"],
        properties: { title: { type: "string", minLength: 1 }, state: { type: "string", enum: ["open", "pending", "closed"] } },
      },
      fixed_columns: { state: "state" },
      states: { initial: "open", states: ["open", "pending", "closed"], transitions: [{ from: "open", to: "pending" }, { from: "pending", to: "closed" }] },
    },
  })
  const access = await call(admin, "PUT", `/api/v1/entity-types/${type}/access`, { rules: [{ id: "retry-admin", ops: ["read", "write"], who: { users: [me] } }], masks: [] }, { "if-match": `W/"0"` })
  expect(access.status, access.text).toBe(200)
  await post(`/api/v1/workflow-definitions/${type}_close/versions`, {
    format: "nava.workflow/v1",
    trigger: { on: "record.created", entity: type },
    start: "close",
    steps: [
      { key: "close", type: "update_record", set: { state: "closed" }, next: "done" },
      { key: "done", type: "end" },
    ],
  })
  const record = (await post(`/api/v1/records/${type}`, { data: { title: "Retry me" } })).body as { id: string }

  let run = ""
  await expect
    .poll(
      async () => {
        const res = await call(admin, "GET", `/api/v1/records/${type}/${record.id}/runs`)
        const first = (res.body as { items?: { id: string; state: string }[] } | undefined)?.items?.[0]
        run = first?.id ?? ""
        return first?.state ?? res.status
      },
      { message: "the workflow's run fails", timeout: 30_000 },
    )
    .toBe("failed")
  return { admin, record: `/api/v1/records/${type}/${record.id}`, run, workflow: `${type}_close` }
}

/** Moves the record to `pending`, from where the type allows the workflow's change. No run starts on this. */
async function allowTheChange(admin: string, record: string) {
  const got = await call(admin, "GET", record)
  expect(got.status, got.text).toBe(200)
  const moved = await call(admin, "POST", `${record}/transitions`, { to: "pending" }, { "if-match": `W/"${(got.body as { version: number }).version}"` })
  expect(moved.status, moved.text).toBe(200)
}

test("a tenant admin retries a failed run, lands on the new run, and the old run links to it (stack)", async ({ guard }) => {
  test.slow()
  const { admin, record, run: old, workflow } = await failedRun()
  await allowTheChange(admin, record)
  const { page } = guard
  const res = await page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  await signInRequester(page, USERS.fulfiller)
  await page.waitForLoadState("networkidle")

  // The failed run is on the workflow's board, under Failed, which is selected.
  await page.goto(`/admin/workflows/${workflow}/board`)
  await expect(page.getByRole("tab", { name: "Failed" })).toHaveAttribute("aria-selected", "true", { timeout: 20_000 })
  await expect(page.getByRole("tabpanel").getByRole("link", { name: "View run" })).toHaveAttribute("href", `/admin/workflow-runs/${old}`, { timeout: 20_000 })

  await page.waitForLoadState("networkidle")
  await page.goto(`/admin/workflow-runs/${old}`)
  await page.getByRole("button", { name: "Retry", exact: true }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Retry run", exact: true }).click()
  await expect(page).toHaveURL((url) => /\/admin\/workflow-runs\/[0-9a-f-]{36}$/.test(url.pathname) && !url.pathname.endsWith(old), { timeout: 20_000 })
  const next = new URL(page.url()).pathname
  await expect(page.locator("dt", { hasText: "Retry of" })).toBeVisible()
  await guard.a11y(page, "the new run")

  // The retry does its work: "failed" would not do, a broken retry can end that way too.
  await expect
    .poll(
      async () => {
        const got = await call(admin, "GET", `/api/v1/workflow-runs/${next.split("/").pop()}`)
        return (got.body as { state?: string } | undefined)?.state ?? got.status
      },
      { message: "the new run finishes", timeout: 30_000 },
    )
    .toBe("finished")
  const closed = await call(admin, "GET", record)
  expect((closed.body as { state?: string }).state, closed.text).toBe("closed")

  await page.waitForLoadState("networkidle")
  await page.goto(`/admin/workflow-runs/${old}`)
  await expect(page.getByRole("link", { name: "View the retry" })).toHaveAttribute("href", next, { timeout: 20_000 })
  await guard.storage(page, "the retried run")
})
