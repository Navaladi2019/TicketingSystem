// A fake support address: it answers at the fetch level, so tests see every request the page makes.
export interface Call {
  method: string
  path: string
  search: URLSearchParams
  body: unknown
  headers: Headers
}

export type Answer = { status?: number; body?: unknown; headers?: Record<string, string> }
export type Route = Answer | ((call: Call) => Answer | Promise<Answer>)

export const CONFIG = {
  tenant_name: "Acme",
  support_contact: "support@acme.example",
  terms_url: "https://acme.example/terms",
  privacy_url: "https://acme.example/privacy",
  consent: { version: "", text: "" },
  banner: "",
  emailed_code: true,
  company_sign_in: false,
  guest: false,
  sign_in_buttons: [],
}

export const ME = {
  user_id: "11111111-1111-4111-8111-111111111111",
  tenant_id: "22222222-2222-4222-8222-222222222222",
  groups: [],
  group_paths: [],
  idp_alias: "",
  display_name: null,
  tenant_display_name: "Acme",
  tenant_time_zone: "Europe/London",
  time_zone: null,
}

export const SCHEMA = {
  type: "object",
  properties: {
    summary: { type: "string", title: "Summary" },
    order_number: { type: "string", title: "Order number" },
    description: { type: "string", title: "Description", "x-nava-widget": "textarea" },
  },
  required: ["summary", "description"],
}

export const ticket = (over: Record<string, unknown> = {}) => ({
  id: "33333333-3333-4333-8333-333333333333",
  number: "CASE-0412",
  version: 1,
  schema_version: 1,
  state: "in_progress",
  data: { summary: "Parcel arrived with a broken lid", order_number: "20418", description: "The lid was cracked." },
  created_at: "2026-12-21T09:14:00Z",
  updated_at: "2026-12-21T10:20:00Z",
  ...over,
})

export const problem = (status: number, code: string, errors?: unknown[]): Answer => ({ status, body: { code, title: code, status, ...(errors ? { errors } : {}) } })

/** The routes of a signed-in customer of a tenant with one ticket type. Override per test, keyed "METHOD /path". */
export function signedIn(over: Record<string, Route> = {}): Record<string, Route> {
  return {
    "GET /portal/config": { body: CONFIG },
    "GET /api/v1/me": { body: ME },
    "GET /api/v1/tenant/settings/theme": { body: { light: {} } },
    "GET /api/v1/entity-types": { body: { items: [{ key: "delivery", name: "Delivery problem" }] } },
    "GET /api/v1/entity-types/delivery": { body: { key: "delivery", version: 1, schema: SCHEMA } },
    "GET /api/v1/entity-types/delivery/capabilities": { body: { ops: ["read", "create", "write"], readable: ["summary", "order_number", "description"], writable: ["summary", "order_number", "description"] } },
    "GET /api/v1/records/delivery": { body: { items: [ticket()], total: 1 } },
    [`GET /api/v1/records/delivery/${ticket().id}`]: { body: ticket() },
    [`GET /api/v1/records/delivery/${ticket().id}/comments`]: { body: { items: [] } },
    ...over,
  }
}

export function signedOut(over: Record<string, Route> = {}): Record<string, Route> {
  return {
    "GET /portal/config": { body: CONFIG },
    "GET /api/v1/me": problem(401, "invalid_token"),
    "GET /portal/puzzle": { body: { puzzle: "p", bits: 1 } },
    "POST /portal/code": { status: 202, body: {} },
    ...over,
  }
}

export function fake(routes: Record<string, Route>) {
  const calls: Call[] = []
  const responses: string[] = []
  const fetch = (async (input: Request) => {
    const url = new URL(input.url)
    const text = input.method === "GET" ? "" : await input.clone().text()
    const call: Call = { method: input.method, path: url.pathname, search: url.searchParams, body: text ? JSON.parse(text) : undefined, headers: input.headers }
    calls.push(call)
    const route = routes[`${call.method} ${call.path}`] ?? problem(404, "not_found")
    const answer = typeof route === "function" ? await route(call) : route
    const status = answer.status ?? 200
    const body = status === 204 ? null : JSON.stringify(answer.body ?? {})
    if (body) responses.push(body)
    return new Response(body, { status, headers: { "Content-Type": "application/json", ...answer.headers } })
  }) as typeof globalThis.fetch
  return { fetch, calls, routes, responses, of: (key: string) => calls.filter((c) => `${c.method} ${c.path}` === key) }
}
