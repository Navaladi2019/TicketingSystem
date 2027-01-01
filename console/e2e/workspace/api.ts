// The stub nava-core of the workspace journeys (TICK-1384, TICK-1385): 30 incidents, the queue list, create, and the
// ticket's record, PATCH with `If-Match` (412 on a stale version), comments (a work note is listed only to a caller
// holding `internal`) and history. `ctl` lets a test play a second session or switch the caller's rights.
import type { StubOptions } from "../stub-server.ts"

export const ME = "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff"
export const OTHER = "5c5c5c5c-aaaa-4bbb-8ccc-dddd00000001"
export const GROUP = "11111111-1111-4111-8111-111111111111"
export const GROUP2 = "22222222-2222-4222-8222-222222222222"
export const at = "2026-12-01T10:00:00Z"
const PAGE = 25
const STATES = ["new", "in_progress", "resolved", "closed"]
// The incident type's real model (internal/metadata/templates/incident.json): no way from `new` straight to `resolved`.
const MODEL_STATES = [...STATES, "cancelled"]
export const FULFILLER_OPS = ["read", "create", "write", "internal"]
export const REQUESTER_OPS = ["read", "create", "write"]

type Rec = Record<string, unknown> & { id: string; version: number; state: string; data: Record<string, unknown> }
interface Change { at: string; actor_id: string; source: string; action: "create" | "update"; subject?: string; changed: string[]; before?: Record<string, unknown>; after: Record<string, unknown> }
interface Comment { id: string; record_id: string; visibility: string; body: string; author_id: string; created_at: string }

export interface WorkspaceStub {
  api: NonNullable<StubOptions["api"]>
  ctl: {
    ops: string[]
    records: Rec[]
    patches: { id: string; ifMatch: string; body: unknown }[]
    comments: Comment[]
    /** Properties the policy masks from the caller: out of the record, out of readable and writable (ADR-013-E5). */
    masked: string[]
    /** The tenant's groups for `GET /groups`; `admin` false answers 403 `forbidden` (ADR-013-A2 A2-3). */
    groups: { id: string; path: string }[]
    admin: boolean
    /** While true the list honours `filter[assignment_group]` (`in` and `[empty]`), as the real API does; off, it ignores the group. */
    byGroup: boolean
    /** While true the runs of a record answer 403, as they do to the person who raised it (ADR-024 D8). */
    runsRefused: boolean
    /** While true every PATCH answers 500 (a save that fails). */
    failPatches: boolean
    /** A second session's save: changes the record and bumps its version. */
    otherSessionSaves(id: string, data: Record<string, unknown>, state?: string): void
  }
}

const problem = (status: number, code: string) => ({ type: `urn:nava:problem:${code}`, title: code, status, code, detail: "" })

