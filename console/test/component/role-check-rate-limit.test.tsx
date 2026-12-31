// TICK-1970, Build 10: the shell's role check asks for every record type's capabilities, on every page. It must not
// run into the API's own rate limit.
import { describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"
import { RateLimited, type NavaClient } from "@nava/sdk"

import { fakeApi, FULFILLER_TYPE, ME, rec, renderApp } from "./harness"

vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), signIn: vi.fn(), signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn() }))

const GROUP = "11111111-1111-4111-8111-111111111111"
const limited = () => new RateLimited({ status: 429, code: "rate_limited", title: "rate limited", detail: "" }, 0)

/** A fulfiller's console over `count` types, where the role check's requests can be refused and are counted. */
function setup(count: number, refuse: { list?: number; type?: string; times?: number } = {}) {
  const types = Array.from({ length: count }, (_, i) => (i === 0 ? FULFILLER_TYPE : { ...FULFILLER_TYPE, key: `type_${i}`, name: `Type ${i}` }))
  const { api } = fakeApi({ me: { groups: [GROUP], group_paths: [{ id: GROUP, path: "/service-desk" }] }, types, records: [rec(1, { short_description: "Printer on fire", requester: ME.user_id })] })
  const open = { now: 0, most: 0 }
  const asked = { list: 0, types: [] as string[] }
  let listRefusals = refuse.list ?? 0
  let typeRefusals = refuse.times ?? 0
  const real = api.entityTypes
  const limitedApi: NavaClient = {
    ...api,
    entityTypes: {
      ...real,
      list: async (o) => {
        asked.list++
        if (listRefusals-- > 0) throw limited()
        return real.list(o)
      },
      capabilities: async (key) => {
        asked.types.push(key)
        open.most = Math.max(open.most, ++open.now)
        try {
          await new Promise((r) => setTimeout(r, 5))
          if (key === refuse.type && typeRefusals-- > 0) throw limited()
          return await real.capabilities(key)
        } finally {
          open.now--
        }
      },
    },
  }
  return { api: limitedApi, open, asked }
}

const opened = () => expect.element(page.getByRole("link", { name: "Open INC0001" }), { timeout: 8000 }).toBeVisible()

describe("the role check under the rate limit", () => {
  it("has at most 5 capability requests open at once with 120 types", async () => {
    const { api, open, asked } = setup(120)
    await renderApp(api, "/workspace")
    await opened()
    await expect.poll(() => new Set(asked.types).size).toBe(120)
    expect(open.most).toBe(5)
  })

  it("repeats one refused type and the refused list, and a gated page still opens", async () => {
    const { api, asked } = setup(8, { list: 1, type: "type_3", times: 1 })
    await renderApp(api, "/workspace")
    await opened()
    expect(asked.types.filter((k) => k === "type_3")).toHaveLength(2)
    expect(asked.list).toBeGreaterThanOrEqual(2)
  })

  it("ends in today's error for a type that is always refused, after 3 repeats", async () => {
    const { api, asked } = setup(8, { type: "type_3", times: Infinity })
    await renderApp(api, "/workspace")
    await expect.element(page.getByRole("alert"), { timeout: 8000 }).toBeVisible()
    await new Promise((r) => setTimeout(r, 300))
    expect(asked.types.filter((k) => k === "type_3")).toHaveLength(4)
    expect(document.querySelector('a[aria-label="Open INC0001"]')).toBeNull()
  })
})
