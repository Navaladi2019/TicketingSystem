// TICK-1378: the guard checkers on their own, with no browser (the e2e negative tests prove them on a
// real browser; these pin the rules).
import { fileURLToPath } from "node:url"
import { describe, expect, it } from "vitest"

import { checkHar, loadContractFile, type Har } from "../../e2e/guards/har"
import { checkPending, checkStorage } from "../../e2e/guards/storage"

const contract = loadContractFile(fileURLToPath(new URL("../../../api/openapi.bundled.yaml", import.meta.url)))
const CONSOLE = "http://localhost:18080"
const ISSUER = "http://localhost:8081/realms/nava"
const html = [{ name: "Accept", value: "text/html,application/xhtml+xml" }]
const har = (...entries: Array<[string, string, Array<{ name: string; value: string }>?]>): Har => ({
  log: { entries: entries.map(([method, url, headers]) => ({ request: { method, url, headers: headers ?? [{ name: "accept", value: "*/*" }] } })) },
})
const check = (h: Har, providerPageRequests?: Set<string>) => checkHar(h, contract, { consoleOrigin: CONSOLE, issuer: ISSUER, forbidden: ["Acme Corp"], ...(providerPageRequests ? { providerPageRequests } : {}) })

describe("CI-C1 HAR contract", () => {
  it("reads method and path template from the bundled spec", () => {
    expect(contract.some((o) => o.method === "GET" && o.template === "/api/v1/me")).toBe(true)
    expect(contract.some((o) => o.method === "PUT" && o.template === "/api/v1/tenant/settings/display-name")).toBe(true)
  })

  it("accepts the bundle, navigations, contract operations and the two OIDC calls", () => {
    expect(
      check(
        har(
          ["GET", `${CONSOLE}/portal`, html],
          ["GET", `${CONSOLE}/assets/index-abcdefgh.js`],
          ["GET", `${CONSOLE}/console/config.json`],
          ["GET", `${CONSOLE}/api/v1/me`],
          ["GET", `${CONSOLE}/api/v1/records/tickets/0b9f1c2e-aaaa-bbbb-cccc-ddddeeeeffff`],
          ["GET", `${ISSUER}/protocol/openid-connect/auth?client_id=nava-web`, html],
          ["POST", `${ISSUER}/protocol/openid-connect/token`],
          ["POST", `${ISSUER}/protocol/openid-connect/logout`, html],
          ["GET", "http://localhost:8081/resources/abc/login/keycloak.v2/css/styles.css"],
          ["GET", "data:image/png;base64,AAAA"],
        ),
      ),
    ).toEqual([])
  })

  it("fails on an unlisted path, a wrong method, an operator call, another host and a non-OIDC issuer call", () => {
    const problems = check(
      har(
        ["GET", `${CONSOLE}/internal/debug`],
        ["DELETE", `${CONSOLE}/api/v1/me`],
        ["GET", `${CONSOLE}/api/v1/nope`],
        ["POST", `${CONSOLE}/api/v1/operator/tenants`],
        ["GET", "https://cdn.example.com/font.woff2"],
        ["GET", `${ISSUER}/protocol/openid-connect/userinfo`],
        ["GET", `${ISSUER}/account`],
      ),
    )
    expect(problems).toHaveLength(7)
    expect(problems[3]).toContain("operator API")
  })

  it("fails when the display name is in a URL, encoded or not", () => {
    expect(check(har(["GET", `${CONSOLE}/api/v1/me?x=Acme%20Corp`]))).toHaveLength(1)
    expect(check(har(["GET", `${CONSOLE}/portal?t=Acme+Corp`, html]))).toHaveLength(1)
  })

  it("leaves Keycloak's own page requests to Keycloak, only on another origin", () => {
    const kc = "http://localhost:8081/realms/nava/login-actions/restart"
    expect(check(har(["GET", kc]), new Set([kc]))).toEqual([])
    expect(check(har(["GET", kc]))).toHaveLength(1)
  })
})

describe("CI-C3 storage", () => {
  const pending = JSON.stringify({ state: "abcdefgh.Lw", verifier: "v".repeat(64), nonce: "n".repeat(22), expires: 1 })
  it("accepts the two allowlisted keys, the PKCE record in sessionStorage", () => {
    expect(checkStorage({ local: [], session: [["nava.oidc.pending", pending], ["nava.reloaded-build", "b1"]], cookie: "", idb: [] })).toEqual([])
  })
  it("fails on a token anywhere, an unknown key, the record outside sessionStorage or with extra fields", () => {
    const jwt = "eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJ4In0.c2lnbmF0dXJl"
    expect(checkStorage({ local: [["nava.reloaded-build", jwt]], session: [], cookie: "", idb: [] })).toHaveLength(1)
    expect(checkStorage({ local: [["prefs", "{}"]], session: [], cookie: "", idb: [] })).toHaveLength(1)
    expect(checkStorage({ local: [["nava.oidc.pending", pending]], session: [], cookie: "", idb: [] })).toHaveLength(1)
    expect(checkStorage({ local: [], session: [], cookie: `t=${jwt}`, idb: [] })).toHaveLength(1)
    expect(checkPending(JSON.stringify({ state: "s", verifier: "v", nonce: "n", expires: 1, id_token: "x" }))).toHaveLength(1)
    expect(checkPending("not json")).toHaveLength(1)
  })
})