export function workspaceApi(): WorkspaceStub {
  const ctl: WorkspaceStub["ctl"] = {
    ops: FULFILLER_OPS,
    patches: [],
    failPatches: false,
    groups: [],
    admin: false,
    byGroup: false,
    masked: [],
    comments: [],
    runsRefused: false,
    records: Array.from({ length: 30 }, (_, i) => ({
      id: `00000000-0000-4000-8000-${String(i + 1).padStart(12, "0")}`,
      number: `INC${String(i + 1).padStart(4, "0")}`,
      version: 1,
      schema_version: 1,
      state: i < 27 ? STATES[i % 2]! : "resolved",
      data: { short_description: `Ticket ${i + 1}`, requester: ME },
      assignment_group: { id: GROUP, removed: false },
      created_at: at,
      updated_at: at,
    })),
    otherSessionSaves(id, data, state) {
      const r = ctl.records.find((x) => x.id === id)!
      patch(r, data, state, OTHER)
    },
  }
  const histories = new Map<string, Change[]>()
  const stored = new Map<string, unknown>()
  const props = ["short_description", "description", "state", "priority", "requester", "assignee", "assignment_group"]
  const schema = {
    type: "object",
    additionalProperties: false,
    required: ["short_description", "state"],
    properties: {
      short_description: { type: "string", title: "Short description" },
      description: { type: "string", title: "Description" },
      state: { type: "string", title: "State", enum: MODEL_STATES, default: "new" },
      priority: { type: "integer", title: "Priority", enum: [1, 2, 3, 4] },
      requester: { type: "string", format: "uuid", title: "Requester" },
      assignee: { type: "string", format: "uuid", title: "Assignee" },
      assignment_group: { type: "string", format: "uuid", title: "Assignment group" },
    },
  }
  const states = {
    initial: "new",
    states: MODEL_STATES,
    transitions: [
      { from: "new", to: "in_progress" },
      { from: "in_progress", to: "resolved" },
      { from: "resolved", to: "closed" },
      { from: "resolved", to: "in_progress" },
      { from: "new", to: "cancelled" },
      { from: "in_progress", to: "cancelled" },
    ],
  }
  function patch(r: Rec, data: Record<string, unknown>, state: string | undefined, actor: string) {
    const before: Record<string, unknown> = {}
    const after: Record<string, unknown> = {}
    for (const [k, v] of Object.entries(data)) {
      before[k] = r.data[k]
      if (v === null) delete r.data[k]
      else r.data[k] = v
      after[k] = v
      if (k === "assignment_group" && typeof v === "string") r.assignment_group = { id: v, removed: false }
    }
    if (state !== undefined) {
      before.state = r.state
      after.state = state
      r.state = state
    }
    r.version++
    r.updated_at = at
    const list = histories.get(r.id) ?? []
    list.unshift({ at, actor_id: actor, source: "api", action: "update", changed: Object.keys(after).map((k) => (k === "state" ? "/state" : `/data/${k}`)), before, after })
    histories.set(r.id, list)
  }
  const api: WorkspaceStub["api"] = (path, q, req) => {
    const key = String(req.headers["idempotency-key"] ?? "")
    if (path === "/api/v1/entity-types/incident/capabilities") return { status: 200, body: { ops: ctl.ops, readable: props.filter((k) => !ctl.masked.includes(k)), writable: ctl.ops.includes("write") ? props.filter((k) => !ctl.masked.includes(k)) : [] } }
    if (path === "/api/v1/entity-types/incident") return { status: 200, body: { key: "incident", name: "Incident", version: 1, current: true, schema, states } }
    if (path === "/api/v1/records/incident" && req.method === "POST") {
      const sent = (req.body as { data: Record<string, unknown> }).data
      if (!stored.has(key)) {
        const n = ctl.records.length + 1
        const made: Rec = { id: `00000000-0000-4000-8000-${String(n).padStart(12, "0")}`, number: `INC${String(n).padStart(4, "0")}`, version: 1, schema_version: 1, state: "new", data: { ...sent, requester: ME }, created_at: at, updated_at: at }
        ctl.records.push(made)
        stored.set(key, made)
      }
      return { status: 201, body: stored.get(key) }
    }
    if (path === "/api/v1/records/incident") {
      const wanted = q.get("filter[state][in]")?.split(",")
      const empty = q.get("filter[assignment_group][empty]")
      if (empty !== null) {
        // The real API: a masked property is 400 masked_field, any value but `true` is 400 validation_failed.
        if (ctl.masked.includes("assignment_group")) return { status: 400, body: problem(400, "masked_field") }
        if (empty !== "true") return { status: 400, body: problem(400, "validation_failed") }
      }
      const inGroups = q.get("filter[assignment_group][in]")?.split(",")
      const matching = ctl.records.filter((r) => {
        if (wanted && !wanted.includes(String(r.state))) return false
        const group = (r.assignment_group as { id: string } | undefined)?.id
        if (empty === "true") return group === undefined
        return !ctl.byGroup || !inGroups || (group !== undefined && inGroups.includes(group))
      })
      const from = Number(q.get("cursor") ?? 0)
      const items = matching.slice(from, from + PAGE)
      return { status: 200, body: { items, ...(from + PAGE < matching.length ? { next_cursor: String(from + PAGE) } : {}), total: matching.length, total_state: "exact" } }
    }
    if (path === "/api/v1/groups") return ctl.admin ? { status: 200, body: { items: ctl.groups, truncated: false } } : { status: 403, body: problem(403, "forbidden") }
    if (path === "/api/v1/principals") {
      return { status: 200, body: { items: [{ id: ME, kind: "user", display_name: "Ada Lovelace" }, { id: OTHER, kind: "user", display_name: "Grace Hopper" }] } }
    }
    // TICK-1412: the portal request view asks for the requester's actions; this journey offers none.
    if (/^\/api\/v1\/records\/incident\/[0-9a-f-]{36}\/transitions$/.test(path)) return { status: 200, body: [] }
    if (path === "/api/v1/workflow-runs/99999999-9999-4999-8999-999999999999") {
      return { status: 200, body: { id: "99999999-9999-4999-8999-999999999999", workflow: { key: "escalation", name: "Network incident escalation", version: 1, current_version: 1 }, state: "waiting", result: null, record: { entity: "incident", id: "00000000-0000-4000-8000-000000000001", number: "INC0001", title: "Printer on fire" }, started_at: "2026-12-08T09:14:00Z", ended_at: null, started_by: "record.created", on_hold: false, can_stop: false, steps: [{ key: "wait", label: "Wait two days", type: "timer", status: "current", at: "2026-12-08T09:14:00Z", exit: null, exit_label: null, waiting_until: "2026-12-10T09:14:00Z", ai_run_id: null }], earlier_steps_missing: false, further_steps_hidden: false, failure: null, retry: null, retry_of: null, retried_by: null } }
    }
    if (/^\/api\/v1\/records\/incident\/[0-9a-f-]{36}\/runs$/.test(path)) {
      if (ctl.runsRefused) return { status: 403, body: problem(403, "forbidden") }
      return { status: 200, body: { items: [{ id: "99999999-9999-4999-8999-999999999999", workflow: { key: "escalation", name: "Network incident escalation" }, state: "running", result: null, can_open: true, retry_of: null, started_at: null }] } }
    }
    const m = /^\/api\/v1\/records\/incident\/([0-9a-f-]{36})(\/comments|\/history)?$/.exec(path)
    if (m) {
      const r = ctl.records.find((x) => x.id === m[1])
      if (!r) return { status: 404, body: problem(404, "not_found") }
      if (m[2] === "/comments" && req.method === "POST") {
        const b = req.body as { visibility: string; body: string }
        if (b.visibility === "internal" && !ctl.ops.includes("internal")) return { status: 403, body: problem(403, "forbidden") }
        if (!stored.has(key)) {
          const c: Comment = { id: `c${ctl.comments.length + 1}`.padEnd(36, "0"), record_id: r.id, visibility: b.visibility, body: b.body, author_id: ME, created_at: at }
          ctl.comments.push(c)
          const list = histories.get(r.id) ?? []
          list.unshift({ at, actor_id: ME, source: "api", action: "create", subject: "comment", changed: [], after: c as unknown as Record<string, unknown> })
          histories.set(r.id, list)
          stored.set(key, c)
        }
        return { status: 201, body: stored.get(key) }
      }
      if (m[2] === "/comments") return { status: 200, body: { items: ctl.comments.filter((c) => c.record_id === r.id && (c.visibility === "public" || ctl.ops.includes("internal"))) } }
      if (m[2] === "/history") {
        const all = histories.get(r.id) ?? []
        return { status: 200, body: { items: [...all.filter((c) => c.subject !== "comment" || (c.after.visibility === "public" || ctl.ops.includes("internal"))), { at, actor_id: ME, source: "api", action: "create", changed: [], after: {} }] } }
      }
      if (req.method === "PATCH") {
        const ifMatch = String(req.headers["if-match"] ?? "")
        ctl.patches.push({ id: r.id, ifMatch, body: req.body })
        if (ctl.failPatches) return { status: 500, body: problem(500, "internal") }
        if (ifMatch !== `W/"${r.version}"`) return { status: 412, body: problem(412, "version_conflict"), headers: { etag: `W/"${r.version}"` } }
        const b = req.body as { data?: Record<string, unknown>; state?: string }
        patch(r, b.data ?? {}, b.state, ME)
        return { status: 200, body: r }
      }
      // What the caller reads: a masked property is not in the record, and a masked state reads "".
      const seen = { ...r, data: Object.fromEntries(Object.entries(r.data).filter(([k]) => !ctl.masked.includes(k))), state: ctl.masked.includes("state") ? "" : r.state }
      return { status: 200, body: seen }
    }
    return undefined
  }
  return { api, ctl }
}
