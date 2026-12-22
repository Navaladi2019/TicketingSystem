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
    expect((L("Entity ID").element() as HTMLInputElement).placeholder).toBe("https://idp.acme.example/saml/metadata")
    expect((L("Signing certificate (PEM)").element() as HTMLTextAreaElement).placeholder).toBe("-----BEGIN CERTIFICATE-----")
    await L("Email domains").fill("acme.example")
    await L("Admin email").fill("admin@acme.example")
    await L("Entity ID").fill("https://sso.acme.example/saml")
    await L("Single Sign-On Service URL").fill("https://sso.acme.example/sso")
    await L("Signing certificate (PEM)").fill("MIIC...")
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
    await expect.element(page.getByRole("button", { name: "Retry onboarding" })).toBeVisible()
    expect(page.getByRole("button", { name: "Onboard tenant" }).query()).toBeNull()
    await page.getByRole("button", { name: "Retry onboarding" }).click()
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
    await expect.element(page.getByText(`Domain "acme.example" is already claimed by another customer.`)).toBeVisible()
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

  it("goes back to Onboard tenant when a field changes after a 500", async () => {
    const fake = fakeApi({ onboard: async () => { throw problem(500) } })
    await mount({ fake, path: "/onboard" })
    await fillOidc()
    await submit()
    await expect.element(page.getByRole("button", { name: "Retry onboarding" })).toBeVisible()
    await L("Display name (optional)").fill("Changed")
    await expect.element(page.getByRole("button", { name: "Onboard tenant" }).last()).toBeVisible()
    expect(page.getByRole("button", { name: "Retry onboarding" }).query()).toBeNull()
  })

  it("names the claimed domain that the pointer indexes", async () => {
    const fake = fakeApi({ onboard: async () => { throw problem(409, "domain_claimed", [{ pointer: "/email_domains/1" }]) } })
    await mount({ fake, path: "/onboard" })
    await fillOidc({ domains: "free.example, taken.example" })
    await L("Admin email").fill("admin@free.example")
    await submit()
    await expect.element(page.getByText("Domain \"taken.example\" is already claimed by another customer.")).toBeVisible()
  })

  it("keeps the SAML additional settings closed with the note visible, and a 422 for one of them opens it", async () => {
    const fake = fakeApi({ onboard: async () => { throw problem(422, "invalid_idp_config", [{ pointer: "/identity_provider/config/singleLogoutServiceUrl" }]) } })
    await mount({ fake, path: "/onboard" })
    await page.getByText("SAML", { exact: true }).click()
    const details = document.querySelector("details") as HTMLDetailsElement
    expect(details.open).toBe(false)
    const note = page.getByTestId("advanced-note")
    await expect.element(note).toBeVisible()
    expect(note.element().textContent).toContain("SAML IdPs must emit email_verified=true.")
    expect(note.element().textContent).toContain("validateSignature=true and syncMode=IMPORT")
    await expect.element(L("Single logout URL")).not.toBeVisible()
    await L("Email domains").fill("acme.example")
    await L("Admin email").fill("admin@acme.example")
    await L("Entity ID").fill("https://sso.acme.example/saml")
    await L("Single Sign-On Service URL").fill("https://sso.acme.example/sso")
    await L("Signing certificate (PEM)").fill("MIIC...")
    await submit()
    await expect.element(page.getByText("The identity provider settings were refused")).toBeVisible()
    expect(details.open).toBe(true)
    await expect.element(L("Single logout URL")).toBeVisible()
    await expect.poll(() => document.activeElement?.id).toBe("onboard-singleLogoutServiceUrl")
    expect(L("Single logout URL").element().getAttribute("aria-invalid")).toBe("true")
  })

  it("sends the single logout URL when it is filled in", async () => {
    const fake = fakeApi()
    await mount({ fake, path: "/onboard" })
    await page.getByText("SAML", { exact: true }).click()
    await page.getByText("Additional SAML settings").click()
    await L("Email domains").fill("acme.example")
    await L("Admin email").fill("admin@acme.example")
    await L("Entity ID").fill("https://sso.acme.example/saml")
    await L("Single Sign-On Service URL").fill("https://sso.acme.example/sso")
    await L("Signing certificate (PEM)").fill("MIIC...")
    await L("Single logout URL").fill("https://sso.acme.example/slo")
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    const body = fake.calls.find((c) => c.op === "onboard")!.args[0] as { identity_provider: { config: Record<string, string> } }
    expect(body.identity_provider.config.singleLogoutServiceUrl).toBe("https://sso.acme.example/slo")
  })
})
