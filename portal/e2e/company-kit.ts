// What the S71 kit needs besides the browser: set up through the public and operator APIs, the stand-in company's
// Keycloak (realm standin-company), and a small HTTP client for the run "through the API". This is the test's
// own code, not the page's, which may only use @nava/sdk.
import { execFileSync } from "node:child_process"
import { createHash, createHmac } from "node:crypto"
import { request as httpRequest } from "node:http"
import { fileURLToPath } from "node:url"
import { expect } from "@playwright/test"

const env = (name: string, fallback: string) => process.env[name] ?? fallback
const CORE = env("S71_CORE_URL", "http://127.0.0.1:18080")
/** Named as the realm names itself: the issuer must match it exactly, with no slash at the end. */
export const KEYCLOAK = env("S71_KEYCLOAK_URL", "http://localhost:18081")
const ONBOARD = env("S71_ONBOARD_URL", "http://127.0.0.1:18082")
const MAIL = env("S71_MAIL_URL", "http://127.0.0.1:18084")
export const PORT = env("S71_PORTAL_PORT", "18083")
export const SHOTS = env("S71_EVIDENCE", "test-results/evidence")
export const ISSUER = `${KEYCLOAK}/realms/standin-company`

export const A = { id: "00000000-0000-4000-8000-0000000000a1", slug: "tenant-a" }
export const B = { id: "00000000-0000-4000-8000-0000000000b1", slug: "tenant-b" }
export type Tenant = typeof A
export const host = (t: Tenant) => `${t.slug}.portal.localhost:${PORT}`
export const site = (t: Tenant) => `http://${host(t)}`

let n = 0
/** Unique in this run, and across the browsers' runs on one stack. */
export const unique = (what: string) => `${what}-${Date.now().toString(36)}-${n++}`

// ---- plain HTTP ----

export interface Reply {
  status: number
  headers: Record<string, string | string[] | undefined>
  text: string
}

export type Jar = Record<string, string>

/** One request, no redirect followed. Cookies are kept by hand: they are `Secure`, and this is `http`. */
export function send(url: string, options: { method?: string; headers?: Record<string, string>; body?: string; jar?: Jar } = {}): Promise<Reply> {
  const { method = "GET", headers = {}, body, jar } = options
  const cookie = jar ? Object.entries(jar).map(([k, v]) => `${k}=${v}`).join("; ") : ""
  const sent = { ...headers, ...(cookie ? { Cookie: cookie } : {}), ...(body === undefined ? {} : { "Content-Length": String(Buffer.byteLength(body)) }) }
  return new Promise((resolve, reject) => {
    // The stack publishes on 127.0.0.1 only, and Node may try ::1 first for "localhost".
    const req = httpRequest(url, { method, headers: sent, family: 4 }, (res) => {
      const chunks: Buffer[] = []
      res.on("data", (c: Buffer) => chunks.push(c))
      res.on("end", () => {
        for (const line of res.headers["set-cookie"] ?? []) {
          const [pair] = line.split(";")
          const at = pair!.indexOf("=")
          if (jar) jar[pair!.slice(0, at)] = pair!.slice(at + 1)
        }
        resolve({ status: res.statusCode!, headers: res.headers, text: Buffer.concat(chunks).toString() })
      })
    })
    req.on("error", reject)
    req.end(body)
  })
}

/** A request to a tenant's support address, as a browser there would send it. Needs no DNS: the proxy is local. */
export const visit = (t: Tenant, path: string, jar: Jar, options: { method?: string; json?: unknown; headers?: Record<string, string> } = {}) =>
  send(`http://127.0.0.1:${PORT}${path}`, {
    method: options.method ?? "GET",
    jar,
    headers: { Host: host(t), Origin: site(t), ...(options.json === undefined ? {} : { "Content-Type": "application/json" }), ...options.headers },
    ...(options.json === undefined ? {} : { body: JSON.stringify(options.json) }),
  })

type Call = { method?: string; token?: string; headers?: Record<string, string>; data?: unknown; form?: Record<string, string>; expect?: number[] }

export async function json(url: string, { method = "GET", token, headers = {}, data, form, expect: statuses = [200, 201, 204] }: Call = {}) {
  const body = form ? new URLSearchParams(form).toString() : data === undefined ? undefined : JSON.stringify(data)
  const type = form ? "application/x-www-form-urlencoded" : "application/json"
  const reply = await send(url, {
    method,
    headers: { ...(body === undefined ? {} : { "Content-Type": type }), ...headers, ...(token ? { Authorization: `Bearer ${token}` } : {}) },
    ...(body === undefined ? {} : { body }),
  })
  expect(statuses, `${method} ${url}: ${reply.text}`).toContain(reply.status)
  return { status: reply.status, data: reply.text ? JSON.parse(reply.text) : undefined, etag: String(reply.headers.etag ?? "") }
}

