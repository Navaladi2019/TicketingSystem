// The registered screens of the canary walk (PLAN-014 C4). Each screen task adds its screens here with
// registerScreen; see README.md. S46 has no record screens, so the only one is the test-only route of the
// canary build (src/canary/route.tsx), which loads the record, its history and its audit entries.
import { expect } from "@playwright/test"

import { registerScreen } from "./harness.ts"

registerScreen(
  "test-only route: record, history, audit (S46)",
  (c) => `/__canary/${c.type}/${c.recordId}`,
  async (page, c) => {
    await expect(page.getByTestId("nava-canary-test-route")).toHaveAttribute("data-canary-done", "1")
    // CANARY-V in each part on its own: a screen whose record call failed but whose history or audit
    // carried the value must not pass on the walk's page-wide positive control (TICK-1379 review N1).
    for (const part of ["canary-record", "canary-history", "canary-audit"]) {
      await expect(page.getByTestId(part), `${part} shows CANARY-V`).toContainText(c.visible, { timeout: 5_000 })
    }
  },
)
