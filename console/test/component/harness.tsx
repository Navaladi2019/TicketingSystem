import "~/styles.css"
import type { RunDetail } from "~/runs/client"
import * as React from "react"
import { QueryClient, QueryClientProvider } from "@tanstack/react-query"
import { createMemoryHistory, RouterProvider } from "@tanstack/react-router"
import { UiLabelsProvider } from "@nava/ui"
import { NavaProblem, VersionConflict, type components, type NavaClient } from "@nava/sdk"
import axe from "axe-core"
import { render } from "vitest-browser-react"

import { ApiProvider } from "~/api/context"
import { I18nProvider, createTranslator, uiLabels } from "~/i18n/i18n"
import { createAppRouter, type RouterExtras } from "~/routes/router"

type Me = components["schemas"]["Me"]

export const ME: Me = {
  user_id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff",
  tenant_id: "7d1e8c40-1111-2222-3333-444455556666",
  groups: [],
  display_name: "Ada Lovelace",
  idp_alias: "acme",
  group_paths: [{ id: "g1", path: "service-desk" }],
  tenant_display_name: "Acme Corp",
  tenant_time_zone: "Europe/Berlin",
  time_zone: null,
}

/** An SDK stand-in typed from the generated schema: every method exists, calls are recorded. */
type NavaRecord = components["schemas"]["Record"]
type Comment = components["schemas"]["Comment"]
type RecordChange = components["schemas"]["RecordChange"]

export interface FakeType {
  key: string
  name: string
  ops: string[]
  writable?: string[]
  /** Properties the caller may read; default all of the schema's. */
  readable?: string[]
  schema?: Record<string, unknown>
  /** ADR-015: the form schema and categories the type publishes (absent on a type without categories). */
  form_schema?: Record<string, unknown>
  categories?: Record<string, unknown>
  /** ADR-014: the form layout the type publishes (absent = null, the default rendering). */
  layout?: Record<string, unknown>
  /** The published state model (EntityTypeVersion.states); default: the shipped incident one. */
  states?: Record<string, unknown>
}

export const INCIDENT_STATES = {
  initial: "new",
  states: ["new", "in_progress", "resolved", "closed"],
  transitions: [
    { from: "new", to: "in_progress" },
    { from: "new", to: "resolved" },
    { from: "in_progress", to: "resolved" },
    { from: "resolved", to: "in_progress" },
    { from: "resolved", to: "closed" },
  ],
}

/** The seeded Incident type of the story: a requester raises and reads it, a fulfiller also writes. */
// The shipped Incident type (internal/metadata/templates/incident.json): `state` is required and has a default.
export const INCIDENT_SCHEMA = {
  $schema: "https://json-schema.org/draft/2020-12/schema",
  type: "object",
  additionalProperties: false,
  required: ["short_description", "state"],
  properties: {
    short_description: { type: "string", title: "Short description", minLength: 1, maxLength: 160 },
    description: { type: "string", title: "Description", maxLength: 32000 },
    state: { type: "string", title: "State", enum: ["new", "in_progress", "resolved", "closed"], default: "new" },
    priority: { type: "integer", title: "Priority", enum: [1, 2, 3, 4], default: 3 },
    requester: { type: "string", format: "uuid", title: "Requester" },
    assignee: { type: "string", format: "uuid", title: "Assignee" },
    assignment_group: { type: "string", format: "uuid", title: "Assignment group" },
  },
}
export const REQUESTER_TYPE: FakeType = { key: "incident", name: "Incident", ops: ["read", "create", "write"], writable: ["short_description", "description", "state", "priority", "requester", "assignee", "assignment_group"], schema: INCIDENT_SCHEMA }
export const FULFILLER_TYPE: FakeType = { ...REQUESTER_TYPE, ops: ["read", "create", "write", "internal"] }