// ---- tokens ----

function totp(secret: string) {
  const counter = Buffer.alloc(8)
  counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)))
  const h = createHmac("sha1", secret).update(counter).digest()
  return String((h.readUInt32BE(h[h.length - 1]! & 15) & 0x7fffffff) % 1_000_000).padStart(6, "0")
}

const grant = (realm: string, form: Record<string, string>) =>
  send(`${KEYCLOAK}/realms/${realm}/protocol/openid-connect/token`, {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ grant_type: "password", ...form }).toString(),
  })

let operator = { token: "", until: 0 }

/**
 * The operator's token, kept while it lasts. A one-time code is good once: another browser's run may just have used
 * this one, so a refusal waits for the next.
 */
export async function operatorToken(): Promise<string> {
  if (Date.now() < operator.until) return operator.token
  let reply: Reply | undefined
  await expect
    .poll(
      async () => {
        const secret = env("NAVA_DEV_OPERATOR_TOTP_SECRET", "NavaDevOperatorTotp1")
        reply = await grant("nava-operators", { client_id: "nava-operator-cli", scope: "openid", username: "operator@nava.test", password: "dev-only-operator", totp: totp(secret) })
        return reply.status
      },
      { timeout: 75_000, intervals: [1_000, 5_000] },
    )
    .toBe(200)
  const { access_token, expires_in } = JSON.parse(reply!.text)
  operator = { token: access_token, until: Date.now() + (expires_in - 60) * 1000 }
  return operator.token
}

export async function adminToken(t: Tenant): Promise<string> {
  const reply = await grant("nava", { client_id: "nava-test", scope: "openid", username: `admin@${t.slug}.test`, password: `dev-only-admin-${t.slug.slice(-1)}` })
  expect(reply.status, reply.text).toBe(200)
  return JSON.parse(reply.text).access_token
}

// ---- the tenant ----

export async function supportAddress(t: Tenant) {
  await json(`${ONBOARD}/api/v1/operator/portal-addresses`, { token: await operatorToken(), method: "POST", data: { tenant_id: t.id, slug: t.slug } })
}

export interface Settings {
  email?: boolean
  oidc?: boolean
  registration?: "invite_only" | "approval" | "open"
  consent?: string | undefined
  blocked?: string[]
}

/** Outside access on, for incident. The whole document: what is left out here goes back to its default. */
export async function settings(t: Tenant, { email = true, oidc = true, registration = "invite_only", consent, blocked = [] }: Settings = {}) {
  const token = await adminToken(t)
  const url = `${CORE}/api/v1/tenant/settings/external-access`
  const { etag } = await json(url, { token })
  await json(url, {
    token,
    method: "PUT",
    headers: { "If-Match": etag, "Idempotency-Key": unique("s71-settings") },
    data: {
      enabled: true,
      methods: { email, oidc, guest: false },
      registration,
      blocked_domains: blocked,
      types: { incident: { read: ["short_description", "description", "state", "requester"], write: ["short_description", "description"] } },
      support: { name: "Support", contact: "help@tenant.example" },
      ...(consent ? { consent: { version: unique("v"), text: consent } } : {}),
    },
  })
}

export async function invite(t: Tenant, email: string) {
  await json(`${CORE}/api/v1/external-invitations`, { token: await adminToken(t), method: "POST", headers: { "Idempotency-Key": unique("invite") }, data: { email } })
}

/** A customer company with one accepted domain. Its name must appear nowhere on the page. */
export async function customer(t: Tenant) {
  const key = unique("zzcustomer")
  const name = `Secret Name ${key}`
  const domain = `${key}.example`
  const { data } = await json(`${CORE}/api/v1/external-customers`, { token: await adminToken(t), method: "POST", headers: { "Idempotency-Key": key }, data: { name, domains: [domain] } })
  return { id: data.id as string, name, domain }
}

export async function externalUsers(t: Tenant) {
  return (await json(`${CORE}/api/v1/external-users?limit=200`, { token: await adminToken(t) })).data.items as { email: string | null }[]
}

// ---- the company's side: a client of its own for each connection; nava-broker is left alone ----

async function keycloakClient(redirect: string, clientId: string) {
  const login = await grant("master", { client_id: "admin-cli", username: env("KEYCLOAK_ADMIN", "admin"), password: env("KEYCLOAK_ADMIN_PASSWORD", "dev-only-admin") })
  expect(login.status, login.text).toBe(200)
  await json(`${KEYCLOAK}/admin/realms/standin-company/clients`, {
    token: JSON.parse(login.text).access_token,
    method: "POST",
    data: { clientId, publicClient: true, standardFlowEnabled: true, redirectUris: [redirect], defaultClientScopes: ["basic", "profile", "email"], optionalClientScopes: [] },
  })
}

