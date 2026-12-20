import { NavaProblem, VersionConflict, type AccessChangeRequest, type AccessEvaluation, type AccessPolicy, type EntityTypeVersion } from "@nava/sdk"
import { fakeApi, INCIDENT_SCHEMA, INCIDENT_STATES, type FakeOver, type FakeType } from "./harness"

export const ADMIN_ME: FakeOver["me"] = { group_paths: [{ id: "11111111-1111-4111-8111-111111111111", path: "admins" }] }
export const ME_ID = "0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff"
export const ADMINS_ID = "11111111-1111-4111-8111-111111111111"
export const GHOST_MASK = { field: "ghost_field", read: { groups: [ADMINS_ID], users: [] }, write: { groups: [], users: [] }, note: "kept" }
export const DESC_MASK = { field: "description", read: { groups: [ADMINS_ID], users: [] }, write: { groups: [], users: [] } }

/** The default Incident rules as the server returns them (format 2, with a legacy_id on one). */
export const INCIDENT_RULES = {
  format: 2 as const,
  conditions: [] as { name: string; expr: Record<string, never> }[],
  policies: [
    {
      name: "requester_read",
      legacy_id: "requester-read",
      ops: ["read", "write"],
      when: { all: [{ any: [{ cmp: { column: "requester_id", op: "eq", caller: "self" } }, { member_of: { groups: [ADMINS_ID], users: [] } }] }] },
    },
    { name: "odd_rule", ops: ["read"], when: { not: { shared: true } } },
  ] as { name: string; ops: string[]; when: unknown; legacy_id?: string; to?: string[] }[],
}

export interface AdminState {
  version: Partial<EntityTypeVersion> & { version: number }
  versions?: Record<number, Partial<EntityTypeVersion>>
  /** `null`: nothing published (a 404). */
  access: { version: number; rules?: unknown; masks?: unknown } | null
  failures?: { record_id: string; code: string }[]
  putError?: Error
  publishError?: Error
  /** Makes reading the type fail, as after a lost connection. */
  getError?: Error
  createError?: Error
  explain?: (q: { entity: string; record: string; user: string }) => unknown
  /** The dry run: what `:evaluate` answers for a draft (default: narrowing, no change). Throw for a refusal. */
  evaluate?: (body: { document: any; masks: any }, version: number) => AccessEvaluation | Promise<AccessEvaluation>
  /** Change requests in the tenant, newest first. */
  requests?: AccessChangeRequest[]
  /** Requests per page (default 50); the cursor is the offset. */
  requestPage?: number
  /** `GET /access-change-requests` fails (a 403, a lost connection). */
  requestsError?: Error
  /** Refuses `:approve`, `:reject`, `:withdraw`, or a filing. */
  decideError?: Error
  fileError?: Error
  /** The two-person setting. */
  twoPerson?: { enabled: boolean }
  /** The signed-in admin, for who-may-approve. */
  me?: string
}

export const ZERO = { all: 0, conditional: 0, none: 0 }
export const EVAL_OK: AccessEvaluation = {
  problems: [],
  classification: { kind: "narrowing", reasons: [] },
  impact: {
    approximate: false,
    principals_total: 1840,
    ops: { read: { before: { all: 1840, conditional: 0, none: 0 }, after: { all: 14, conditional: 0, none: 1826 } }, write: { before: ZERO, after: ZERO }, internal: { before: ZERO, after: ZERO }, transition: { before: ZERO, after: ZERO } },
    masks: [{ field: "salary", op: "read", before: { hidden_from: 0 }, after: { hidden_from: 1826 } }],
  },
}

export const REQ: AccessChangeRequest = {
  id: "aaaaaaaa-0000-4000-8000-000000000001",
  kind: "acl",
  entity_type: "incident",
  base_acl_version: 3,
  document: structuredClone(INCIDENT_RULES) as never,
  masks: [],
  setting_value: null,
  reasons: [{ code: "subject_added", pointer: "/rules/policies/0", op: "read" }],
  requested_by: "alice000-0000-4000-8000-000000000000",
  ai_run_id: null,
  state: "pending",
  created_at: "2026-12-18T10:00:00Z",
  expires_at: "2026-12-25T10:00:00Z",
  expired: false,
  stale: false,
  decided_by: null,
  decided_at: null,
  applied_version: null,
}

