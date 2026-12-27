// TICK-1659: WebKit sometimes never finishes context.close(). Without a limit of its own the close ran into
// the 60 s clean-up limit, whose message names no cause, so the hang looked like a failure of what the test covers.
// A hang always fails the test: closing writes the HAR, and without it part of CI-C1 has checked nothing.
import type { BrowserContext } from "@playwright/test"

export const CLOSE_MS = 15_000

/** Closes the context, or throws after CLOSE_MS. `problems` are the breaches found so far, so a hang doesn't hide them. */
export async function closeContext(context: BrowserContext, test: string, problems: string[]): Promise<void> {
  let timer: ReturnType<typeof setTimeout> | undefined
  const limit = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      const found = problems.length > 0 ? ` Found before the close:\n${problems.join("\n")}` : ""
      reject(new Error(`guard: the browser didn't close: context.close() had not finished after ${CLOSE_MS / 1000} s. CI-C1's check of the network recording (HAR) didn't run. test: ${test}.${found}`))
    }, CLOSE_MS)
  })
  try {
    await Promise.race([context.close(), limit])
  } finally {
    clearTimeout(timer)
  }
}
