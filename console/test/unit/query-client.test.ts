// TICK-1453 / ADR-013-E4: the real QueryClient tells the session when the API accepted a call (so a later
// 401 redirects once) and when it refused one (so the session ends).
import { NavaProblem } from "@nava/sdk"
import { describe, expect, it, vi } from "vitest"

const markApiAccepted = vi.fn()
const expireSession = vi.fn()
vi.mock("~/auth/session", () => ({ markApiAccepted: () => markApiAccepted(), expireSession: () => expireSession() }))

const { createQueryClient } = await import("~/api/query")

describe("createQueryClient", () => {
  it("a successful query marks the API as accepted", async () => {
    await createQueryClient().fetchQuery({ queryKey: ["ok"], queryFn: () => "x" })
    expect(markApiAccepted).toHaveBeenCalledTimes(1)
    expect(expireSession).not.toHaveBeenCalled()
  })

  it("a 401 ends the session", async () => {
    const problem = new NavaProblem({ status: 401, code: "unauthorized", title: "unauthorized", detail: "", type: "urn:nava:problem:unauthorized", instance: "urn:x" } as never)
    await expect(createQueryClient().fetchQuery({ queryKey: ["no"], queryFn: () => Promise.reject(problem), retry: false })).rejects.toBe(problem)
    expect(expireSession).toHaveBeenCalledTimes(1)
  })
})