export function adminApi(state: AdminState, types: FakeType[] = [{ key: "incident", name: "Incident", ops: ["read", "create", "write", "internal"], schema: INCIDENT_SCHEMA }], over: FakeOver = {}) {
  const base = fakeApi({ types, me: ADMIN_ME, ...over })
  const calls = {
    put: [] as { key: string; body: { rules: any; masks: any }; version: number; idem: string | undefined }[],
    publish: [] as { key: string; body: any; version: number; idem: string | undefined }[],
    create: [] as { body: any; idem: string | undefined }[],
    explain: [] as { entity: string; record: string; user: string }[],
    versionReads: [] as number[],
    failuresReads: [] as (string | undefined)[],
    accessGets: 0,
    typeGets: 0,
    evaluate: [] as { key: string; body: any; version: number }[],
    listReads: [] as { state: string | undefined; cursor: string | undefined }[],
    decided: [] as { id: string; verb: "approve" | "reject" | "withdraw"; idem: string | undefined }[],
    filedAcl: [] as { key: string; body: any; idem: string | undefined }[],
    filedSetting: [] as (string | undefined)[],
    twoPutCalls: [] as { enabled: boolean; etag: string }[],
  }
  const full = (): EntityTypeVersion => ({
    key: "incident", name: "Incident", number_prefix: "INC", numbering_mode: "gaps", current: true, schema_sha256: "x", compat: "initial", layout: null,
    published_at: "2026-12-01T10:00:00Z", schema: INCIDENT_SCHEMA, fixed_columns: {}, states: INCIDENT_STATES, ...state.version,
  } as EntityTypeVersion)
  const api = {
    ...base.api,
    tenantSettings: {
      ...base.api.tenantSettings,
      getAccessTwoPerson: async () => ({ enabled: state.twoPerson?.enabled ?? true, etag: '"s1"' }),
      setAccessTwoPerson: async (enabled: boolean, o: { etag: string }) => {
        calls.twoPutCalls.push({ enabled, etag: o.etag })
        state.twoPerson = { enabled }
        return { enabled, etag: '"s2"' }
      },
    },
    entityTypes: {
      ...base.api.entityTypes,
      get: async () => {
        calls.typeGets++
        if (state.getError) throw state.getError
        return full()
      },
      version: async (_k: string, n: number) => {
        calls.versionReads.push(n)
        return { ...full(), ...(state.versions?.[n] ?? {}), version: n }
      },
      backfillFailures: async (_k: string, o?: { cursor?: string }) => {
        calls.failuresReads.push(o?.cursor)
        const all = state.failures ?? []
        const from = o?.cursor ? Number(o.cursor) : 0
        return { items: all.slice(from, from + 2), ...(from + 2 < all.length ? { next_cursor: String(from + 2) } : {}) }
      },
      create: async (body: any, o?: { idempotencyKey?: string }) => {
        calls.create.push({ body, idem: o?.idempotencyKey })
        if (state.createError) throw state.createError
        return full()
      },
      publish: async (key: string, body: any, o: { version: number; idempotencyKey?: string }) => {
        calls.publish.push({ key, body, version: o.version, idem: o.idempotencyKey })
        if (state.publishError) throw state.publishError
        state.version = { ...state.version, version: state.version.version + 1 }
        // Like the server: the publish answer has no `form_schema`.
        const { form_schema: _formSchema, ...answer } = full() as EntityTypeVersion & { form_schema?: unknown }
        return answer as EntityTypeVersion
      },
    },
    access: {
      get: async () => {
        calls.accessGets++
        if (!state.access) throw new NavaProblem({ status: 404, code: "not_found", title: "not found", detail: "" })
        return { published_at: "2026-12-01T10:00:00Z", ...state.access } as AccessPolicy
      },
      put: async (key: string, body: { rules: unknown; masks: unknown }, o: { version: number; idempotencyKey?: string }) => {
        calls.put.push({ key, body: structuredClone(body) as never, version: o.version, idem: o.idempotencyKey })
        if (state.putError) throw state.putError
        const version = (state.access?.version ?? 0) + 1
        state.access = { version, rules: body.rules, masks: body.masks }
        return { published_at: "2026-12-02T10:00:00Z", ...state.access } as AccessPolicy
      },
      evaluate: async (key: string, body: { document: any; masks: any }, o: { version: number }) => {
        calls.evaluate.push({ key, body: structuredClone(body), version: o.version })
        return state.evaluate ? state.evaluate(body, o.version) : EVAL_OK
      },
      explain: async (q: { entity: string; record: string; user: string }) => {
        calls.explain.push(q)
        if (state.explain) return state.explain(q) as never
        return { decision: "allow", rule_id: null, acl_version: 1, masked_fields: [] } as never
      },
    },
    accessChangeRequests: {
      list: async (o: { state?: string; cursor?: string } = {}) => {
        calls.listReads.push({ state: o.state, cursor: o.cursor })
        if (state.requestsError) throw state.requestsError
        const all = (state.requests ?? []).filter((r) => !o.state || r.state === o.state)
        const size = state.requestPage ?? 50
        const from = o.cursor ? Number(o.cursor) : 0
        return { items: all.slice(from, from + size), ...(from + size < all.length ? { next_cursor: String(from + size) } : {}) }
      },
      get: async (id: string) => {
        const r = (state.requests ?? []).find((x) => x.id === id)
        if (!r) throw new NavaProblem({ status: 404, code: "not_found", title: "not found", detail: "" })
        return r
      },
      fileAcl: async (key: string, body: any, o?: { idempotencyKey?: string }) => {
        calls.filedAcl.push({ key, body: structuredClone(body), idem: o?.idempotencyKey })
        if (state.fileError) throw state.fileError
        const made = { ...REQ, id: "bbbbbbbb-0000-4000-8000-000000000002", entity_type: key, document: body.document, masks: body.masks, base_acl_version: body.base_acl_version, requested_by: state.me ?? ME_ID }
        state.requests = [made, ...(state.requests ?? [])]
        return made
      },
      fileSetting: async (o?: { idempotencyKey?: string }) => {
        calls.filedSetting.push(o?.idempotencyKey)
        if (state.fileError) throw state.fileError
        const made = { ...REQ, id: "cccccccc-0000-4000-8000-000000000003", kind: "setting" as const, entity_type: null, base_acl_version: null, document: null, masks: null, setting_value: false, reasons: [], requested_by: state.me ?? ME_ID }
        state.requests = [made, ...(state.requests ?? [])]
        return made
      },
      approve: async (id: string, o?: { idempotencyKey?: string }) => {
        calls.decided.push({ id, verb: "approve", idem: o?.idempotencyKey })
        if (state.decideError) throw state.decideError
        state.requests = (state.requests ?? []).map((r) => (r.id === id ? { ...r, state: "approved" as const, decided_by: state.me ?? ME_ID, applied_version: 5 } : r))
        return {}
      },
      reject: async (id: string, o?: { idempotencyKey?: string }) => {
        calls.decided.push({ id, verb: "reject", idem: o?.idempotencyKey })
        if (state.decideError) throw state.decideError
        state.requests = (state.requests ?? []).map((r) => (r.id === id ? { ...r, state: "rejected" as const } : r))
        return state.requests!.find((r) => r.id === id)!
      },
      withdraw: async (id: string, o?: { idempotencyKey?: string }) => {
        calls.decided.push({ id, verb: "withdraw", idem: o?.idempotencyKey })
        if (state.decideError) throw state.decideError
        state.requests = (state.requests ?? []).map((r) => (r.id === id ? { ...r, state: "withdrawn" as const } : r))
        return state.requests!.find((r) => r.id === id)!
      },
    },
  }
  return { api: api as typeof base.api, calls, base }
}

export const conflict = () => new VersionConflict({ status: 412, code: "version_conflict", title: "stale", detail: "" })
export const refusal = (fields: { pointer: string; rule?: string }[], detail = "Refused") => new NavaProblem({ status: 422, code: "invalid_access_policy", title: "refused", detail, fields })
