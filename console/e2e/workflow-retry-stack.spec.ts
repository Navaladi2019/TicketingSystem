// TICK-1970 (ADR-024 D8): Retry against the real route, on the real stack (the console_e2e stack case). As tenant A's
// admin the test publishes, through the public API, a type and a workflow whose only change the type does not allow
// (open -> closed), so its run fails. The console then retries it, lands on the new run, and the old run links to it.
import { randomInt } from "node:crypto"

import { call, token, userId, USERS, type Reply } from "./category/seed.ts"
import { expect, test } from "./guards/fixture.ts"
import { signInRequester } from "./portal/stack.ts"

/** A published type and workflow, and the failed run of one record. Returns the run's id. */
async function failedRun(): Promise<string> {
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
  return run
}

test("a tenant admin retries a failed run, lands on the new run, and the old run links to it (stack)", async ({ guard }) => {
  test.slow()
  const old = await failedRun()
  const { page } = guard
  const res = await page.request.get("/console/config.json")
  const { issuer } = (await res.json()) as { issuer: string }
  guard.setOrigins(new URL(res.url()).origin, issuer)
  await signInRequester(page, USERS.fulfiller)
  await page.waitForLoadState("networkidle")

  await page.goto(`/admin/workflow-runs/${old}`)
  await page.getByRole("button", { name: "Retry", exact: true }).click()
  await page.getByRole("dialog").getByRole("button", { name: "Retry run", exact: true }).click()
  await expect(page).toHaveURL((url) => /\/admin\/workflow-runs\/[0-9a-f-]{36}$/.test(url.pathname) && !url.pathname.endsWith(old))
  const next = new URL(page.url()).pathname
  await expect(page.locator("dt", { hasText: "Retry of" })).toBeVisible()
  await guard.a11y(page, "the new run")

  await page.waitForLoadState("networkidle")
  await page.goto(`/admin/workflow-runs/${old}`)
  await expect(page.getByRole("link", { name: "View the retry" })).toHaveAttribute("href", next)
  await guard.storage(page, "the retried run")
})
