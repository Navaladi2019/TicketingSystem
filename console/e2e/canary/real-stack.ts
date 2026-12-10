// The canary stack on the real compose stack (CI-C5, ADR-013 D5, TICK-1382): the seed goes through the
// public admin API only, as the platform's own acceptance kits do. It creates a canary entity type whose
// ACL masks `secret` from everyone but the tenant's admins group, a record whose requester is the seeded
// requester (the masked role), and an update by the admin, so the record has history and audit entries.
//
// Not covered: the export range. No console screen exports yet; the screen that adds one registers it
// (README.md).
import { randomBytes } from "node:crypto"
import { request } from "@playwright/test"

import type { Canary, CanaryStack } from "./harness.ts"

interface Reply {
  status: number
  // eslint-disable-next-line @typescript-eslint/no-explicit-any
  json: any
  etag: string | null
}

const env = (k: string, d: string) => process.env[k] ?? d

export interface RealStackOptions {
  /** nava-core (the console is served from the same origin). */
  api?: string
  /** Keycloak's public URL. */
  keycloak?: string
  admin?: { username: string; password: string }
  /** The masked role: a requester of the admin's tenant, who signs in to walk the screens. */
  requester?: { username: string; password: string }
}

export function realCanaryStack(o: RealStackOptions = {}): CanaryStack {
  const api = o.api ?? env("CONSOLE_URL", "http://localhost:18080")
  const keycloak = o.keycloak ?? env("KEYCLOAK_PUBLIC_URL", "http://localhost:18081")
  const admin = o.admin ?? { username: env("NAVA_ADMIN_USER", "admin@tenant-a.test"), password: env("NAVA_ADMIN_PASSWORD", "dev-only-admin-a") }
  const requester = o.requester ?? { username: env("NAVA_REQUESTER_USER", "requester-emea@tenant-a.test"), password: env("NAVA_REQUESTER_PASSWORD", "dev-only-requester-emea") }

  // Playwright's request client, not fetch: the console's lint rule keeps every other caller on @nava/sdk.
  const http = () => request.newContext()

  async function token(who: { username: string; password: string }): Promise<string> {
    const ctx = await http()
    try {
      const res = await ctx.post(`${keycloak}/realms/nava/protocol/openid-connect/token`, {
        form: { grant_type: "password", client_id: "nava-test", scope: "openid", username: who.username, password: who.password },
      })
      if (!res.ok()) throw new Error(`canary seed: no token for ${who.username} from ${keycloak}: HTTP ${res.status()}`)
      return ((await res.json()) as { access_token: string }).access_token
    } finally {
      await ctx.dispose()
    }
  }

  async function call(bearer: string, method: string, path: string, body?: unknown, headers: Record<string, string> = {}): Promise<Reply> {
    const ctx = await http()
    try {
      const res = await ctx.fetch(`${api}${path}`, {
        method,
        headers: { authorization: `Bearer ${bearer}`, "content-type": "application/json", "idempotency-key": randomBytes(12).toString("hex"), ...headers },
        ...(body === undefined ? {} : { data: JSON.stringify(body) }),
      })
      const text = await res.text()
      let json: unknown = null
      try {
        json = text === "" ? null : JSON.parse(text)
      } catch {
        json = text
      }
      return { status: res.status(), json, etag: res.headers()["etag"] ?? null }
    } finally {
      await ctx.dispose()
    }
  }

  const must = async (what: string, want: number[], r: Promise<Reply>) => {
    const out = await r
    if (!want.includes(out.status)) throw new Error(`canary seed: ${what} answered HTTP ${out.status}: ${JSON.stringify(out.json).slice(0, 300)}`)
    return out
  }

  return {
    async seed(c: Canary) {
      const adminToken = await token(admin)
      const requesterToken = await token(requester)
      const me = await must("GET /me as the requester", [200], call(requesterToken, "GET", "/api/v1/me"))
      const requesterId = String(me.json.user_id)

      // The admins group, as the shipped Incident ACL names it.
      const incidentAcl = await must("GET the incident ACL", [200], call(adminToken, "GET", "/api/v1/entity-types/incident/access"))
      const adminsRule = (incidentAcl.json.rules as { id: string; who: { groups?: string[] } }[]).find((r) => r.id === "default-admins")
      const adminsGroup = adminsRule?.who.groups?.[0]
      if (!adminsGroup) throw new Error("canary seed: the incident ACL has no default-admins group (was the stack seeded?)")

      // A type per run: types stay on a stack, and a run must find only its own record.
      c.type = `canary-${randomBytes(4).toString("hex")}`
      const schema = {
        $schema: "https://json-schema.org/draft/2020-12/schema",
        type: "object",
        additionalProperties: false,
        required: ["state"],
        properties: {
          // `visible` is titled with the canary so the raise form, which carries no record, still shows CANARY-V.
          [c.visibleKey]: { type: "string", title: c.visible, maxLength: 160 },
          [c.maskedKey]: { type: "string", title: c.maskedKey, maxLength: 160 },
          state: { type: "string", title: "State", enum: ["new", "closed"], default: "new" },
          requester: { type: "string", format: "uuid", title: "Requester" },
        },
      }
      await must(
        "creating the canary type",
        [201],
        call(adminToken, "POST", "/api/v1/entity-types", {
          key: c.type,
          name: "Canary",
          number_prefix: "CAN",
          definition: {
            schema,
            fixed_columns: { state: "state", requester: "requester_id" },
            states: { initial: "new", states: ["new", "closed"], transitions: [{ from: "new", to: "closed" }] },
          },
        }),
      )

      const admins = { groups: [adminsGroup] }
      await must(
        "publishing the canary ACL",
        [200, 201],
        call(
          adminToken,
          "PUT",
          `/api/v1/entity-types/${c.type}/access`,
          {
            rules: [
              { id: "admins", ops: ["read", "write", "internal"], who: admins },
              { id: "requester", ops: ["read"], who: { requester: true } },
              { id: "requester-new", ops: ["read", "write"], who: { requester: true }, where: [{ column: "state", op: "eq", values: ["new"] }] },
            ],
            // Everyone outside the admins group, the requester included, is the masked role.
            masks: [{ field: c.maskedKey, read: admins, write: admins }],
          },
          { "if-match": 'W/"0"' },
        ),
      )

      const made = await must(
        "creating the canary record",
        [201],
        call(adminToken, "POST", `/api/v1/records/${c.type}`, { data: { [c.visibleKey]: "before", [c.maskedKey]: "before", state: "new", requester: requesterId } }),
      )
      c.recordId = String(made.json.id)
      // The update: a history entry and an audit diff on the masked path.
      await must(
        "updating the canary record",
        [200],
        call(
          adminToken,
          "PATCH",
          `/api/v1/records/${c.type}/${c.recordId}`,
          { data: { [c.visibleKey]: c.visible, [c.maskedKey]: c.masked } },
          { "content-type": "application/merge-patch+json", "if-match": made.etag ?? `W/"${made.json.version}"` },
        ),
      )
    },
  }
}
