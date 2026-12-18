import { NavaProblem, VersionConflict, type AccessPolicy, type EntityTypeVersion } from "@nava/sdk"
import { fakeApi, INCIDENT_SCHEMA, INCIDENT_STATES, type FakeOver, type FakeType } from "./harness"

export const ADMIN_ME: FakeOver["me"] = { group_paths: [{ id: "11111111-1111-4111-8111-111111111111", path: "admins" }] }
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
  }
  const full = (): EntityTypeVersion => ({
    key: "incident", name: "Incident", number_prefix: "INC", numbering_mode: "gaps", current: true, schema_sha256: "x", compat: "initial", layout: null,
    published_at: "2026-12-01T10:00:00Z", schema: INCIDENT_SCHEMA, fixed_columns: {}, states: INCIDENT_STATES, ...state.version,
  } as EntityTypeVersion)
  const api = {
    ...base.api,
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
        return full()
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
      explain: async (q: { entity: string; record: string; user: string }) => {
        calls.explain.push(q)
        if (state.explain) return state.explain(q) as never
        return { decision: "allow", rule_id: null, acl_version: 1, masked_fields: [] } as never
      },
    },
  }
  return { api: api as typeof base.api, calls, base }
}

export const conflict = () => new VersionConflict({ status: 412, code: "version_conflict", title: "stale", detail: "" })
export const refusal = (fields: { pointer: string; rule?: string }[], detail = "Refused") => new NavaProblem({ status: 422, code: "invalid_access_policy", title: "refused", detail, fields })
