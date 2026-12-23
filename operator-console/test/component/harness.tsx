import "~/styles.css"
import * as React from "react"
import { createMemoryHistory } from "@tanstack/react-router"
import axe from "axe-core"
import { expect } from "vitest"
import { page } from "vitest/browser"
import { render } from "vitest-browser-react"

import { App } from "~/App"
import { OperatorProblem, type AuditEntry, type OperatorApi, type TenantSummary } from "~/api/operator"
import { createQueryClient } from "~/shared/query"

export const ID_A = "9f4a8c12-4b3e-4c9a-91d2-7a08b1c4e301"
export const ID_B = "4c19b0e2-0000-4000-8000-000000008a40"
export const ID_C = "7b2e11a9-0000-4000-8000-000000001c05"
export const ID_D = "2d81f4c0-0000-4000-8000-000000005b77"

export const NOW = Date.parse("2026-12-20T14:10:00Z")

export const tenant = (over: Partial<TenantSummary> = {}): TenantSummary => ({
  id: ID_A,
  display_name: "Acme Logistics",
  state: "active",
  state_version: 3,
  domains: ["acme.example", "acme-ops.example"],
  created_at: "2026-12-20T14:10:00Z",
  cleanup_pending: false,
  ...over,
})

type Handler<K extends keyof OperatorApi> = (...a: Parameters<OperatorApi[K]>) => ReturnType<OperatorApi[K]>
export interface Fake {
  api: OperatorApi
  calls: Array<{ op: string; args: unknown[] }>
}

/** An API stand-in: each operation answers from a handler, and every call is recorded. */
export function fakeApi(h: Partial<{ [K in keyof OperatorApi]: Handler<K> }> = {}): Fake {
  const calls: Fake["calls"] = []
  const wrap =
    <K extends keyof OperatorApi>(op: K, fallback: Handler<K>) =>
    (...args: Parameters<OperatorApi[K]>) => {
      calls.push({ op, args })
      return ((h[op] as Handler<K> | undefined) ?? fallback)(...args)
    }
  const api: OperatorApi = {
    listTenants: wrap("listTenants", async () => ({ tenants: [] })) as OperatorApi["listTenants"],
    getTenant: wrap("getTenant", async () => ({ tenant: tenant(), etag: '"3"' })) as OperatorApi["getTenant"],
    listAudit: wrap("listAudit", async () => ({ entries: [] })) as OperatorApi["listAudit"],
    onboard: wrap("onboard", async () => ({ tenant_id: ID_A, state: "active" as const })) as OperatorApi["onboard"],
    setState: wrap("setState", async (id) => ({ id, state: "suspended" as const, state_version: 4 })) as OperatorApi["setState"],
  }
  return { api, calls }
}

export const problem = (status: number, code = "", fields: Array<{ pointer: string }> = [], etag?: string) => new OperatorProblem({ status, code, fields, ...(etag ? { etag } : {}) })

export const audit = (over: Partial<AuditEntry> = {}): AuditEntry => ({ id: "e1", occurred_at: "2026-12-20T16:40:00Z", action: "state_change", actor: "operator:op-0142", before_state: "suspended", after_state: "active", reason_code: "payment_received", reference: "FIN-2091", ...over })

export interface Mount {
  path?: string
  fake: Fake
  /** A fixed value; leave it out to let a 403 from any call switch the app, as main.tsx does. */
  forbidden?: boolean
  phase?: "authenticated" | "error" | "starting"
  signOut?: () => void
  signInAgain?: () => void
}

/** What main.tsx does: a 403 from any query or mutation turns the flag on, and the whole app shows Not allowed. */
/** The query client of the app that was mounted last, for tests that look at what the cache holds. */
export let lastQueryClient: ReturnType<typeof createQueryClient> | undefined

function Harness({ fake, session, actions, history, fixed }: { fake: Fake; session: { phase: "authenticated" | "error" | "starting"; name: string }; actions: { signOut: () => void; signInAgain: () => void }; history: ReturnType<typeof createMemoryHistory>; fixed: boolean | undefined }) {
  const [flag, setFlag] = React.useState(false)
  const queryClient = React.useMemo(() => createQueryClient(() => setFlag(true)), [])
  lastQueryClient = queryClient
  return <App api={fake.api} queryClient={queryClient} locale="en" session={session} actions={actions} history={history} now={() => NOW} forbidden={fixed ?? flag} />
}

export async function mount({ path = "/tenants", fake, forbidden,  phase = "authenticated", signOut = () => {}, signInAgain = () => {} }: Mount) {
  const history = createMemoryHistory({ initialEntries: [path] })
  const screen = await render(<Harness fake={fake} session={{ phase, name: "Maya Chen" }} actions={{ signOut, signInAgain }} history={history} fixed={forbidden} />)
  return { ...screen, history }
}

/** axe on the current document: serious and critical violations fail the test. */
export async function expectNoAxeViolations(context: Element = document.body) {
  const result = await axe.run(context, { runOnly: ["wcag2a", "wcag2aa", "wcag21aa"] })
  const bad = result.violations.filter((v) => v.impact === "serious" || v.impact === "critical")
  expect(bad.map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`)).toEqual([])
}

/** A field by its label's start: a required field's label carries a star and "(required)" after its name. */
export const L = (name: string) => page.getByLabelText(new RegExp(`^${name.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")}`))
