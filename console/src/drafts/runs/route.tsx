import { useMemo, useState } from "react"
import { useParams } from "@tanstack/react-router"

import { useApi } from "~/api/context"
import { createRunClient, RunError, type RunClient } from "~/runs/client"
import { CARD_SAMPLES, createMockRunClient, sampleRuns } from "./mock"
import { RunPage } from "./RunPage"
import { SamplePage, type CardSample } from "./SamplePage"

/** The only place that names the mock. A sample run is answered by it, and any other id by the API. */
let client: ReturnType<typeof createMockRunClient> | undefined
const runs = () => (client ??= createMockRunClient({ delayMs: 150 }))
const runPath = (runId: string) => `/drafts/runs/${encodeURIComponent(runId)}`

const failing = (error: Error): RunClient => {
  const c = createMockRunClient()
  c.fail("listRuns", error, Infinity)
  return c
}

/** One client per card state, so each card stays in its own. */
const samples = (): CardSample[] => [
  { id: "error", client: failing(new Error("sample: no answer")) },
  ...Object.entries(CARD_SAMPLES).map(([id, list]) => ({ id, client: createMockRunClient({ list, delayMs: 150 }) })),
  { id: "requester", client: failing(new RunError(403, "forbidden")) },
]

export function RunsSampleDraftRoute() {
  const [cards] = useState(samples)
  return <SamplePage cards={cards} runs={sampleRuns().map((r) => r.id)} runPath={runPath} />
}

export function RunDraftRoute() {
  const { id } = useParams({ strict: false }) as { id: string }
  const api = useApi()
  const real = useMemo(() => createRunClient(api), [api])
  return <RunPage key={id} client={sampleRuns().some((r) => r.id === id) ? runs() : real} runId={id} />
}
