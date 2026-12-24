export type Solve = (puzzle: string, bits: number) => Promise<string>

/** Solves one puzzle in a worker of this origin, and ends the worker. */
export const solveInWorker: Solve = (puzzle, bits) =>
  new Promise((resolve, reject) => {
    const worker = new Worker(new URL("./puzzle.worker.ts", import.meta.url), { type: "module" })
    worker.onmessage = (e: MessageEvent<string>) => {
      worker.terminate()
      resolve(e.data)
    }
    worker.onerror = () => {
      worker.terminate()
      reject(new Error("puzzle worker failed"))
    }
    worker.postMessage({ puzzle, bits })
  })
