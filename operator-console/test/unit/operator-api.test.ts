import { describe, expect, it } from "vitest"

import { createOperatorApi, NetworkError, OperatorProblem } from "~/api/operator"

interface Call {
  method: string
  url: string
  headers: Record<string, string>
  body: string | undefined
}

function harness(answers: Array<Response | Error>) {
  const calls: Call[] = []
  const tokens: Array<{ rejected: string } | undefined> = []
  let n = 0
  const api = createOperatorApi({
    baseUrl: "https://op.example",
    getToken: async (ctx) => {
      tokens.push(ctx)
      return ctx ? "tok-2" : "tok-1"
    },
    fetch: async (input, init) => {
      calls.push({ method: String(init?.method), url: String(input), headers: init?.headers as Record<string, string>, body: init?.body as string | undefined })
      const a = answers[Math.min(n++, answers.length - 1)]!
      if (a instanceof Error) throw a
      return a
    },
  })
  return { api, calls, tokens }
}

const json = (status: number, body: unknown, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json", ...headers } })

describe("operator API", () => {
  it("lists tenants with the filters, a lower-cased domain, and only /api/v1/operator paths", async () => {
    const { api, calls } = harness([json(200, { tenants: [] })])
    await api.listTenants({ state: "active", domain: " Acme.Example ", after: "x" })
    expect(calls[0]!.url).toBe("https://op.example/api/v1/operator/tenants?state=active&domain=acme.example&after=x")
    expect(calls[0]!.headers.authorization).toBe("Bearer tok-1")
  })

  it("reads a tenant with its ETag", async () => {
    const t = { id: "a", display_name: null, state: "active", state_version: 3, domains: [], created_at: "2026-12-20T14:10:00Z" }
    const { api } = harness([json(200, t, { ETag: '"3"' })])
    expect(await api.getTenant("a")).toEqual({ tenant: t, etag: '"3"' })
  })

  it("sends the Idempotency-Key on onboarding", async () => {
    const { api, calls } = harness([json(201, { tenant_id: "t", state: "active" })])
    await api.onboard({ admin_email: "a@b.example", email_domains: ["b.example"], identity_provider: { provider_id: "oidc", config: {} } }, "key-1")
    expect(calls[0]!.headers["idempotency-key"]).toBe("key-1")
    expect(calls[0]!.method).toBe("POST")
  })

  it("sends If-Match on a state change", async () => {
    const { api, calls } = harness([json(200, { id: "a", state: "suspended", state_version: 4 })])
    await api.setState("a", { state: "suspended", reason_code: "other", confirm_domain: "acme.example" }, '"3"')
    expect(calls[0]!.headers["if-match"]).toBe('"3"')
    expect(calls[0]!.url).toBe("https://op.example/api/v1/operator/tenants/a/state")
  })

  it("keeps the code, the field pointers and the current ETag of a problem", async () => {
    const { api } = harness([json(409, { code: "domain_claimed", errors: [{ pointer: "/email_domains/0" }] })])
    const err = await api.onboard({ admin_email: "", email_domains: [], identity_provider: { provider_id: "saml", config: {} } }, "k").catch((e: unknown) => e)
    expect(err).toBeInstanceOf(OperatorProblem)
    expect((err as OperatorProblem).code).toBe("domain_claimed")
    expect((err as OperatorProblem).fields).toEqual([{ pointer: "/email_domains/0" }])
    const { api: api2 } = harness([json(412, { code: "version_conflict" }, { ETag: '"5"' })])
    const e2 = (await api2.setState("a", { state: "active", reason_code: "other" }, '"3"').catch((e: unknown) => e)) as OperatorProblem
    expect(e2.status).toBe(412)
    expect(e2.etag).toBe('"5"')
  })

  it("refreshes once after a 401, naming the refused token", async () => {
    const { api, calls, tokens } = harness([json(401, {}), json(200, { tenants: [] })])
    await api.listTenants()
    expect(calls.map((c) => c.headers.authorization)).toEqual(["Bearer tok-1", "Bearer tok-2"])
    expect(tokens).toEqual([undefined, { rejected: "tok-1" }])
  })

  it("gives a second 401 to the caller as a problem", async () => {
    const { api } = harness([json(401, {}), json(401, {})])
    await expect(api.listTenants()).rejects.toMatchObject({ status: 401 })
  })

  it("turns a transport failure into NetworkError", async () => {
    const { api } = harness([new TypeError("failed")])
    await expect(api.listTenants()).rejects.toBeInstanceOf(NetworkError)
  })

  it("says a 200 on onboarding is a replay and a 201 is not", async () => {
    const body = { admin_email: "a@b.example", email_domains: ["b.example"], identity_provider: { provider_id: "oidc" as const, config: {} } }
    expect((await harness([json(200, { tenant_id: "t", state: "active" })]).api.onboard(body, "k")).replayed).toBe(true)
    expect((await harness([json(201, { tenant_id: "t", state: "active" })]).api.onboard(body, "k")).replayed).toBe(false)
  })

  it("tells the session about a 401 that survives the refresh, and about the first accepted answer", async () => {
    const seen: string[] = []
    const mk = (answers: Response[]) => {
      let n = 0
      return createOperatorApi({
        baseUrl: "https://op.example",
        getToken: async () => "t",
        fetch: async () => answers[Math.min(n++, answers.length - 1)]!,
        onUnauthorized: () => seen.push("expired"),
        onAccepted: () => seen.push("accepted"),
      })
    }
    await mk([json(401, {}), json(200, { items: [] })]).listTenants().catch(() => undefined)
    expect(seen).toEqual(["accepted"]) // a refresh that worked is not an expiry
    seen.length = 0
    await mk([json(401, {}), json(401, {})]).listTenants().catch(() => undefined)
    expect(seen).toEqual(["expired"])
  })
})
