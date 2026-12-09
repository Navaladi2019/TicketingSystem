// The test-only canary route (ADR-013 D5, PLAN-014 C4, TICK-1379). It exists only in the e2e canary
// build (`vite build --mode canary`): src/routes/router.tsx adds it under `if (__NAVA_CANARY__)`, which
// every other build compiles to `if (false)`, so this module is dropped from the production bundle.
// e2e/canary/canary.spec.ts and consolebundle.Check fail when CANARY_ROUTE_MARKER is in a production build.
//
// Until the record screens exist (P14-10), this is the screen the browser canary walks: it loads one
// record, its history and its audit entries through @nava/sdk and renders every key and value the API
// returned, so a value the server failed to mask reaches the DOM, and a record that did not load leaves
// the readable sibling out of it.
import { useQuery } from "@tanstack/react-query"
import { createRoute, useParams, type AnyRoute } from "@tanstack/react-router"

import { useApi } from "~/api/context"

export const CANARY_ROUTE_MARKER = "nava-canary-test-route"

const show = (v: unknown) => (typeof v === "string" ? v : JSON.stringify(v))

function Pairs({ testId, data }: { testId: string; data: Record<string, unknown> | undefined }) {
  return (
    <dl data-testid={testId}>
      {Object.entries(data ?? {}).map(([k, v]) => (
        <div key={k}>
          <dt>{k}</dt>
          <dd>{show(v)}</dd>
        </div>
      ))}
    </dl>
  )
}

function CanaryPage({ type, id }: { type: string; id: string }) {
  const api = useApi()
  const record = useQuery({ queryKey: ["canary", "record", type, id], queryFn: () => api.records.get(type, id), retry: false })
  const history = useQuery({ queryKey: ["canary", "history", type, id], queryFn: () => api.records.history(type, id), retry: false })
  const audit = useQuery({
    queryKey: ["canary", "audit", id],
    queryFn: () => api.audit.listPage({ subject_type: "record", subject_id: id }),
    retry: false,
  })
  const done = !record.isPending && !history.isPending && !audit.isPending
  return (
    <section data-testid={CANARY_ROUTE_MARKER} data-canary-done={done ? "1" : "0"}>
      <Pairs testId="canary-record" data={record.data?.record.data} />
      <ol data-testid="canary-history">
        {(history.data?.items ?? []).map((c, i) => (
          <li key={i}>
            <Pairs testId="canary-history-before" data={c.before} />
            <Pairs testId="canary-history-after" data={c.after} />
            <span>{c.changed.join(" ")}</span>
          </li>
        ))}
      </ol>
      <ol data-testid="canary-audit">
        {(audit.data?.items ?? []).map((e) => (
          <li key={e.id}>{show(e.diff)}</li>
        ))}
      </ol>
    </section>
  )
}

/** The route `/__canary/$type/$id` under the app's root route. */
export function canaryRoute(root: AnyRoute) {
  return createRoute({
    getParentRoute: () => root,
    path: "/__canary/$type/$id",
    component: function Canary() {
      const { type, id } = useParams({ strict: false }) as { type: string; id: string }
      return <CanaryPage type={type} id={id} />
    },
  })
}
