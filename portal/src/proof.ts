// The bot puzzle before a request that anyone can make (ADR-017 D6).
import { NavaProblem, type PortalClient } from "@nava/sdk"

import type { Solve } from "./solver"

export interface Proof {
  puzzle: string
  solution: string
}

/** A puzzle lives five minutes and is good once: a refused proof gets one fresh puzzle. */
export async function withProof<T>(portal: PortalClient, solve: Solve, send: (proof: Proof) => Promise<T>): Promise<T> {
  const attempt = async () => {
    const { puzzle, bits } = await portal.puzzle()
    return send({ puzzle, solution: await solve(puzzle, bits) })
  }
  return attempt().catch((e: unknown) => {
    if (e instanceof NavaProblem && e.code === "bot_proof_refused") return attempt()
    throw e
  })
}
