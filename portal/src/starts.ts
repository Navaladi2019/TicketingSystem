// The guest starts of this page. One the person left is ignored, but its cookie still replaces the browser's session,
// so whatever signs them in waits for it first: the later sign-in wins (TICK-1727).
const ignore = () => {}

export interface Starts {
  track: <T>(request: Promise<T>) => Promise<T>
  /** Every start sent so far has been answered, or has failed. */
  settled: () => Promise<unknown>
}

export function createStarts(): Starts {
  const sent = new Set<Promise<unknown>>()
  return {
    track: (request) => {
      const done: Promise<unknown> = request.then(ignore, ignore).then(() => sent.delete(done))
      sent.add(done)
      return request
    },
    settled: () => Promise.all(sent),
  }
}
