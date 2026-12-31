// What the dialogs of the run page share: how long they wait, and which refusals replace the page.
import { RunError } from "./client"

export const refusal = (error: unknown): "notFound" | "forbidden" | null =>
  error instanceof RunError && error.status === 404 ? "notFound" : error instanceof RunError && error.status === 403 ? "forbidden" : null

/** How long a dialog waits for an answer. After that the change is not confirmed, and a later answer is ignored. */
const ANSWER_MS = 15_000
export function answered<T>(call: Promise<T>, ms = ANSWER_MS): Promise<T> {
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error("no answer")), ms)
    call.then(resolve, reject).finally(() => clearTimeout(timer))
  })
}
