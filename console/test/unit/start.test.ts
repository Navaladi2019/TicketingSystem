import { describe, expect, it, vi } from "vitest"

import { createStarter } from "~/start"

const fake = () => {
  const session = { start: vi.fn(() => Promise.resolve()) }
  return { session, init: vi.fn(() => Promise.resolve({ session: session as never, config: { issuer: "i", client_id: "c", build_id: "b" } })) }
}

describe("createStarter", () => {
  it("starts the session once however many times it is called (StrictMode)", async () => {
    const { session, init } = fake()
    const start = createStarter(init, undefined)
    await Promise.all([start(), start()])
    expect(init).toHaveBeenCalledTimes(1)
    expect(session.start).toHaveBeenCalledTimes(1)
  })

  it("a drafts chunk that fails to load rejects, so the error screen shows, and the session is not started (TICK-1453)", async () => {
    const { session, init } = fake()
    const start = createStarter(init, () => Promise.reject(new Error("Failed to fetch dynamically imported module")))
    await expect(start()).rejects.toThrow("dynamically imported")
    expect(session.start).not.toHaveBeenCalled()
  })

  it("hands the drafts' routes on when they load", async () => {
    const { init } = fake()
    const extras = { x: 1 } as never
    expect((await createStarter(init, () => Promise.resolve(extras))()).extras).toBe(extras)
  })
})
