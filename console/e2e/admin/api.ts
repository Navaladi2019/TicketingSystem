// The stub nava-core of the admin journey (TICK-1387): the entity types list, one type (version, fields, states,
// a backfill after a publish), its versions, the access policy (GET/PUT with If-Match) and the explainer.
import type { StubOptions } from "../stub-server.ts"

export const ADMINS = "22222222-2222-4222-8222-222222222222"
const at = "2026-12-01T10:00:00Z"
const STATES = ["new", "in_progress", "resolved", "closed", "cancelled"]
const schema = (extra: Record<string, unknown> = {}) => ({
  $schema: "https://json-schema.org/draft/2020-12/schema",
  type: "object",
  additionalProperties: false,
  required: ["short_description", "state"],
  properties: {
    short_description: { type: "string", title: "Short description", minLength: 1, maxLength: 160 },
    description: { type: "string", title: "Description", maxLength: 32000 },
    state: { type: "string", title: "State", enum: STATES, default: "new" },
    ...extra,
  },
})

export interface AdminStub {
  api: NonNullable<StubOptions["api"]>
  ctl: { publishes: unknown[]; puts: { ifMatch: unknown; body: any }[]; explains: URLSearchParams[] }
}

export function adminApi(): AdminStub {
  const ctl: AdminStub["ctl"] = { publishes: [], puts: [], explains: [] }
  let extra: Record<string, unknown> = {}
  let version = 1
  let backfill: unknown
  let access: { version: number; rules: unknown; masks: unknown[] } = {
    version: 1,
    rules: {
      format: 2,
      conditions: [],
      policies: [{ name: "requester_read", ops: ["read"], when: { all: [{ any: [{ cmp: { column: "requester_id", op: "eq", caller: "self" } }] }] } }],
    },
    masks: [],
  }
  const type = () => ({
    key: "incident", name: "Incident", number_prefix: "INC", numbering_mode: "gaps", version, current: true, schema: schema(extra), schema_sha256: "x",
    fixed_columns: { state: "state" }, states: { initial: "new", states: STATES, transitions: [{ from: "new", to: "in_progress" }] }, compat: "compatible", layout: null,
    published_at: at, ...(backfill ? { backfill } : {}),
  })
  return {
    ctl,
    api(path, query, req) {
      const ok = (body: unknown, headers?: Record<string, string>) => ({ status: 200, body, ...(headers ? { headers } : {}) })
      if (path === "/api/v1/entity-types" && req.method === "GET") return ok({ items: [{ key: "incident", name: "Incident", number_prefix: "INC", numbering_mode: "gaps", current_version: version, updated_at: at }] })
      if (path === "/api/v1/entity-types/incident" && req.method === "GET") return ok(type())
      if (path === "/api/v1/entity-types/incident/capabilities") return ok({ ops: ["read", "create", "write", "internal"], readable: ["short_description"], writable: [] })
      if (/^\/api\/v1\/entity-types\/incident\/versions\/\d+$/.test(path)) return ok({ ...type(), version: Number(path.split("/").pop()) })
      if (path === "/api/v1/entity-types/incident/versions" && req.method === "POST") {
        const body = req.body as { definition: { schema: { properties: Record<string, unknown> } } }
        ctl.publishes.push(body)
        const { short_description: _a, description: _b, state: _c, ...added } = body.definition.schema.properties
        extra = added
        version += 1
        backfill = { state: "running", target_version: version, rewritten: 3, skipped: 0, failed: 0, remaining: 1001, started_at: at, finished_at: null }
        return ok(type())
      }
      if (path === "/api/v1/entity-types/incident/access" && req.method === "GET") return ok({ ...access, published_at: at }, { etag: `W/"${access.version}"` })
      if (path === "/api/v1/entity-types/incident/access" && req.method === "PUT") {
        const body = req.body as { rules: unknown; masks: unknown[] }
        ctl.puts.push({ ifMatch: req.headers["if-match"], body })
        access = { version: access.version + 1, rules: body.rules, masks: body.masks }
        return ok({ ...access, published_at: at })
      }
      if (path === "/api/v1/access/explain") {
        ctl.explains.push(query)
        return ok({ decision: "allow", rule_id: null, policy: "requester_read", acl_version: access.version, masked_fields: [], internal: false, trace: [] })
      }
      return undefined
    },
  }
}