export interface Connection {
  id: string
  label: string
  /** Changes the connection, keeping everything not named. */
  change(over: Record<string, unknown>): Promise<void>
}

/** The operator connects a sign-in to a tenant (docs/operator/company-connections.md). */
export async function connect(t: Tenant, over: Record<string, unknown> = {}): Promise<Connection> {
  const clientId = unique("s71-kit")
  const document: Record<string, unknown> = { tenant_id: t.id, label: unique("Company"), issuer: ISSUER, client_id: clientId, ...over }
  const url = `${ONBOARD}/api/v1/operator/external-connections`
  const made = await json(url, { token: await operatorToken(), method: "POST", data: document })
  // Not the answer's callback_url: that is https with no port, and the local nava-portal sends its own http address.
  await keycloakClient(`${site(t)}/portal/sso/callback/${made.data.id}`, clientId)
  let etag = made.etag
  return {
    id: made.data.id,
    label: String(document.label),
    async change(more) {
      Object.assign(document, more)
      etag = (await json(`${url}/${made.data.id}`, { token: await operatorToken(), method: "PUT", headers: { "If-Match": etag }, data: document })).etag
    },
  }
}

// ---- mail, the emailed code, and the company's page over plain HTTP ----

export const mails = async (to: string) => ((await json(`${MAIL}/messages`)).data as { to: string; body: string }[]).filter((m) => m.to.includes(to))

export async function newCode(email: string, before: number) {
  await expect.poll(async () => (await mails(email)).length, { timeout: 15_000 }).toBeGreaterThan(before)
  return /:\r?\n\r?\n(\S+)\r?\n/.exec((await mails(email))[0]!.body)![1]!
}

/** POST /portal/code, with the bot puzzle solved as the page solves it. */
export async function askForCode(t: Tenant, email: string, jar: Jar) {
  const { puzzle, bits } = JSON.parse((await visit(t, "/portal/puzzle", jar)).text)
  for (let i = 0; ; i++) {
    const solution = i.toString(36)
    const sum = createHash("sha256").update(`${puzzle}:${solution}`).digest()
    let zero = 0
    for (const byte of sum) {
      zero += byte === 0 ? 8 : Math.clz32(byte) - 24
      if (byte !== 0) break
    }
    if (zero >= bits) return visit(t, "/portal/code", jar, { method: "POST", json: { email, puzzle, solution } })
  }
}

export const PASSWORD = "Dev-only-person-1!"
const unescape = (s: string) => s.replaceAll("&amp;", "&")

/**
 * Signs in through a connection without a browser: our start address, the company's registration form (its people
 * register themselves), and our callback. Answers where the callback sends the browser.
 */
export async function companySignIn(t: Tenant, connection: string, email: string, jar: Jar) {
  const start = await visit(t, `/portal/sso/start?connection=${connection}`, jar)
  expect(start.status, start.text).toBe(302)
  const company: Jar = {}
  const login = await send(String(start.headers.location), { jar: company })
  const register = /href="([^"]*login-actions\/registration[^"]*)"/.exec(login.text)
  expect(register, login.text).not.toBeNull()
  const form = await send(new URL(unescape(register![1]!), KEYCLOAK).href, { jar: company })
  const action = /<form[^>]*action="([^"]*)"/.exec(form.text)
  expect(action, form.text).not.toBeNull()
  let reply = await send(unescape(action![1]!), {
    method: "POST",
    jar: company,
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: new URLSearchParams({ email, firstName: "Kit", lastName: "Person", password: PASSWORD, "password-confirm": PASSWORD }).toString(),
  })
  while (String(reply.headers.location ?? "").startsWith(KEYCLOAK)) reply = await send(String(reply.headers.location), { jar: company })
  expect(reply.status, reply.text).toBe(302)
  const back = new URL(String(reply.headers.location))
  const done = await visit(t, `${back.pathname}${back.search}`, jar)
  expect(done.status, done.text).toBe(302)
  return String(done.headers.location)
}

// ---- the database, for what no API can show: that nothing was written ----

/** How many people, sign-ins, sessions and consents a tenant has. */
export function rows(t: Tenant): string {
  const count = (table: string) => `(SELECT count(*) FROM ${table} WHERE tenant_id = '${t.id}')`
  const sql = `SELECT ${["principals", "external_identity", "external_session", "external_consent"].map(count).join(" || ',' || ")}`
  return execFileSync("docker", ["compose", "exec", "-T", "postgres", "sh", "-c", "PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -q -At -X -v ON_ERROR_STOP=1 -U pgadmin -d nava"], {
    cwd: fileURLToPath(new URL("../../", import.meta.url)),
    input: `${sql}\n`,
    encoding: "utf8",
    env: { ...process.env, MSYS_NO_PATHCONV: "1" },
  }).trim()
}
