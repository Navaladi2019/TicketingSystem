// The canary walk as two users, for real-stack.spec.ts. It is not in the spec so that canary-stall-stub.spec.ts
// can run it against a server that leaves a page load unanswered (TICK-1597).
import type { Browser, Page } from "@playwright/test"

import { retryStalledLoads, unguardedStallOptions, type StallOptions } from "../guards/stall.ts"
import { signInRequester } from "../portal/stack.ts"
import { walk, type Canary, type Screen } from "./harness.ts"

export interface WalkAll {
  /** The screens walked as the seeded requester, on the page passed in. */
  portal: readonly Screen[]
  /** The screens walked as the admin, in a browser context (a session) of its own. */
  staff: readonly Screen[]
  admin: { username: string; password: string }
  /** Overrides of the WebKit retry's options, for its own test. */
  stall?: Partial<StallOptions>
}

/** The violations of both users' screens; an empty list is a pass. */
export async function walkAll(browser: Browser, page: Page, c: Canary, { portal, staff, admin, stall }: WalkAll): Promise<string[]> {
  // The guarded fixture did not make these pages, so its WebKit retry (WebKit 327297) is applied here.
  const retry = (p: Page) => {
    if (browser.browserType().name() === "webkit") retryStalledLoads(p, { ...unguardedStallOptions(), ...stall })
  }
  retry(page)
  await signInRequester(page)
  const out = await walk(page, c, portal)
  const ctx = await browser.newContext()
  try {
    const adminPage = await ctx.newPage()
    retry(adminPage)
    await signInRequester(adminPage, admin)
    out.push(...(await walk(adminPage, c, staff)))
  } finally {
    await ctx.close()
  }
  return out
}
