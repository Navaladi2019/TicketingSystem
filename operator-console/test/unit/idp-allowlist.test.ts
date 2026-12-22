// Adversarial regression guard (Security & Multi-Tenancy review of PR #1413, TICK-1499).
//
// The onboarding form must only ever send IdP config keys the server accepts for that provider.
// The server's allow-lists live in Go (`oidcConfigKeys`, `samlConfigKeys` in
// internal/identity/keycloak/directory.go); a key outside them is refused with 422, and a key such as
// kc.org.* or a policy key must never be something the operator UI can produce. This test reads the
// Go source so that a drift on either side (a new form field, a key removed from the server list)
// fails here instead of in production.
import { readFileSync } from "node:fs"
import { fileURLToPath } from "node:url"
import { describe, expect, it } from "vitest"

import { buildRequest, IDP_FIELDS, NAME_ID_FORMATS, PRINCIPAL_TYPES } from "~/screens/Onboard"

const goSource = readFileSync(fileURLToPath(new URL("../../../internal/identity/keycloak/directory.go", import.meta.url)), "utf8")

function goSet(name: string): Set<string> {
  const m = new RegExp(`${name}\\s*=\\s*toSet\\(([^)]*)\\)`, "s").exec(goSource)
  if (!m) throw new Error(`${name} not found in directory.go`)
  return new Set([...m[1]!.matchAll(/"([^"]+)"/g)].map((x) => x[1]!))
}

const SERVER = { oidc: goSet("oidcConfigKeys"), saml: goSet("samlConfigKeys") }
// Keys the platform forces itself; the form must never offer them, even though the server list has them.
const PLATFORM_OWNED = ["validateSignature", "syncMode"]

const base = { displayName: "Acme", domains: "acme.example", adminEmail: "admin@acme.example", idpDisplayName: "" }

describe("IdP config keys sent by the onboarding form", () => {
  it("parses non-empty server allow-lists", () => {
    expect(SERVER.oidc.size).toBeGreaterThan(5)
    expect(SERVER.saml.size).toBeGreaterThan(5)
  })

  for (const provider of ["oidc", "saml"] as const) {
    it(`${provider}: every field the form can send is on the server allow-list, and none is platform-owned`, () => {
      const offered = [...IDP_FIELDS[provider].required, ...IDP_FIELDS[provider].optional, ...(provider === "oidc" ? ["clientSecret"] : [])]
      expect(offered.filter((k) => !SERVER[provider].has(k))).toEqual([])
      expect(offered.filter((k) => PLATFORM_OWNED.includes(k))).toEqual([])
    })
  }

  it("saml: a form with every control set sends only allow-listed keys, and no OIDC secret", () => {
    const config: Record<string, string> = {}
    for (const k of [...IDP_FIELDS.saml.required, ...IDP_FIELDS.saml.optional]) config[k] = "v"
    config.nameIDPolicyFormat = NAME_ID_FORMATS[1]!.value
    config.principalType = PRINCIPAL_TYPES[1]!.value
    // Left over from an OIDC attempt or injected into state: must not travel with a SAML request.
    config.clientSecret = "s3cret"
    config.clientId = "c"
    config["kc.org.domain"] = "victim.example"
    const sent = Object.keys(buildRequest({ ...base, provider: "saml", config }).identity_provider.config)
    expect(sent.filter((k) => !SERVER.saml.has(k))).toEqual([])
    expect(sent).not.toContain("clientSecret")
    expect(sent).toContain("principalAttribute")
  })

  it("oidc: unknown or SAML keys in form state are never sent", () => {
    const config: Record<string, string> = { clientId: "c", clientSecret: "s", authorizationUrl: "https://a", tokenUrl: "https://t", jwksUrl: "https://j" }
    config["kc.org.domain"] = "victim.example"
    config.signingCertificate = "MII..."
    config.validateSignature = "false"
    const sent = Object.keys(buildRequest({ ...base, provider: "oidc", config }).identity_provider.config)
    expect(sent.filter((k) => !SERVER.oidc.has(k))).toEqual([])
    expect(sent).not.toContain("validateSignature")
    expect(sent).not.toContain("signingCertificate")
  })
})
