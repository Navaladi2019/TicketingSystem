// The canary stack on the e2e stub (e2e/stub-server.ts): it answers the record, history and audit
// routes as nava-core answers the masked role (getRecord drops a masked property, getRecordHistory
// drops it from before/after/changed, listAuditEntries keeps the op's path with {"redacted":"mask"}).
// The two negative fixtures break exactly one half of the check each:
//   - "mask removed": the server forgets the mask, so CANARY-M and the key reach the browser;
//   - "record not loaded": the record is not there (404), so CANARY-V never reaches the screen;
//   - "history fetch fails" and "history redirect leak" (N4): the history call is dropped, or answered with a
//     302 whose target carries CANARY-M. The harness must report both as violations, not pass them unseen.
//   - "record get fails": only GET /records/{type}/{id} fails (500); history and audit still carry
//     CANARY-V, so only the screen's per-part check can turn the walk red.
import type { StubOptions } from "../stub-server.ts"
import type { Canary, CanaryStack } from "./harness.ts"

export type Fixture = "masked" | "remove op" | "mask removed" | "record not loaded" | "record get fails" | "history fetch fails" | "history redirect leak"

/**
 * A type with categories (ADR-015 D11), the canary in the category field `secret`, a record in the category that has it.
 * "field": the role may not read `secret`. "category": the role may not read the category, so not one field of it.
 */
export type CategoryMask = "field" | "category"

const CATEGORY = "canary_category"
const CATEGORY_FIELDS = ["canary_serial", "canary_app"]

export interface StubCanaryStack extends CanaryStack {
  /** The /api/v1 hook to pass to startStub. */
  api: NonNullable<StubOptions["api"]>
}

const notFound = { type: "urn:nava:problem:not_found", title: "not found", status: 404, code: "not_found", detail: "" }

