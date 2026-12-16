// The canary stack on the real stack (TICK-1470, TICK-1389, ADR-013 D5, CI-C5): nava-core and Keycloak at CONSOLE_URL.
// Through the public API, as tenant A's seeded admin, it publishes a canary type of its own whose access policy
// masks `secret` from everyone but a separate writer (alice), the admin included: the writer is the mask's only
// reader and writer (the API refuses a writer who cannot read, rule R3, and an id outside the tenant). As the writer
// it then creates a record the requester can open (CANARY-M in `secret`, CANARY-V in `visible`) routed to the
// admin's group, so it is in the admin's queue, changes both fields so they are in the history and the audit log,
// and adds a public comment with CANARY-V. A second record with no group carries the same values for the No group
// view. Re-running it works: the type is published again, a new version, and the records are new.
import { randomUUID } from "node:crypto"

import { request, type APIRequestContext } from "@playwright/test"

import type { Canary, CanaryStack } from "./harness.ts"

/** The canary type's key: its own, and sorted after `incident`, so the portal journey's first type in "My requests" stays the incident. */
export const REAL_TYPE = "portal_canary"

/**
 * The canary type of one engine. The three engines run at once, each on its own type, so one engine's red path
 * (the mask removed) never runs under another engine's green walk.
 */
export const realType = (engine: string) => (engine === "chromium" ? REAL_TYPE : `${REAL_TYPE}_${engine}`)

/** The type's number prefix, one per engine as the key is: two types may not share one (409 number_prefix_taken). */
export const realPrefix = (type: string) => (type === REAL_TYPE ? "CNP" : `CN${type.slice(REAL_TYPE.length + 1, REAL_TYPE.length + 2).toUpperCase()}`)


const env = (k: string, d: string) => process.env[k] ?? d
const ADMIN = { username: env("NAVA_ADMIN_USER", "admin@tenant-a.test"), password: env("NAVA_ADMIN_PASSWORD", "dev-only-admin-a") }
const REQUESTER = { username: env("NAVA_REQUESTER_USER", "requester-emea@tenant-a.test"), password: env("NAVA_REQUESTER_PASSWORD", "dev-only-requester-emea") }
/** The mask's only reader and writer: it writes CANARY-M; neither user who walks the screens is it. */
const WRITER = { username: env("NAVA_CANARY_WRITER_USER", "alice@tenant-a.test"), password: env("NAVA_CANARY_WRITER_PASSWORD", "dev-only-alice") }

interface Reply {
  status: number
  text: string
  json: () => unknown
  etag: string | null
}

export interface RealCanaryStack extends CanaryStack {
  /** Publishes the access policy without the mask: the red path's server that forgot it. */
  removeMask(): Promise<void>
  /** Publishes the access policy with the mask again. Safe to call when it is already there. */
  putMask(): Promise<void>
}

