import { NavaProblem } from "@nava/sdk"

/**
 * Whether a failed query replaces the whole screen. The query library keeps the old data when a background
 * refresh fails and still reports the error, so a screen that checks the error first would throw away a form
 * or a comment draft. With data on screen a failed refresh is ignored (the next one tries again), except for
 * 401, 403 and 404: someone who lost access, or whose record is gone, must stop seeing it. With no data the
 * error is always shown.
 */
export function isBlocking(error: unknown, hasData: boolean): boolean {
  if (!error) return false
  if (!hasData) return true
  return error instanceof NavaProblem && [401, 403, 404].includes(error.status)
}