export function stubCanaryStack(fixture: Fixture = "masked", mask?: CategoryMask): StubCanaryStack {
  let c: Canary | undefined
  const forgotten = fixture === "mask removed"
  // What the role may read of the category and its fields.
  const readableCategory = () => (mask === undefined ? [] : mask === "category" && !forgotten ? [] : [CATEGORY, ...CATEGORY_FIELDS, ...(forgotten ? [c!.maskedKey] : [])])
  const at = "2026-12-01T10:00:00Z"
  const data = (old = false): Record<string, unknown> => {
    const d: Record<string, unknown> = { title: "canary", [c!.visibleKey]: old ? "before" : c!.visible }
    if (forgotten) d[c!.maskedKey] = c!.masked
    if (readableCategory().length > 0) Object.assign(d, { [CATEGORY]: "hardware", canary_serial: "S1" })
    return d
  }
  const changed = () => [`/data/${c!.visibleKey}`, ...(fixture === "mask removed" ? [`/data/${c!.maskedKey}`] : [])]
  const record = () => ({
    id: c!.recordId,
    number: "CAN0001",
    version: 2,
    schema_version: 1,
    state: "new",
    data: data(),
    created_at: at,
    updated_at: at,
  })
  const history = () => ({
    items: [
      { at, actor_id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff", source: "api", action: "update", changed: changed(), before: data(true), after: data() },
      { at, actor_id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff", source: "api", action: "create", changed: [], after: data(true) },
    ],
  })
  const audit = () => ({
    items: [
      {
        id: "0e000000-0000-4000-8000-000000000001",
        occurred_at: at,
        domain: "record",
        action: "update",
        subject_type: "record",
        subject_id: c!.recordId,
        source: "api",
        causation_depth: 0,
        backfilled: false,
        diff_truncated: false,
        diff_nul_escaped: false,
        diff_redacted: fixture !== "mask removed",
        diff: [
          fixture === "remove op"
            ? { op: "remove", path: `/data/${c!.maskedKey}` } // nava-core returns a masked remove unchanged: no value (N2)
            : { op: "replace", path: `/data/${c!.maskedKey}`, value: fixture === "mask removed" ? c!.masked : { redacted: "mask" } },
          { op: "replace", path: `/data/${c!.visibleKey}`, value: c!.visible },
        ],
      },
    ],
  })

  // The type as the masked role sees it: `secret` is in the schema (the schema is not masked) but not in
  // capabilities.writable, so the raise form must not offer it. `visible` is titled with the canary so the
  // raise form, which carries no record, still shows CANARY-V.
  const typeSchema = () => ({
    type: "object",
    required: ["title"],
    properties: {
      [c!.visibleKey]: { type: "string", title: c!.visible },
      title: { type: "string", title: "Title" },
      [c!.maskedKey]: { type: "string", title: c!.maskedKey },
    },
  })

  // S55 (ADR-014 L4): a layout that places the masked field in a section of its own and on the portal.
  // The browser must still never draw it: the layout names keys, the field mask decides what shows.
  const layout = () => ({
    format: 1,
    pinned: [],
    sections: [
      { key: "main", title: "Main", fields: ["title", c!.visibleKey] },
      { key: "secret_only", title: "Secret only", fields: [c!.maskedKey] },
    ],
    portal: { fields: ["title", c!.visibleKey, c!.maskedKey] },
  })

  const withCategories = () => {
    const shown = (title: string, category: string) => ({ type: "string", title, "x-nava-rule": { effect: "SHOW", when: { field: CATEGORY, enum: [category] } } })
    const base = typeSchema()
    const schema = { ...base, properties: { ...base.properties, [c!.maskedKey]: undefined, [CATEGORY]: { type: "string", title: CATEGORY, enum: ["hardware", "software"] } } }
    const form_schema = { ...schema, properties: { ...schema.properties, [c!.maskedKey]: shown(c!.maskedKey, "hardware"), canary_serial: shown("canary_serial", "hardware"), canary_app: shown("canary_app", "software") } }
    const categories = { format: 1, field: CATEGORY, items: { hardware: { properties: { [c!.maskedKey]: {}, canary_serial: {} }, required: [] }, software: { properties: { canary_app: {} }, required: [] } } }
    // ADR-014 L4 with S60: the layout places the selector, the masked field (alone in a section) and the other category fields.
    const layout = {
      format: 1,
      pinned: [CATEGORY],
      sections: [
        { key: "main", title: "Main", fields: ["title", c!.visibleKey] },
        { key: "only_masked", title: "Only masked", fields: [c!.maskedKey] },
        { key: "rest", title: "Rest", fields: [...CATEGORY_FIELDS.filter((k) => k !== CATEGORY)] },
      ],
      portal: { fields: ["title", c!.visibleKey, CATEGORY, c!.maskedKey, ...CATEGORY_FIELDS.filter((k) => k !== CATEGORY)] },
    }
    return { schema, form_schema, categories, layout }
  }

  // S55 (TICK-1429): the access change requests. They carry rules and counts about masked fields, never a record; a
  // field is named by its key and its schema title (the canary's CANARY-V), and the requester by display name.
  // "mask removed" adds a value to the bodies, as a server that forgot the mask would.
  const REQUEST_ID = "0a000000-0000-4000-8000-0000000000a1"
  const REQUESTER_ID = "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff"
  const rules = () => ({ format: 2, conditions: [], policies: [{ name: "canary_staff", ops: ["read", "write"], when: { member_of: { users: [REQUESTER_ID] } } }] })
  const changeRequest = () => ({
    id: REQUEST_ID,
    kind: "acl",
    entity_type: c!.type,
    base_acl_version: 3,
    document: rules(),
    masks: [],
    setting_value: null,
    reasons: [],
    requested_by: REQUESTER_ID,
    ai_run_id: null,
    state: "pending",
    created_at: at,
    expires_at: "2099-12-01T10:00:00Z",
    expired: false,
    stale: false,
    decided_by: null,
    decided_at: null,
    applied_version: null,
    ...(forgotten ? { note: c!.masked } : {}),
  })
  const counts = (all: number, conditional: number, none: number) => ({ all, conditional, none })
  const impact = () => ({
    approximate: false,
    principals_total: 12,
    ops: {
      read: { before: counts(4, 0, 8), after: counts(9, 0, 3) },
      write: { before: counts(4, 0, 8), after: counts(4, 0, 8) },
      internal: { before: counts(2, 0, 10), after: counts(2, 0, 10) },
      transition: { before: counts(2, 0, 10), after: counts(2, 0, 10) },
    },
    masks: [{ field: c!.visibleKey, op: "read", before: { hidden_from: 3 }, after: { hidden_from: 5 } }],
    ...(forgotten ? { note: c!.masked } : {}),
  })

  // S89 (TICK-1947): one workflow run on the canary record. Its title is what the masked role may read of the record;
  // "mask removed" puts the masked value in it, as a server that forgot the mask would.
  const RUN_ID = "0c000000-0000-4000-8000-0000000000c1"
  const run = () => ({
    id: RUN_ID,
    workflow: { key: "canary_escalation", name: "Canary escalation", version: 1, current_version: 1 },
    state: "waiting",
    result: null,
    record: { entity: c!.type, id: c!.recordId, number: "CAN0001", title: forgotten ? `${c!.visible} ${c!.masked}` : c!.visible },
    started_at: at,
    ended_at: null,
    started_by: "record.created",
    on_hold: false,
    can_stop: true,
    steps: [{ key: "wait", label: "Wait two days", type: "timer", status: "current", at, exit: null, exit_label: null, waiting_until: "2099-12-01T10:00:00Z", ai_run_id: null }],
    retry: null,
    retry_of: null,
    retried_by: null,
    earlier_steps_missing: false,
    further_steps_hidden: false,
    failure: null,
  })

  // S88 (TICK-1970): the board of that workflow, whose one failed run is on the canary record.
  const board = () => ({
    workflow: { key: "canary_escalation", name: "Canary escalation", current_version: 1 },
    failed: { count: 1, not_all_counted: false },
    steps: [],
    hidden: { count: 0, not_all_counted: false },
  })
  const boardRuns = () => ({
    items: [{ id: RUN_ID, record: run().record, state: "failed", needs_attention: false, since: null, ended_at: at, failure: null }],
  })

  return {
    async seed(canary) {
      c = canary
      if (mask) c.hidden = [c.maskedKey, ...(mask === "category" ? [CATEGORY, ...CATEGORY_FIELDS] : [])]
    },
    api(path, query, req) {
      if (!c) return undefined
      if (path === "/api/v1/entity-types") {
        return { status: 200, body: { items: [{ key: c.type, name: "Canary", number_prefix: "CAN", numbering_mode: "gaps", current_version: 1, updated_at: at }] } }
      }
      if (path === `/api/v1/workflow-runs/${RUN_ID}`) return fixture === "record not loaded" ? { status: 404, body: notFound } : { status: 200, body: run() }
      if (path === "/api/v1/workflow-definitions/canary_escalation/board") {
        if (fixture === "record not loaded") return { status: 404, body: notFound }
        return { status: 200, body: query.get("runs") ? boardRuns() : board() }
      }
      if (path === "/api/v1/access-change-requests") return { status: 200, body: { items: [changeRequest()] } }
      if (path === `/api/v1/access-change-requests/${REQUEST_ID}`) return { status: 200, body: changeRequest() }
      if (path === `/api/v1/entity-types/${c.type}/access`) return { status: 200, body: { version: 3, rules: rules(), masks: [], published_at: at }, headers: { etag: 'W/"3"' } as Record<string, string> }
      if (path === `/api/v1/entity-types/${c.type}/access:evaluate`) return { status: 200, body: { problems: [], classification: { kind: "widening", reasons: [] }, impact: impact() } }
      if (path === "/api/v1/groups") return { status: 200, body: { items: [] } }
      if (path === "/api/v1/principals") return { status: 200, body: { items: [{ id: REQUESTER_ID, kind: "user", display_name: c.visible }] } }
      if (path === `/api/v1/entity-types/${c.type}/capabilities`) return { status: 200, body: { ops: ["read", "create", "write", "internal"], readable: [c.visibleKey, "title", "state", "assignment_group", "assignee", "requester", ...readableCategory()], writable: [c.visibleKey, "title", ...readableCategory()] } }
      if (path === `/api/v1/entity-types/${c.type}`) return { status: 200, body: { key: c.type, name: "Canary", version: 1, current: true, ...(mask ? withCategories() : { schema: typeSchema(), layout: layout() }) } }
      // A submitted request: the answer carries the masked field only when the mask is gone.
      if (path === `/api/v1/records/${c.type}` && req.method === "POST") return { status: 201, body: record() }
      if (path === `/api/v1/records/${c.type}` && fixture !== "record not loaded") return { status: 200, body: { items: [record()], total: 1, total_state: "exact" } }
      if (path === `/api/v1/records/${c.type}/${c.recordId}/comments`) {
        return { status: 200, body: { items: [{ id: "c1", record_id: c.recordId, visibility: "public", body: `Reply ${c.visible}`, author_id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff", created_at: at }] } }
      }
      const rec = `/api/v1/records/${c.type}/${c.recordId}`
      if (fixture === "record not loaded" && path.startsWith(rec)) return { status: 404, body: notFound }
      if (path === rec && fixture === "record get fails") return { status: 500, body: { ...notFound, type: "urn:nava:problem:internal", title: "internal", status: 500, code: "internal" } }
      if (path === rec) return { status: 200, body: record() }
      // TICK-1412: the portal's actions. Labels are the tenant's own text; the list carries no field.
      if (path === rec + "/transitions") return { status: 200, body: [{ to: "in_progress", label: "Reopen" }] }
      if (path === rec + "/history" && fixture === "history fetch fails") return { status: 0, body: null, destroy: true }
      if (path === rec + "/history" && fixture === "history redirect leak") return { status: 302, body: {}, headers: { location: rec + "/history-moved" } }
      if (path === rec + "/history-moved") return { status: 200, body: { items: [{ at, actor_id: "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff", source: "api", action: "update", changed: [], after: { [c.maskedKey]: c.masked, [c.visibleKey]: c.visible } }] } }
      if (path === rec + "/history") return { status: 200, body: history() }
      if (path === "/api/v1/audit/entries" && (!query.get("subject_id") || query.get("subject_id") === c.recordId)) {
        return { status: 200, body: fixture === "record not loaded" ? { items: [] } : audit() }
      }
      // The export (S49): the audit lines as the API sends them, one JSON object per line.
      if (path === "/api/v1/audit/entries:export") {
        const items = fixture === "record not loaded" ? [] : audit().items
        // CSV: one row per entry, the diff as a JSON cell (quotes doubled), as the API writes it.
        if (query.get("format") === "csv") {
          const cell = (v: unknown) => `"${(typeof v === "string" ? v : JSON.stringify(v)).replace(/"/g, '""')}"`
          const rows = ["id,occurred_at,action,subject_type,subject_id,diff", ...items.map((e) => [e.id, e.occurred_at, e.action, e.subject_type, e.subject_id, e.diff].map(cell).join(","))]
          return { status: 200, body: null, raw: { contentType: "text/csv", text: rows.join("\r\n") + "\r\n" } }
        }
        const lines = [{ type: "header", format: "nava.audit.export/v1" }, ...items, { type: "trailer" }]
        return { status: 200, body: null, raw: { contentType: "application/x-ndjson", text: lines.map((l) => JSON.stringify(l)).join("\n") + "\n" } }
      }
      return undefined
    },
  }
}
