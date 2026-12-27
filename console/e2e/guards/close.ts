// TICK-1659: WebKit sometimes never finishes context.close(). Without a limit of its own the close ran into
// the 60 s clean-up limit, whose message names no cause, so the hang looked like a failure of what the test covers.
// A hang always fails the test, one marked test.fail() too: closing writes the HAR, and every check after the
// close (all of CI-C1's but the page texts) is skipped.
import type { BrowserContext, TestInfo } from "@playwright/test"

export const CLOSE_MS = 15_000

/** Closes the context, or throws after CLOSE_MS. `problems` are the breaches recorded so far, so a hang doesn't hide them. */
export async function closeContext(context: BrowserContext, info: TestInfo, problems: string[]): Promise<void> {
  let timer: ReturnType<typeof setTimeout> | undefined
  const limit = new Promise<never>((_, reject) => {
    timer = setTimeout(() => {
      // test.fail() takes any thrown error for the failure it expects. This one is never it.
      info.expectedStatus = "passed"
      const found = problems.length > 0 ? ` Recorded before the close:\n${problems.join("\n")}` : ""
      reject(
        new Error(
          `guard: the browser didn't close: context.close() had not finished after ${CLOSE_MS / 1000} s. ` +
            "None of the checks after the close ran: CI-C1's reading of the network recording (HAR), response bodies, request URLs and bodies, and console lines. " +
            `test: ${info.titlePath.slice(1).join(" › ")}.${found}`,
        ),
      )
    }, CLOSE_MS)
  })
  try {
    await Promise.race([context.close(), limit])
  } finally {
    clearTimeout(timer)
  }
}
