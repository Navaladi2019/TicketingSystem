// The registered screens of the canary walk (PLAN-014 C4). Each screen task adds its screens here with
// registerScreen; see README.md. S46 has no record screens, so the only one is the test-only route of the
// canary build (src/canary/route.tsx), which loads the record, its history and its audit entries.
import { expect } from "@playwright/test"

import { registerScreen } from "./harness.ts"

registerScreen(
  "test-only route: record, history, audit (S46)",
  (c) => `/__canary/${c.type}/${c.recordId}`,
  async (page) => {
    await expect(page.getByTestId("nava-canary-test-route")).toHaveAttribute("data-canary-done", "1")
  },
)
