// CI-C5 on the real stack (TICK-1470, ADR-013 D5): the portal screens walked as the seeded requester, signed in
// through Keycloak, against the canary type seeded through the public API (real-stack.ts). Run by the console_e2e
// stack case (project canary-stack, Chromium). internal/tenancy/isolation registers these titles as Browser paths.
import { expect, test } from "@playwright/test"

import { signInRequester } from "../portal/stack.ts"
import { seedCanary, registeredScreens, walk } from "./harness.ts"
import { realCanaryStack, REAL_TYPE } from "./real-stack.ts"
import "./screens.ts"

// This run signs in as a requester, who has no workspace: portal screens only. The workspace and admin screens on the
// real stack are TICK-1389. The test-only route is not in the bundle nava-core serves.
const portalScreens = () => registeredScreens().filter((s) => s.name.startsWith("portal:"))

test("CI-C5 canary (real stack): the requester's walk of the portal screens is green", async ({ page }) => {
  test.setTimeout(180_000)
  const stack = realCanaryStack()
  const c = await seedCanary(stack, REAL_TYPE)
  await signInRequester(page)
  const screens = portalScreens()
  expect(screens.map((s) => s.name)).toEqual(["portal: my requests (S47)", "portal: raise a request (S47)", "portal: request view (S47)"])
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
