// Reading one request per record type without running into the API's rate limit (TICK-1970, Build 9 and 10): a
// tenant has 50 requests a second with a burst of 100.
import { RateLimited } from "@nava/sdk"

export const TYPES_AT_ONCE = 5
const REPEATS = 3

function pause(seconds: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    const stop = () => {
      clearTimeout(timer)
      reject(signal!.reason as Error)
    }
    const timer = setTimeout(() => {
      signal?.removeEventListener("abort", stop)
      resolve()
    }, seconds * 1000)
    signal?.addEventListener("abort", stop, { once: true })
  })
}

/** One request, repeated after `Retry-After` while the answer is 429. Nothing is sent once `signal` is aborted. */
export async function patient<T>(send: () => Promise<T>, signal?: AbortSignal): Promise<T> {
  for (let repeats = 0; ; repeats++) {
    signal?.throwIfAborted()
    try {
      return await send()
    } catch (error) {
      if (!(error instanceof RateLimited) || repeats >= REPEATS) throw error
      await pause(error.retryAfter ?? 1, signal)
    }
  }
}

/** `work` over every item, in order, at most `limit` at a time. After one fails, no other is started. */
export async function atMost<T, R>(limit: number, items: T[], work: (item: T) => Promise<R>): Promise<R[]> {
  const out: R[] = []
  let next = 0
  let failed = false
  const worker = async () => {
    while (!failed && next < items.length) {
      const i = next++
      try {
        out[i] = await work(items[i]!)
      } catch (error) {
        failed = true
        throw error
      }
    }
  }
  await Promise.all(Array.from({ length: Math.min(limit, items.length) }, worker))
  return out
}

/** Runs the work it is given at most `limit` at a time, in the order it came, however many callers there are. */
export function gate(limit: number): <T>(work: () => Promise<T>) => Promise<T> {
  let open = 0
  const waiting: Array<() => void> = []
  return async <T,>(work: () => Promise<T>) => {
    while (open >= limit) await new Promise<void>((resolve) => waiting.push(resolve))
    open++
    try {
      return await work()
    } finally {
      open--
      waiting.shift()?.()
    }
  }
}
