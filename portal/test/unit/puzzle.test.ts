import { createHash, randomBytes } from "node:crypto"
import { describe, expect, it } from "vitest"

import { sha256, solve } from "../../src/puzzle"

const node = (s: string) => createHash("sha256").update(s).digest()

describe("bot puzzle", () => {
  it("hashes as SHA-256 does, at every block boundary", () => {
    for (let n = 0; n <= 200; n++) {
      const s = randomBytes(n).toString("base64url").slice(0, n)
      expect(Buffer.from(sha256(new TextEncoder().encode(s))).toString("hex")).toBe(node(s).toString("hex"))
    }
  })

  it("finds a solution with the asked zero bits, short enough for the server", () => {
    const solution = solve("puzzle", 12)
    const h = node(`puzzle:${solution}`)
    expect(h[0]).toBe(0)
    expect(h[1]! >> 4).toBe(0)
    expect(solution.length).toBeGreaterThan(0)
    expect(solution.length).toBeLessThanOrEqual(64)
  })
})
