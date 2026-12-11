// CI-C5 on the real stack (TICK-1470, ADR-013 D5): the portal screens walked as the seeded requester, signed in
// through Keycloak, against the canary type seeded through the public API (real-stack.ts). Run by the console_e2e
// stack case (project canary-stack, Chromium). internal/tenancy/isolation registers these titles as Browser paths.
import { expect, test } from "@playwright/test"

import { signInRequester } from "../portal/stack.ts"
import { seedCanary, registeredScreens, walk } from "./harness.ts"
import { realCanaryStack, REAL_TYPE } from "./real-stack.ts"
import { TEST_ONLY_ROUTE } from "./screens.ts"

// The test-only route is not in the production bundle nava-core serves: it is left out of this run, by name.
const portalScreens = () => registeredScreens().filter((s) => s.name !== TEST_ONLY_ROUTE)

test("CI-C5 canary (real stack): the requester's walk of the portal screens is green", async ({ page }) => {
  test.setTimeout(180_000)
  const stack = realCanaryStack()
  const c = await seedCanary(stack, REAL_TYPE)
  await signInRequester(page)
  const screens = portalScreens()
  expect(screens.map((s) => s.name).join("|")).toContain("portal: request view")
  expect(await walk(page, c, screens)).toEqual([])
})

test("CI-C5 canary red path (real stack): removing the mask through the access API turns the walk red", async ({ page }) => {
  test.setTimeout(180_000)
  const stack = realCanaryStack()
  const c = await seedCanary(stack, REAL_TYPE)
  try {
    await stack.removeMask()
    await signInRequester(page)
    const violations = await walk(page, c, portalScreens())
    expect(violations.some((v) => v.includes("CANARY-M") && v.includes("response body"))).toBe(true)
    expect(violations.some((v) => v.includes("key secret") && v.includes("record response"))).toBe(true)
  } finally {
    await stack.putMask() // the mask goes back even when this test fails
  }
})
