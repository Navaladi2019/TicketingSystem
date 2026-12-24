import { solve } from "./puzzle"

// A dedicated worker: the page stays responsive while this runs.
self.onmessage = (e: MessageEvent<{ puzzle: string; bits: number }>) => self.postMessage(solve(e.data.puzzle, e.data.bits))