export interface FakeOver {
  /** `records.runs`: the ticket's workflow runs; none when not given. */
  runs?: (type: string, id: string, cursor?: string) => Promise<components["schemas"]["RecordRunList"]>
  /** `workflowRuns.get`: the run page's run. */
  getRun?: (id: string) => Promise<RunDetail>
  me?: Partial<Me> | Error
  timeZone?: string | Error
  myTimeZone?: string | null | Error
  setError?: Error
  principals?: components["schemas"]["PrincipalName"][]
  types?: FakeType[]
  records?: NavaRecord[]
  pageSize?: number
  commentPageSize?: number
  comments?: Comment[]
  history?: RecordChange[]
  create?: (data: Record<string, unknown>, key: string | undefined) => Promise<NavaRecord> | NavaRecord
  addComment?: (body: string, key: string | undefined) => Promise<Comment> | Comment
  getRecord?: Error
  /** Replaces the PATCH: throw a VersionConflict to simulate a second session's save. */
  update?: (patch: Record<string, unknown>, o: { version: number; state?: string }) => Promise<NavaRecord> | NavaRecord
  historyError?: Error
  /** `GET /groups`: the tenant's groups, or an error (a 403 for a non-admin). */
  groups?: components["schemas"]["GroupList"] | Error
  /** Replaces the list answer (a page with another total_state, an error, a delay). */
  list?: (type: string, o: { filter?: unknown; cursor?: string; sort?: string } | undefined) => Promise<unknown> | unknown
}

export const rec = (n: number, data: Record<string, unknown> = { short_description: "Printer on fire" }): NavaRecord => ({
  id: `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`,
  number: `INC${String(n).padStart(4, "0")}`,
  version: 1,
  schema_version: 1,
  state: "new",
  data,
  created_at: "2026-12-01T10:00:00Z",
  updated_at: "2026-12-01T10:00:00Z",
})

