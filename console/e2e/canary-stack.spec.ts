// CI-C5 on the real stack (console_e2e, TICK-1382): the canary walk of every registered screen as the
// masked role, the seeded requester, against nava-core's real masks. The same walk and screens as the
// stub run (e2e/canary/canary.spec.ts); only the stack differs. The test-only route is not in the
// production console this project runs against, so it is not walked here.
import { expect, test } from "@playwright/test"

import { registeredScreens, seedCanary, walk } from "./canary/harness.ts"
import { realCanaryStack } from "./canary/real-stack.ts"
import "./canary/screens.ts"
import { signInRequester } from "./portal/stack.ts"

test("CI-C5 canary (stack): the masked role's walk of every portal screen is green", async ({ page }) => {
  test.slow()
  const c = await seedCanary(realCanaryStack())
  await signInRequester(page)
  const screens = registeredScreens().filter((s) => !s.name.startsWith("test-only route"))
  expect(screens.length).toBeGreaterThan(0)
  expect(await walk(page, c, screens)).toEqual([])
})