/** `base` is CONSOLE_URL: nava-core serves the API and the console on one origin. */
export function realCanaryStack(base = env("CONSOLE_URL", "http://localhost:18080")): RealCanaryStack {
  let canary: Canary | undefined
  let adminId = ""
  let adminGroup = ""
  let requesterId = ""
  let writerId = ""
  let published = false
  let tokens: { admin: string; requester: string; writer: string } | undefined

  let ctx: APIRequestContext | undefined
  const http = async () => (ctx ??= await request.newContext())

  const token = async (u: { username: string; password: string }): Promise<string> => {
    const api = await http()
    const cfg = (await (await api.get(`${base}/console/config.json`)).json()) as { issuer: string }
    const res = await api.post(`${cfg.issuer}/protocol/openid-connect/token`, { form: { grant_type: "password", client_id: "nava-test", scope: "openid", ...u } })
    if (!res.ok()) throw new Error(`canary: no token for ${u.username}: ${res.status()}`)
    return ((await res.json()) as { access_token: string }).access_token
  }

  const call = async (bearer: string, method: string, path: string, body?: unknown, headers: Record<string, string> = {}): Promise<Reply> => {
    const res = await (await http()).fetch(base + path, {
      method,
      headers: { authorization: `Bearer ${bearer}`, "content-type": method === "PATCH" ? "application/merge-patch+json" : "application/json", "idempotency-key": `canary-${randomUUID()}`, ...headers },
      data: body === undefined ? undefined : JSON.stringify(body),
    })
    const text = await res.text()
    return { status: res.status(), text, json: () => JSON.parse(text), etag: res.headers()["etag"] ?? null }
  }
  const must = (r: Reply, want: number[], what: string) => {
    // The whole body: a 422's `errors` array names the failing field, and a cut one hides it.
    if (!want.includes(r.status)) throw new Error(`canary seed: ${what} = ${r.status} ${r.text}`)
    return r
  }

  const definition = (c: Canary) => ({
    schema: {
      $schema: "https://json-schema.org/draft/2020-12/schema",
      type: "object",
      additionalProperties: false,
      required: ["title", "state"],
      properties: {
        title: { type: "string", title: "Title", minLength: 1, maxLength: 160 },
        // Titled with the canary, as the stub's type is: the raise form and the history name the field by its label.
        [c.visibleKey]: { type: "string", title: c.visible, maxLength: 200 },
        [c.maskedKey]: { type: "string", title: c.maskedKey, maxLength: 200 },
        state: { type: "string", title: "State", enum: ["new", "closed"], default: "new" },
        requester: { type: "string", format: "uuid", title: "Requester" },
        assignment_group: { type: "string", format: "uuid", title: "Assignment group" },
      },
    },
    fixed_columns: { state: "state", requester: "requester_id", assignment_group: "assignment_group_id" },
    states: { initial: "new", states: ["new", "closed"], transitions: [{ from: "new", to: "closed" }] },
  })

  const putAccess = async (masked: boolean) => {
    const c = canary!
    // A type with no published policy reads as 404: the first publish is based on W/"0".
    const cur = must(await call(tokens!.admin, "GET", `/api/v1/entity-types/${c.type}/access`), [200, 404], "GET access")
    const user = (id: string) => ({ users: [id] })
    const policies = [
      { name: "canary_admin", ops: ["read", "write", "internal"], when: { member_of: { users: [adminId] } } },
      { name: "canary_writer", ops: ["read", "write"], when: { member_of: { users: [writerId] } } },
      { name: "canary_requester", ops: ["read", "write"], when: { cmp: { column: "requester_id", op: "eq", caller: "self" } } },
    ]
    const body = { rules: { format: 2, conditions: [], policies }, masks: masked ? [{ field: c.maskedKey, read: user(writerId), write: user(writerId) }] : [] }
    must(await call(tokens!.admin, "PUT", `/api/v1/entity-types/${c.type}/access`, body, { "if-match": cur.status === 200 ? (cur.etag ?? 'W/"0"') : 'W/"0"' }), [200], "PUT access")
  }

  return {
    async seed(c) {
      canary = c
      tokens = { admin: await token(ADMIN), requester: await token(REQUESTER), writer: await token(WRITER) }
      writerId = (must(await call(tokens.writer, "GET", "/api/v1/me"), [200], "GET me writer").json() as { user_id: string }).user_id
      const me = must(await call(tokens.admin, "GET", "/api/v1/me"), [200], "GET me admin").json() as { user_id: string; groups?: string[]; group_paths?: { id: string; path: string }[] }
      adminId = me.user_id
      // The record is routed to one of the admin's groups, so the admin's queue (My groups) lists it.
      adminGroup = me.group_paths?.find((g) => /(^|\/)admins$/.test(g.path))?.id ?? me.groups?.[0] ?? ""
      if (!adminGroup) throw new Error("canary seed: the admin is in no group, so no queue can list the record")
      requesterId = (must(await call(tokens.requester, "GET", "/api/v1/me"), [200], "GET me requester").json() as { user_id: string }).user_id

      // The type: created the first time, a new version (the title carries this run's canary) after that.
      const have = await call(tokens.admin, "GET", `/api/v1/entity-types/${c.type}`)
      if (have.status === 404) {
        must(await call(tokens.admin, "POST", "/api/v1/entity-types", { key: c.type, name: "Canary portal", number_prefix: realPrefix(c.type), definition: definition(c) }), [201], "create type")
      } else {
        must(have, [200], "GET type")
        must(await call(tokens.admin, "POST", `/api/v1/entity-types/${c.type}/versions`, { definition: definition(c) }), [200, 201], "publish type version")
      }
      await putAccess(true)
      published = true

      // Created with "before", then changed, so both fields are in the history and the audit diff. The writer does both:
      // it is the only one the mask lets write `secret`.
      const make = async (group: string | undefined) => {
        const rec = must(await call(tokens!.writer, "POST", `/api/v1/records/${c.type}`, { data: { title: c.visible, [c.visibleKey]: "before", [c.maskedKey]: "before", requester: requesterId, ...(group ? { assignment_group: group } : {}) } }), [201], "create record")
        const id = (rec.json() as { id: string }).id
        const upd = must(await call(tokens!.writer, "GET", `/api/v1/records/${c.type}/${id}`), [200], "GET record")
        must(await call(tokens!.writer, "PATCH", `/api/v1/records/${c.type}/${id}`, { data: { [c.visibleKey]: c.visible, [c.maskedKey]: c.masked } }, { "if-match": upd.etag ?? "" }), [200], "change the record")
        return id
      }
      // The route's own id is the record's: the walk opens /portal/requests/<type>/<id> and /workspace/tickets/<type>/<id>.
      c.recordId = await make(adminGroup)
      must(await call(tokens.admin, "POST", `/api/v1/records/${c.type}/${c.recordId}/comments`, { visibility: "public", body: `Reply ${c.visible}` }), [201], "public comment")
      await make(undefined) // the No group view's record
    },
    removeMask: () => putAccess(false),
    // A seed that failed before the access policy was published has no mask to put back: the call would add a 404 to the seed's own error.
    putMask: async () => {
      if (published) await putAccess(true)
    },
  }
}