export function fakeApi(over: FakeOver = {}) {
  const types = over.types ?? [FULFILLER_TYPE]
  const calls = {
    principals: [] as string[][],
    runs: [] as { type: string; id: string; cursor: string | undefined }[],
    timeZone: 0,
    put: [] as Array<{ zone: string | null; etag: string; key?: string }>,
    list: [] as { type: string; filter: unknown; cursor: string | undefined; sort: string | undefined }[],
    create: [] as { type: string; data: Record<string, unknown>; key: string | undefined }[],
    comments: [] as { body: string; key: string | undefined; visibility: string | undefined }[],
    get: 0,
    update: [] as { patch: Record<string, unknown>; version: number; state: string | undefined }[],
    history: 0,
    groups: 0,
    capabilities: 0,
  }
  let etagN = 0
  const unused = async (): Promise<never> => { throw new Error("not used") }
  const api: NavaClient = {
    workflows: { list: unused, board: unused, boardRuns: unused, versions: unused, version: unused, stepTypes: unused, draft: unused, saveDraft: unused, discardDraft: unused, check: unused, publishDraft: unused, setEnabled: unused },
    guestTickets: { claim: unused, reissueCode: unused },
    me: {
      get: async () => {
        if (over.me instanceof Error) throw over.me
        return { ...ME, ...over.me }
      },
      getTimeZone: async () => {
        if (over.myTimeZone instanceof Error) throw over.myTimeZone
        const own = over.myTimeZone !== undefined ? over.myTimeZone : over.me instanceof Error ? null : (over.me?.time_zone ?? null)
        return { time_zone: own, etag: `"e${etagN}"` }
      },
      setTimeZone: async (zone, o) => {
        calls.put.push({ zone, etag: o.etag, key: o.idempotencyKey })
        if (over.setError) throw over.setError
        etagN++
        return { time_zone: zone, etag: `"e${etagN}"` }
      },
    },
    principals: {
      list: async (ids) => {
        calls.principals.push([...ids])
        return (over.principals ?? []).filter((p) => ids.includes(p.id))
      },
    },
    groups: {
      list: async () => {
        calls.groups++
        if (over.groups instanceof Error) throw over.groups
        return over.groups ?? { items: [], truncated: false }
      },
    },
    tenantSettings: {
      getTimeZone: async () => {
        calls.timeZone++
        if (over.timeZone instanceof Error) throw over.timeZone
        return { time_zone: over.timeZone ?? "Europe/Berlin" }
      },
      getTheme: async () => ({ light: {}, etag: '"t0"' }),
      setTheme: async () => { throw new Error("not used") },
      getAccessTwoPerson: async () => ({ enabled: true, etag: '"s1"' }),
      setAccessTwoPerson: async (enabled) => ({ enabled, etag: '"s2"' }),
    },
    accessChangeRequests: {
      list: async () => ({ items: [] }),
      get: async () => { throw new NavaProblem({ status: 404, code: "not_found", title: "not found", detail: "" }) },
      fileAcl: async () => { throw new Error("not used") },
      fileSetting: async () => { throw new Error("not used") },
      approve: async () => { throw new Error("not used") },
      reject: async () => { throw new Error("not used") },
      withdraw: async () => { throw new Error("not used") },
    },
    workflowRuns: {
      get: async (id) => {
        if (!over.getRun) throw new Error("not used")
        return (await over.getRun(id)) as components["schemas"]["WorkflowRun"]
      },
      stop: async () => { throw new Error("not used") },
      retry: async () => { throw new Error("not used") },
    },
    records: {
      list: async function* () {},
      runs: async (type, id, o) => {
        calls.runs.push({ type, id, cursor: o?.cursor })
        return over.runs ? over.runs(type, id, o?.cursor) : { items: [] }
      },
      listPage: async (type, o) => {
        calls.list.push({ type, filter: o?.filter, cursor: o?.cursor, sort: o?.sort })
        if (over.list) return (await over.list(type, o)) as never
        const all = over.records ?? []
        const size = over.pageSize ?? 100
        const from = o?.cursor ? Number(o.cursor) : 0
        const items = all.slice(from, from + size)
        const next = from + size < all.length ? { next_cursor: String(from + size) } : {}
        return { items, ...next, total: all.length, total_state: "exact" } as never
      },
      get: async (_type, id) => {
        calls.get++
        if (over.getRecord) throw over.getRecord
        const record = (over.records ?? []).find((r) => r.id === id)
        if (!record) throw new NavaProblem({ status: 404, code: "not_found", title: "not found", detail: "" })
        return { record, version: record.version }
      },
      create: async (type, data, o) => {
        calls.create.push({ type, data, key: o?.idempotencyKey })
        if (over.create) return over.create(data, o?.idempotencyKey)
        const made = rec(900 + (over.records?.length ?? 0), data)
        over.records = [...(over.records ?? []), made]
        return made
      },
      update: async (_t, id, patch, o) => {
        calls.update.push({ patch, version: o.version, state: o.state })
        if (over.update) return over.update(patch, o)
        const all = over.records ?? []
        const at = all.findIndex((r) => r.id === id)
        const old = all[at]
        if (!old) throw new NavaProblem({ status: 404, code: "not_found", title: "not found", detail: "" })
        if (old.version !== o.version) throw new VersionConflict({ status: 412, code: "version_conflict", title: "stale", detail: "" })
        const data: Record<string, unknown> = { ...old.data }
        for (const [k, v] of Object.entries(patch)) {
          if (v === null) delete data[k]
          else data[k] = v
        }
        const made = { ...old, data, state: o.state ?? old.state, version: old.version + 1 }
        over.records = all.map((r, i) => (i === at ? made : r))
        return made
      },
      transitions: { list: async () => [], take: async () => { throw new Error("not used") } },
      history: async () => {
        calls.history++
        if (over.historyError) throw over.historyError
        return { items: over.history ?? [] }
      },
      comments: {
        list: async (_t, _i, o) => {
          const all = over.comments ?? []
          const size = over.commentPageSize ?? all.length
          const from = o?.cursor ? Number(o.cursor) : 0
          const next = from + size < all.length ? { next_cursor: String(from + size) } : {}
          return { items: all.slice(from, from + size), ...next } as never
        },
        add: async (_t, _i, body, o) => {
          calls.comments.push({ body, key: o?.idempotencyKey, visibility: o?.visibility })
          if (over.addComment) return over.addComment(body, o?.idempotencyKey)
          return { id: "c-new", record_id: "r", visibility: "public", body, author_id: ME.user_id, author_label: null, created_at: "2026-12-01T11:00:00Z" }
        },
      },
    },
    audit: {
      listPage: async () => {
        throw new Error("not used")
      },
      export: async () => {
        throw new Error("not used")
      },
    },
    entityTypes: {
      get: async (key) => {
        const t = types.find((x) => x.key === key)
        if (!t) throw new NavaProblem({ status: 404, code: "not_found", title: "not found", detail: "" })
        return { key, name: t.name, schema: t.schema ?? INCIDENT_SCHEMA, states: t.states ?? INCIDENT_STATES, ...(t.form_schema ? { form_schema: t.form_schema } : {}), ...(t.categories ? { categories: t.categories } : {}), layout: t.layout ?? null } as never
      },
      list: async () => ({ items: types.map((t) => ({ key: t.key, name: t.name, number_prefix: "INC", numbering_mode: "gaps" as const, current_version: 1, updated_at: "2026-12-01T10:00:00Z" })) }),
      capabilities: async (key) => {
        calls.capabilities++
        const t = types.find((x) => x.key === key)
        if (!t) throw new NavaProblem({ status: 404, code: "not_found", title: "not found", detail: "" })
        return { ops: t.ops, readable: t.readable ?? Object.keys((t.schema ?? INCIDENT_SCHEMA).properties as object), writable: ("writable" in t ? t.writable : []) as string[] }
      },
      // The admin screens have their own fake (admin-fake.tsx).
      create: async () => { throw new Error("not used") },
      publish: async () => { throw new Error("not used") },
      version: async () => { throw new Error("not used") },
      backfillFailures: async () => { throw new Error("not used") },
    },
    access: {
      get: async () => { throw new NavaProblem({ status: 404, code: "not_found", title: "not found", detail: "" }) },
      put: async () => { throw new Error("not used") },
      evaluate: async () => { throw new Error("not used") },
      explain: async () => { throw new Error("not used") },
    },
  }
  return { api, calls }
}

