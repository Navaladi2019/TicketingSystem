// CI-C7 (ADR-013 D6, PLAN-014 P14-06): axe with zero serious or critical findings on every e2e state.
// Later screen tasks call expectAccessible() on their own states; the guarded fixture records every
// state checked, so the suite can show it covered the ones it names.
import { AxeBuilder } from "@axe-core/playwright"
import type { Page } from "@playwright/test"

import { settled, SPINNER_ANIMATION } from "../../../ui/e2e/settled.ts"

/** The serious and critical axe rule ids on the page as it is now (motion reduced, animations settled). */
export async function axeProblems(page: Page): Promise<string[]> {
  await page.emulateMedia({ reducedMotion: "reduce" })
  await settled(page, [SPINNER_ANIMATION])
  const { violations } = await new AxeBuilder({ page }).analyze()
  return violations.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => `${v.id} (${v.impact}): ${v.nodes.length} node(s)`)
}
