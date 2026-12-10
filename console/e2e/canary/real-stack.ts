// The canary stack on the real stack (TICK-1470, ADR-013 D5, CI-C5): nava-core and Keycloak at CONSOLE_URL.
// Through the public API, as tenant A's seeded admin, it publishes a canary type of its own whose access policy
// masks `secret` from everyone but the admin, then creates a record the requester can open (CANARY-M in
// `secret`, CANARY-V in `visible`), changes both so they are in the history, and adds a public comment with
// CANARY-V. Re-running it works: the type is published again, a new version, and the record is new.
import { randomUUID } from "node:crypto"

import { request, type APIRequestContext } from "@playwright/test"

import type { Canary, CanaryStack } from "./harness.ts"

/** The canary type's key: its own, and sorted after `incident`, so the portal journey's first type in "My requests" stays the incident. */
export const REAL_TYPE = "portal_canary"

const env = (k: string, d: string) => process.env[k] ?? d
const ADMIN = { username: env("NAVA_ADMIN_USER", "admin@tenant-a.test"), password: env("NAVA_ADMIN_PASSWORD", "dev-only-admin-a") }
const REQUESTER = { username: env("NAVA_REQUESTER_USER", "requester-emea@tenant-a.test"), password: env("NAVA_REQUESTER_PASSWORD", "dev-only-requester-emea") }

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
  let requesterId = ""
  let tokens: { admin: string; requester: string } | undefined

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
    if (!want.includes(r.status)) throw new Error(`canary seed: ${what} = ${r.status} ${r.text.slice(0, 300)}`)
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
      },
    },
    fixed_columns: { state: "state", requester: "requester_id" },
    states: { initial: "new", states: ["new", "closed"], transitions: [{ from: "new", to: "closed" }] },
  })

  const putAccess = async (masked: boolean) => {
    const c = canary!
    // A type with no published policy reads as 404: the first publish is based on W/"0".
    const cur = must(await call(tokens!.admin, "GET", `/api/v1/entity-types/${c.type}/access`), [200, 404], "GET access")
    const user = (id: string) => ({ users: [id] })
    const policies = [
      { name: "canary_admin", ops: ["read", "write", "internal"], when: { member_of: { users: [adminId] } } },
      { name: "canary_requester", ops: ["read", "write"], when: { cmp: { column: "requester_id", op: "eq", caller: "self" } } },
    ]
    const body = { rules: { format: 2, conditions: [], policies }, masks: masked ? [{ field: c.maskedKey, read: user(adminId), write: user(adminId) }] : [] }
    must(await call(tokens!.admin, "PUT", `/api/v1/entity-types/${c.type}/access`, body, { "if-match": cur.status === 200 ? (cur.etag ?? 'W/"0"') : 'W/"0"' }), [200], "PUT access")
  }

  return {
    async seed(c) {
      canary = c
      tokens = { admin: await token(ADMIN), requester: await token(REQUESTER) }
      adminId = (must(await call(tokens.admin, "GET", "/api/v1/me"), [200], "GET me admin").json() as { user_id: string }).user_id
      requesterId = (must(await call(tokens.requester, "GET", "/api/v1/me"), [200], "GET me requester").json() as { user_id: string }).user_id

      // The type: created the first time, a new version (the title carries this run's canary) after that.
      const have = await call(tokens.admin, "GET", `/api/v1/entity-types/${c.type}`)
      if (have.status === 404) {
        must(await call(tokens.admin, "POST", "/api/v1/entity-types", { key: c.type, name: "Canary portal", number_prefix: "CNP", definition: definition(c) }), [201], "create type")
      } else {
        must(have, [200], "GET type")
        must(await call(tokens.admin, "POST", `/api/v1/entity-types/${c.type}/versions`, { definition: definition(c) }), [200, 201], "publish type version")
      }
      await putAccess(true)

      const rec = must(await call(tokens.admin, "POST", `/api/v1/records/${c.type}`, { data: { title: c.visible, [c.visibleKey]: "before", [c.maskedKey]: "before", requester: requesterId } }), [201], "create record")
      const made = rec.json() as { id: string }
      // The route's own id is the record's: the walk opens /portal/requests/<type>/<id>.
      c.recordId = made.id
      const upd = must(await call(tokens.admin, "GET", `/api/v1/records/${c.type}/${c.recordId}`), [200], "GET record")
      must(
        await call(tokens.admin, "PATCH", `/api/v1/records/${c.type}/${c.recordId}`, { data: { [c.visibleKey]: c.visible, [c.maskedKey]: c.masked } }, { "if-match": upd.etag ?? "" }),
        [200],
        "change the record",
      )
      must(await call(tokens.admin, "POST", `/api/v1/records/${c.type}/${c.recordId}/comments`, { visibility: "public", body: `Reply ${c.visible}` }), [201], "public comment")
    },
    removeMask: () => putAccess(false),
    putMask: () => putAccess(true),
  }
}