export function Providers({ api, children, queryClient }: { api: NavaClient; children: React.ReactNode; queryClient?: QueryClient }) {
  const [client] = React.useState(() => queryClient ?? new QueryClient({ defaultOptions: { queries: { retry: false } } }))
  return (
    <I18nProvider locale="en">
      <UiLabelsProvider labels={uiLabels(createTranslator("en"))}>
        <QueryClientProvider client={client}>
          <ApiProvider api={api}>{children}</ApiProvider>
        </QueryClientProvider>
      </UiLabelsProvider>
    </I18nProvider>
  )
}

export function renderApp(api: NavaClient, path = "/portal", extras?: RouterExtras) {
  const router = createAppRouter(new QueryClient(), createMemoryHistory({ initialEntries: [path] }), undefined, extras)
  return render(
    <Providers api={api}>
      <RouterProvider router={router} />
    </Providers>,
  )
}

export function renderState(api: NavaClient, ui: React.ReactNode) {
  return render(<Providers api={api}>{ui}</Providers>)
}

/** Serious and critical axe violations in the document, as readable strings. */
export async function axeViolations(root: Element = document.body): Promise<string[]> {
  // A colour transition still running (a tab button that just lost its fill) gives axe a half-way colour: wait it out.
  for (let i = 0; i < 50 && document.getAnimations().some((a) => a.playState === "running"); i++) await new Promise((r) => setTimeout(r, 20))
  const result = await axe.run(root, { resultTypes: ["violations"] })
  return result.violations.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => `${v.id}: ${v.nodes.map((n) => n.target.join(" ")).join(", ")}`)
}

/** The computed colour of a --nava-color-* token, to compare an element's colour with. */
export function tokenColour(name: string): string {
  const probe = document.body.appendChild(document.createElement("div"))
  probe.style.backgroundColor = `var(--nava-color-${name})`
  const colour = getComputedStyle(probe).backgroundColor
  probe.remove()
  return colour
}
