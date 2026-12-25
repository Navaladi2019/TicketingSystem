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

  // The solver hashes the prefix's whole blocks once: every way the rest can fall across a block boundary.
  it("returns the solution that hashing each try in full returns", () => {
    const inFull = (puzzle: string, bits: number) => {
      for (let n = 0; ; n++) {
        const solution = n.toString(36)
        const sum = sha256(new TextEncoder().encode(`${puzzle}:${solution}`))
        if (new DataView(sum.buffer).getUint32(0) >>> (32 - bits) === 0) return solution
      }
    }
    for (const length of [0, 1, 40, 52, 53, 54, 55, 62, 63, 64, 65, 100, 118, 119, 127, 128, 200]) {
      const puzzle = "p".repeat(length)
      expect(solve(puzzle, 9), `a puzzle of ${length}`).toBe(inFull(puzzle, 9))
    }
  })
})
