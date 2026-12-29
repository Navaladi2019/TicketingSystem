import { describe, expect, it } from "vitest"
import { page } from "vitest/browser"

import { L, expectNoAxeViolations, fakeApi, ID_A, lastQueryClient, mount, problem } from "./harness"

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
    expect(document.getElementById("onboard-idpDisplayName") as HTMLInputElement).toHaveProperty("placeholder", "e.g. Acme SAML")
    expect((L("Entity ID").element() as HTMLInputElement).placeholder).toBe("e.g. https://auth.nava.example/realms/nava")
    expect((L("Signing certificate (PEM)").element() as HTMLTextAreaElement).placeholder).toBe("-----BEGIN CERTIFICATE-----")
    await L("Email domains").fill("acme.example")
    await L("Admin email").fill("admin@acme.example")
    await L("Entity ID").fill("https://sso.acme.example/saml")
    await L("Identity provider's entity ID").fill("urn:acme:login")
    await L("Single Sign-On Service URL").fill("https://sso.acme.example/sso")
    await L("Signing certificate (PEM)").fill("MIIC...")
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    const body = fake.calls.find((c) => c.op === "onboard")!.args[0] as { identity_provider: { provider_id: string; config: Record<string, string> } }
    expect(body.identity_provider.provider_id).toBe("saml")
    expect(Object.keys(body.identity_provider.config).sort()).toEqual(["entityId", "idpEntityId", "signingCertificate", "singleSignOnServiceUrl"])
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

  it("says a cancelled setup needs a new request key, keeps the form, and a change makes that key", async () => {
    let n = 0
    const fake = fakeApi({ onboard: async () => { if (n++ === 0) throw problem(409, "onboarding_abandoned"); return { tenant_id: ID_A, state: "active" as const } } })
    await mount({ fake, path: "/onboard" })
    await fillOidc()
    const key = keyText()
    await submit()
    const alert = page.getByRole("alert").filter({ hasText: "This setup was cancelled. Change a field or reload the page to get a new request key, then send it again." })
    await expect.element(alert).toBeVisible()
    await expect.poll(() => alert.element().contains(document.activeElement) || document.activeElement?.contains(alert.element())).toBe(true)
    expect(document.activeElement).not.toBe(document.body)
    expect(page.getByText(/identity provider already holds a conflicting entry/).query()).toBeNull()
    expect(page.getByRole("button", { name: "Retry onboarding" }).query()).toBeNull()
    expect((L("Client ID").element() as HTMLInputElement).value).toBe("acme-client")
    expect((L("Admin email").element() as HTMLInputElement).value).toBe("admin@acme.example")
    await L("Client ID").fill("acme-client-2")
    await expect.poll(() => page.getByText(/This setup was cancelled/).query()).toBeNull()
    expect(keyText()).not.toBe(key)
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    expect(fake.calls.filter((c) => c.op === "onboard").map((c) => c.args[1])).toEqual([key, expect.not.stringMatching(key)])
  })

  it("shows 422 invalid_idp_config at the settings and says nothing was saved wrongly", async () => {
    const fake = fakeApi({ onboard: async () => { throw problem(422, "invalid_idp_config", [{ pointer: "/identity_provider/config/tokenUrl" }]) } })
    await mount({ fake, path: "/onboard" })
    await fillOidc()
    await submit()
    await expect.element(page.getByText("The identity provider settings were refused")).toBeVisible()
    await expect.element(page.getByText("Check the identity provider settings below, correct them and send again. A corrected form gets a new request key. If the next attempt says a domain is claimed, the failed setup may still hold it. Find that setup in Tenants by its domain and copy its tenant ID. Run nava-operator tenant abandon <tenant-id> --reason wrong_details, then send again.", { exact: true })).toBeVisible()
    expect(L("Token URL").element().getAttribute("aria-invalid")).toBe("true")
    // A filled-in value the platform refused is not "required".
    await expect.element(page.getByText("The platform refused this value. Check it and send again.")).toBeVisible()
    expect(page.getByText("This setting is required.").query()).toBeNull()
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
    const toggle = () => document.getElementById("onboard-advanced-toggle")!
    const isOpen = () => toggle().getAttribute("aria-expanded") === "true"
    expect(isOpen()).toBe(false)
    // The toggle is named by the heading alone: the note is not part of it.
    await expect.element(page.getByRole("button", { name: "Additional SAML settings", exact: true })).toBeVisible()
    const note = page.getByTestId("advanced-note")
    await expect.element(note).toBeVisible()
    expect(note.element().textContent).toContain("SAML IdPs must emit email_verified=true.")
    expect(note.element().textContent).toContain("validateSignature=true and syncMode=IMPORT")
    await expect.element(L("Single logout URL")).not.toBeVisible()
    await L("Email domains").fill("acme.example")
    await L("Admin email").fill("admin@acme.example")
    await L("Entity ID").fill("https://sso.acme.example/saml")
    await L("Identity provider's entity ID").fill("urn:acme:login")
    await L("Single Sign-On Service URL").fill("https://sso.acme.example/sso")
    await L("Signing certificate (PEM)").fill("MIIC...")
    await submit()
    await expect.element(page.getByText("The identity provider settings were refused")).toBeVisible()
    expect(isOpen()).toBe(true)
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
    await L("Identity provider's entity ID").fill("urn:acme:login")
    await L("Single Sign-On Service URL").fill("https://sso.acme.example/sso")
    await L("Signing certificate (PEM)").fill("MIIC...")
    await L("Single logout URL").fill("https://sso.acme.example/slo")
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    const body = fake.calls.find((c) => c.op === "onboard")!.args[0] as { identity_provider: { config: Record<string, string> } }
    expect(body.identity_provider.config.singleLogoutServiceUrl).toBe("https://sso.acme.example/slo")
  })

  async function fillSaml() {
    await page.getByText("SAML", { exact: true }).click()
    await L("Email domains").fill("acme.example")
    await L("Admin email").fill("admin@acme.example")
    await L("Entity ID").fill("https://sso.acme.example/saml")
    await L("Identity provider's entity ID").fill("urn:acme:login")
    await L("Single Sign-On Service URL").fill("https://sso.acme.example/sso")
    await L("Signing certificate (PEM)").fill("MIIC...")
  }
  const samlConfig = (fake: ReturnType<typeof fakeApi>) => (fake.calls.find((c) => c.op === "onboard")!.args[0] as { identity_provider: { config: Record<string, string> } }).identity_provider.config

  it("asks for the provider's own name after ours, says where it is, and does not send the form without it", async () => {
    const fake = fakeApi()
    await mount({ fake, path: "/onboard" })
    expect(L("Identity provider's entity ID").query()).toBeNull() // OpenID Connect has no such setting
    await fillSaml()
    const field = L("Identity provider's entity ID")
    const input = field.element() as HTMLInputElement
    expect(input.placeholder).toBe("e.g. https://login.acme.example or urn:acme:login")
    expect(document.getElementById("onboard-idpEntityId-help")!.textContent).toBe(
      "The provider's own name, not ours. Entity ID above is our name. In the customer's metadata file, copy the entityID value of the EntityDescriptor element exactly as written. It can be a web address or start with urn:.",
    )
    const ids = [...document.querySelectorAll<HTMLElement>("form input, form textarea")].map((e) => e.id)
    const from = ids.indexOf("onboard-entityId")
    expect(ids.slice(from, from + 3)).toEqual(["onboard-entityId", "onboard-idpEntityId", "onboard-singleSignOnServiceUrl"])
    for (const blank of ["", "   "]) {
      await field.fill(blank)
      await submit()
      await expect.element(page.getByText("This setting is required.")).toBeVisible()
      await expect.element(page.getByText("Fix 1 field before sending.")).toBeVisible()
      await expect.poll(() => document.activeElement?.id).toBe("onboard-idpEntityId")
      expect(input.getAttribute("aria-invalid")).toBe("true")
      expect(input.getAttribute("aria-describedby")).toBe("onboard-idpEntityId-help onboard-idpEntityId-error")
    }
    expect(fake.calls.filter((c) => c.op === "onboard")).toHaveLength(0)
    await expectNoAxeViolations()
  })

  it.each([
    ["urn:Acme:Login", "urn:Acme:Login"],
    ["  https://Login.acme.example/?a=1&b=2/  ", "https://Login.acme.example/?a=1&b=2/"],
  ])("sends the provider's name %j as it is, without the outer spaces", async (typed, sent) => {
    const fake = fakeApi()
    await mount({ fake, path: "/onboard" })
    await fillSaml()
    await L("Identity provider's entity ID").fill(typed)
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    expect(samlConfig(fake).idpEntityId).toBe(sent)
  })

  it("keeps the values and marks no field when the platform refuses the SAML settings as a whole", async () => {
    const fake = fakeApi({ onboard: async () => { throw problem(422, "invalid_idp_config", [{ pointer: "/identity_provider/config" }]) } })
    await mount({ fake, path: "/onboard" })
    await fillSaml()
    await submit()
    await expect.element(page.getByText("The identity provider settings were refused")).toBeVisible()
    await expect.poll(() => document.activeElement?.id).toBe("onboard-alert")
    expect(document.querySelectorAll("form [aria-invalid=true]")).toHaveLength(0)
    expect((L("Identity provider's entity ID").element() as HTMLInputElement).value).toBe("urn:acme:login")
  })

  it("shows the SAML additional settings per the design, with the defaults that send no key", async () => {
    const fake = fakeApi()
    await mount({ fake, path: "/onboard" })
    await fillSaml()
    await page.getByText("Additional SAML settings").click()
    expect((L("Single logout URL").element() as HTMLInputElement).placeholder).toBe("https://idp.acme.example/saml/slo")
    const nameId = L("Name ID format").element() as HTMLSelectElement
    expect([...nameId.options].map((o) => o.text)).toEqual(["IdP default", "Email address", "Persistent", "Transient", "Unspecified"])
    expect(nameId.selectedOptions[0]!.text).toBe("IdP default")
    const who = L("User identity from").element() as HTMLSelectElement
    expect([...who.options].map((o) => o.text)).toEqual(["Subject NameID", "Attribute", "Attribute friendly name"])
    expect(who.selectedOptions[0]!.text).toBe("Subject NameID")
    expect(L("Attribute name").query()).toBeNull() // only for an attribute option
    for (const name of ["Require signed assertions", "Send AuthnRequest with HTTP-POST", "Expect responses with HTTP-POST"]) {
      expect((page.getByLabelText(name).element() as HTMLInputElement).checked).toBe(false)
    }
    await expect.element(page.getByText("Off sends it with HTTP-Redirect.")).toBeVisible()
    await expect.element(page.getByText("Off expects HTTP-Redirect.")).toBeVisible()
    await expect.element(page.getByRole("group", { name: "Bindings and signatures" })).toBeVisible()
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    expect(Object.keys(samlConfig(fake)).sort()).toEqual(["entityId", "idpEntityId", "signingCertificate", "singleSignOnServiceUrl"])
  })

  it("sends the chosen name ID format, the attribute settings and each ticked box", async () => {
    const fake = fakeApi()
    await mount({ fake, path: "/onboard" })
    await fillSaml()
    await page.getByText("Additional SAML settings").click()
    await L("Name ID format").selectOptions("Persistent")
    await L("User identity from").selectOptions("Attribute friendly name")
    await L("Attribute name").fill("mail")
    await page.getByLabelText("Require signed assertions").click()
    await page.getByLabelText("Send AuthnRequest with HTTP-POST").click()
    await page.getByLabelText("Expect responses with HTTP-POST").click()
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    expect(samlConfig(fake)).toMatchObject({
      nameIDPolicyFormat: "urn:oasis:names:tc:SAML:2.0:nameid-format:persistent",
      principalType: "FRIENDLY_ATTRIBUTE",
      principalAttribute: "mail",
      wantAssertionsSigned: "true",
      postBindingAuthnRequest: "true",
      postBindingResponse: "true",
    })
  })

  it("requires the attribute name for an attribute option, opens the section on it, and does not send it after going back to Subject NameID", async () => {
    const fake = fakeApi()
    await mount({ fake, path: "/onboard" })
    await fillSaml()
    await page.getByText("Additional SAML settings").click()
    await L("User identity from").selectOptions("Attribute")
    await page.getByText("Additional SAML settings").click() // close it
    await submit()
    expect(fake.calls.filter((c) => c.op === "onboard")).toHaveLength(0)
    expect(document.getElementById("onboard-advanced-toggle")!.getAttribute("aria-expanded")).toBe("true")
    await expect.poll(() => document.activeElement?.id).toBe("onboard-principalAttribute")
    expect(L("Attribute name").element().getAttribute("aria-invalid")).toBe("true")
    await L("Attribute name").fill("email")
    await L("User identity from").selectOptions("Subject NameID")
    expect(L("Attribute name").query()).toBeNull()
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    expect(samlConfig(fake).principalAttribute).toBeUndefined()
    expect(samlConfig(fake).principalType).toBeUndefined()
  })

  it("keeps the keyboard order: certificate, disclosure, the fields in the design order, Cancel, Onboard tenant", async () => {
    await mount({ fake: fakeApi(), path: "/onboard" })
    await fillSaml()
    await page.getByText("Additional SAML settings").click()
    await L("User identity from").selectOptions("Attribute")
    await expectNoAxeViolations()
    const tabbable = [...document.querySelectorAll<HTMLElement>("form a[href], form button, form input, form select, form textarea, form summary")].filter((e) => !(e as HTMLInputElement).disabled && (e as HTMLInputElement).type !== "radio")
    const ids = tabbable.map((e) => e.id || e.textContent?.trim() || e.tagName)
    const from = ids.indexOf("onboard-signingCertificate")
    expect(ids.slice(from, from + 11)).toEqual([
      "onboard-signingCertificate",
      "onboard-advanced-toggle",
      "onboard-singleLogoutServiceUrl",
      "onboard-nameIDPolicyFormat",
      "onboard-principalType",
      "onboard-principalAttribute",
      "onboard-wantAssertionsSigned",
      "onboard-postBindingAuthnRequest",
      "onboard-postBindingResponse",
      "Cancel",
      "Onboard tenant",
    ])
  })

  it("says nothing new was created when the platform answers that the request had already finished", async () => {
    const fake = fakeApi({ onboard: async () => ({ tenant_id: ID_A, state: "active" as const, replayed: true }) })
    await mount({ fake, path: "/onboard" })
    await fillOidc()
    await submit()
    await expect.element(page.getByText("This request had already finished. Nothing new was created.")).toBeVisible()
  })

  it("does not keep the client secret in React Query after sending", async () => {
    const fake = fakeApi()
    await mount({ fake, path: "/onboard" })
    await fillOidc()
    await submit()
    await expect.element(page.getByRole("heading", { name: "Customer onboarded" })).toBeVisible()
    // The request did carry it ...
    expect(JSON.stringify(fake.calls.find((c) => c.op === "onboard")!.args[0])).toContain("s3cr3t-value")
    // ... but nothing the cache holds does.
    const held = JSON.stringify([...lastQueryClient!.getMutationCache().getAll().map((m) => m.state.data), ...lastQueryClient!.getQueryCache().getAll().map((q) => q.state.data)])
    expect(held).not.toContain("s3cr3t-value")
    expect(held).not.toContain("clientSecret")
  })
})
