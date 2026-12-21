import { describe, expect, it } from "vitest"
import { page } from "vitest/browser"

import { L, expectNoAxeViolations, fakeApi, ID_A, mount, problem } from "./harness"

async function fillOidc(opts: { domains?: string } = {}) {
  await L("Display name (optional)").fill("Acme Logistics")
  await L("Email domains").fill(opts.domains ?? "acme.example")
  await L("Admin email").fill("admin@acme.example")
  await L("Client ID").fill("acme-client")
  await L("Client secret").fill("s3cr3t-value")
  await L("Authorization URL").fill("https://sso.acme.example/auth")
  await L("Token URL").fill("https://sso.acme.example/token")
  await L("JWKS URL").fill("https://sso.acme.example/jwks")
}
const keyText = () => document.querySelector("[data-testid=idempotency-key]")!.textContent!
const submit = () => page.getByRole("button", { name: "Onboard tenant" }).last().click()

describe("Onboard tenant", () => {
  it("shows the request key with a copy button and a password field for the secret", async () => {
    await mount({ fake: fakeApi(), path: "/onboard" })
    await expect.element(page.getByRole("heading", { name: "Onboard tenant", level: 1 })).toBeVisible()
    expect(keyText()).toMatch(/^[0-9a-f-]{36}$/)
    await expect.element(page.getByRole("button", { name: "Request key (Idempotency-Key)" })).toBeVisible()
    expect((L("Client secret").element() as HTMLInputElement).type).toBe("password")
    await page.getByRole("button", { name: "Show client secret" }).click()
    expect((L("Client secret").element() as HTMLInputElement).type).toBe("text")
  })

  it("sends the body per provider with the key, and shows Done with the tenant id", async () => {
    const fake = fakeApi()
    await mount({ fake, path: "/onboard" })
    await fillOidc({ domains: "Acme.example, acme-ops.example" })
    const key = keyText()
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    const [body, sentKey] = fake.calls.find((c) => c.op === "onboard")!.args as [Record<string, unknown>, string]
    expect(sentKey).toBe(key)
    expect(body).toEqual({
      admin_email: "admin@acme.example",
      email_domains: ["acme.example", "acme-ops.example"],
      display_name: "Acme Logistics",
      identity_provider: {
        provider_id: "oidc",
        config: { clientId: "acme-client", authorizationUrl: "https://sso.acme.example/auth", tokenUrl: "https://sso.acme.example/token", jwksUrl: "https://sso.acme.example/jwks", clientSecret: "s3cr3t-value" },
      },
    })
    await expect.element(page.getByText(ID_A)).toBeVisible()
    await expect.element(page.getByRole("link", { name: "Open tenant" })).toBeVisible()
    // The secret is not in the page any more.
    expect(document.body.innerHTML).not.toContain("s3cr3t-value")
  })

  it("asks for the SAML settings of the SAML provider", async () => {
    const fake = fakeApi()
    await mount({ fake, path: "/onboard" })
    await page.getByText("SAML", { exact: true }).click()
    expect(L("Client secret").query()).toBeNull()
    await L("Email domains").fill("acme.example")
    await L("Admin email").fill("admin@acme.example")
    await L("Entity ID").fill("https://sso.acme.example/saml")
    await L("Single sign-on URL").fill("https://sso.acme.example/sso")
    await L("Signing certificate").fill("MIIC...")
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    const body = fake.calls.find((c) => c.op === "onboard")!.args[0] as { identity_provider: { provider_id: string; config: Record<string, string> } }
    expect(body.identity_provider.provider_id).toBe("saml")
    expect(Object.keys(body.identity_provider.config).sort()).toEqual(["entityId", "signingCertificate", "singleSignOnServiceUrl"])
  })

  it("does not send an incomplete form, and puts focus on the first problem", async () => {
    const fake = fakeApi()
    await mount({ fake, path: "/onboard" })
    await submit()
    await expect.element(page.getByText("Enter at least one domain.")).toBeVisible()
    expect(fake.calls.filter((c) => c.op === "onboard")).toHaveLength(0)
    expect(document.activeElement?.id).toBe("onboard-domains")
    await L("Email domains").fill("acme.example")
    await L("Admin email").fill("admin@other.example")
    await submit()
    await expect.element(page.getByText("This address must use one of the email domains above.")).toBeVisible()
  })

  it("keeps the same key on a retry after a 500, and makes a new one when a field changes", async () => {
    let n = 0
    const fake = fakeApi({
      onboard: async () => {
        if (n++ === 0) throw problem(500)
        return { tenant_id: ID_A, state: "active" as const }
      },
    })
    await mount({ fake, path: "/onboard" })
    await fillOidc()
    const key = keyText()
    await submit()
    await expect.element(page.getByText("Onboarding did not finish")).toBeVisible()
    expect(keyText()).toBe(key)
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    const keys = fake.calls.filter((c) => c.op === "onboard").map((c) => c.args[1])
    expect(keys).toEqual([key, key])
  })

  it("changes the key when any field changes", async () => {
    await mount({ fake: fakeApi(), path: "/onboard" })
    const key = keyText()
    await L("Display name (optional)").fill("A")
    const second = keyText()
    expect(second).not.toBe(key)
    await page.getByRole("radiogroup").getByText("SAML").click()
    expect(keyText()).not.toBe(second)
  })

  it("shows 409 domain_claimed at the domains field", async () => {
    const fake = fakeApi({ onboard: async () => { throw problem(409, "domain_claimed", [{ pointer: "/email_domains/0" }]) } })
    await mount({ fake, path: "/onboard" })
    await fillOidc()
    await submit()
    await expect.element(page.getByText(/already owns one of these domains/)).toBeVisible()
    expect(L("Email domains").element().getAttribute("aria-invalid")).toBe("true")
    await expect.poll(() => document.activeElement?.id).toBe("onboard-domains")
  })

  it("shows 422 invalid_idp_config at the settings and says nothing was saved wrongly", async () => {
    const fake = fakeApi({ onboard: async () => { throw problem(422, "invalid_idp_config", [{ pointer: "/identity_provider/config/tokenUrl" }]) } })
    await mount({ fake, path: "/onboard" })
    await fillOidc()
    await submit()
    await expect.element(page.getByText("The identity provider settings were refused")).toBeVisible()
    expect(L("Token URL").element().getAttribute("aria-invalid")).toBe("true")
    expect(L("Client ID").element().getAttribute("aria-invalid")).toBeNull()
    // What was typed is still there.
    expect((L("Client ID").element() as HTMLInputElement).value).toBe("acme-client")
  })

  it("is accessible, empty and with an error", async () => {
    const fake = fakeApi({ onboard: async () => { throw problem(500) } })
    await mount({ fake, path: "/onboard" })
    await expectNoAxeViolations()
    await fillOidc()
    await submit()
    await expect.element(page.getByText("Onboarding did not finish")).toBeVisible()
    await expectNoAxeViolations()
  })
})
