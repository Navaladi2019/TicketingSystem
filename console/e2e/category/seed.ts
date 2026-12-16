// The S60 seed (TICK-1467, ADR-015): the type "Incident by category" (key incident_by_category, prefix IBC) on tenant A,
// through the public API as the seeded admin. Category (hardware, software, network); "Device model" is required for
// hardware and "App name" for software. Access: the admin (the fulfiller) reads and writes it, a requester their own
// tickets; requester-apac may not read Category, requester-germany may not read "Device model". Needs
// docs/acceptance/guide/tools/seed.sh and NAVA_CATEGORIES_ENABLED=true. Safe to run again, and from parallel workers.
import { randomUUID } from "node:crypto"

import { request, type APIRequestContext } from "@playwright/test"

export const TYPE = "incident_by_category"

const env = (k: string, d: string) => process.env[k] ?? d
export const USERS = {
  fulfiller: { username: "admin@tenant-a.test", password: "dev-only-admin-a" },
  requester: { username: "requester-emea@tenant-a.test", password: "dev-only-requester-emea" },
  noCategory: { username: "requester-apac@tenant-a.test", password: "dev-only-requester-apac" },
  noDeviceModel: { username: "requester-germany@tenant-a.test", password: "dev-only-requester-germany" },
}
/** Tenant B's seeded user: the type is seeded on tenant A only. */
export const TENANT_B_USER = { username: "bob@tenant-b.test", password: "dev-only-bob" }
export type User = (typeof USERS)[keyof typeof USERS]

export const BASE = env("CONSOLE_URL", "http://localhost:18080")

export interface Reply {
  status: number
  text: string
  body: unknown
  etag: string | null
}

let ctx: APIRequestContext | undefined
const http = async () => (ctx ??= await request.newContext())

export async function token(user: User): Promise<string> {
  const api = await http()
  const { issuer } = (await (await api.get(`${BASE}/console/config.json`)).json()) as { issuer: string }
  const res = await api.post(`${issuer}/protocol/openid-connect/token`, { form: { grant_type: "password", client_id: "nava-test", scope: "openid", ...user } })
  if (!res.ok()) throw new Error(`s60: no token for ${user.username}: ${res.status()}`)
  return ((await res.json()) as { access_token: string }).access_token
}

export async function call(bearer: string, method: string, path: string, body?: unknown, headers: Record<string, string> = {}): Promise<Reply> {
  const res = await (await http()).fetch(BASE + path, {
    method,
    headers: {
      authorization: `Bearer ${bearer}`,
      "content-type": method === "PATCH" ? "application/merge-patch+json" : "application/json",
      ...(method === "GET" ? {} : { "idempotency-key": `s60-${randomUUID()}` }),
      ...headers,
    },
    ...(body === undefined ? {} : { data: JSON.stringify(body) }),
  })
  const text = await res.text()
  let parsed: unknown
  try {
    parsed = JSON.parse(text)
  } catch {
    parsed = undefined
  }
  return { status: res.status(), text, body: parsed, etag: res.headers()["etag"] ?? null }
}

function must(r: Reply, want: number[], what: string): Reply {
  if (!want.includes(r.status)) throw new Error(`s60 seed: ${what} = ${r.status} ${r.text.slice(0, 300)}`)
  return r
}

export const userId = async (bearer: string): Promise<string> => (must(await call(bearer, "GET", "/api/v1/me"), [200], "GET me").body as { user_id: string }).user_id

/** Also published on Kit A by docs/acceptance/S26/tools/kit.mjs (mode "category") for the S60 widget check. */
export const DEFINITION = {
  schema: {
    $schema: "https://json-schema.org/draft/2020-12/schema",
    type: "object",
    additionalProperties: false,
    required: ["short_description", "state"],
    properties: {
      short_description: { type: "string", title: "Short description", minLength: 1, maxLength: 160 },
      state: { type: "string", title: "State", enum: ["new", "closed"], default: "new" },
      requester: { type: "string", format: "uuid", title: "Requester" },
      category: { type: "string", title: "Category", enum: ["hardware", "software", "network"] },
    },
  },
  fixed_columns: { state: "state", requester: "requester_id" },
  states: { initial: "new", states: ["new", "closed"], transitions: [{ from: "new", to: "closed" }] },
  categories: {
    format: 1,
    field: "category",
    items: {
      hardware: { properties: { device_model: { type: "string", title: "Device model" } }, required: ["device_model"] },
      software: { properties: { app_name: { type: "string", title: "App name" } }, required: ["app_name"] },
    },
  },
}

export async function seedCategoryType(): Promise<void> {
  const admin = await token(USERS.fulfiller)
  const [adminId, requesterId, apacId, germanyId] = await Promise.all(
    [admin, await token(USERS.requester), await token(USERS.noCategory), await token(USERS.noDeviceModel)].map(userId),
  )
  const type = `/api/v1/entity-types/${TYPE}`
  if ((await call(admin, "GET", type)).status === 404) {
    const made = await call(admin, "POST", "/api/v1/entity-types", { key: TYPE, name: "Incident by category", number_prefix: "IBC", definition: DEFINITION })
    // Another worker may have created it between the two calls.
    if (made.status !== 201) must(await call(admin, "GET", type), [200], `create type (${made.status} ${made.text.slice(0, 200)})`)
  }
  const mask = (field: string, users: string[]) => ({ field, read: { users }, write: { users } })
  const access = {
    rules: {
      format: 2,
      conditions: [],
      policies: [
        { name: "s60_fulfiller", ops: ["read", "write", "internal"], when: { member_of: { users: [adminId] } } },
        { name: "s60_requester", ops: ["read", "write"], when: { cmp: { column: "requester_id", op: "eq", caller: "self" } } },
      ],
    },
    masks: [mask("category", [adminId, requesterId, germanyId]), mask("device_model", [adminId, requesterId, apacId])],
  }
  for (let attempt = 0; ; attempt++) {
    const cur = must(await call(admin, "GET", `${type}/access`), [200, 404], "GET access")
    if (cur.status === 200 && cur.text.includes("s60_requester")) return
    const put = await call(admin, "PUT", `${type}/access`, access, { "if-match": cur.status === 200 ? (cur.etag ?? 'W/"0"') : 'W/"0"' })
    if (put.status === 200) return
    if (put.status !== 412 || attempt > 4) must(put, [200], "PUT access")
  }
}
