/* eslint-disable no-restricted-syntax -- tenant colour values are the data under test, not styling. */
// S52 (TICK-1411): the Portal theme screen and the portal applying the theme after sign-in.
import { NavaProblem, VersionConflict, type TenantTheme } from "@nava/sdk"
import axe from "axe-core"
import { afterEach, describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { axeViolations, fakeApi, renderApp, type FakeOver } from "./harness"

const ADMIN: FakeOver = { me: { group_paths: [{ id: "g0", path: "admins" }] } }
/** A substring match: the alerts hold more than one sentence. */
const has = (s: string) => new RegExp(s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&"))

function themeApi(opts: { theme?: TenantTheme; put?: Array<Error | "ok">; get?: Array<Error> } = {}, over: FakeOver = ADMIN) {
  const fake = fakeApi(over)
  let theme: TenantTheme = opts.theme ?? { light: {} }
  let n = 0
  const puts: Array<{ theme: TenantTheme; etag: string; key: string | undefined }> = []
  const gets = { count: 0 }
  fake.api.tenantSettings.getTheme = async () => {
    gets.count++
    const fail = opts.get?.shift()
    if (fail) throw fail
    return { ...structuredClone(theme), etag: `"t${n}"` }
  }
  fake.api.tenantSettings.setTheme = async (body, o) => {
    puts.push({ theme: structuredClone(body) as TenantTheme, etag: o.etag, key: o.idempotencyKey })
    const next = opts.put?.shift()
    if (next instanceof Error) throw next
    theme = body as TenantTheme
    n++
    return { ...structuredClone(theme), etag: `"t${n}"` }
  }
  return { ...fake, puts, gets, change: (t: TenantTheme) => void ((theme = t), n++) }
}

const field = (token: string) => page.getByRole("textbox", { name: token, exact: true })
const save = () => page.getByRole("button", { name: "Save theme" })
const preview = () => document.querySelector("[data-theme-preview]")!
const previewVar = (name: string) => getComputedStyle(preview()).getPropertyValue(name).trim()
const rootVar = (name: string) => getComputedStyle(document.documentElement).getPropertyValue(name).trim()

afterEach(() => document.documentElement.removeAttribute("data-nava-theme"))

describe("Portal theme screen", () => {
  it("is a 403 for someone who is not a tenant admin, and reads no theme", async () => {
    const t = themeApi({}, {})
    await renderApp(t.api, "/admin/theme")
    await expect.element(page.getByTestId("state-forbidden")).toBeVisible()
    expect(t.gets.count).toBe(0)
  })

  it("shows the allow-listed tokens on the defaults, with all pairs passing and no axe violations", async () => {
    await renderApp(themeApi().api, "/admin/theme")
    await expect.element(field("color-accent")).toHaveValue("#1f5fbf")
    for (const token of ["color-accent-hover", "color-on-accent", "color-border", "color-focus", "radius-sm", "radius-lg"]) await expect.element(field(token)).toBeVisible()
    await expect.element(page.getByRole("combobox", { name: "font-family-sans" })).toHaveValue("inter")
    await expect.element(page.getByText("All 15 contrast pairs pass (WCAG 2.2 AA)")).toBeVisible()
    await expect.element(page.getByRole("link", { name: "Portal theme" })).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("previews an edit, names a failing pair with its ratio and disables Save", async () => {
    await renderApp(themeApi().api, "/admin/theme")
    await userEvent.fill(field("color-accent"), "#ffd400")
    await expect.poll(() => previewVar("--nava-color-accent")).toBe("#ffd400")
    await expect.element(page.getByRole("alert")).toMatchTextContent(has("on-accent/accent — 1.43:1 (needs 4.5:1)"))
    await expect.element(field("color-accent")).toHaveAttribute("aria-invalid", "true")
    await expect.element(save()).toBeDisabled()
    // Only the preview is themed: the admin console keeps its own colours.
    expect(rootVar("--nava-color-accent")).toBe("#1f5fbf")
    // The preview shows the unreadable colours being warned about, so axe checks everything but that picture.
    const found = await axe.run({ include: [document.body], exclude: ["[data-theme-preview]"] })
    expect(found.violations.filter((v) => v.impact === "serious" || v.impact === "critical").map((v) => v.id)).toEqual([])
    await page.getByRole("button", { name: "Reset color-accent", exact: true }).click()
    await expect.element(save()).toBeEnabled()
  })

  it("blocks button text that is unreadable on hover, and shows it under the hover colour (ADR-007-E2)", async () => {
    await renderApp(themeApi().api, "/admin/theme")
    await userEvent.fill(field("color-accent"), "#ffd400")
    await userEvent.fill(field("color-on-accent"), "#000000")
    await expect.element(page.getByRole("alert")).toMatchTextContent(has("on-accent/accent-hover — 2.38:1 (needs 4.5:1)"))
    await expect.element(field("color-accent-hover")).toHaveAttribute("aria-invalid", "true")
    await expect.element(field("color-accent-hover")).toHaveAccessibleDescription("Fails 4.5:1 on on-accent")
    await expect.element(save()).toBeDisabled()
    await userEvent.fill(field("color-accent-hover"), "#e6bf00")
    await expect.element(save()).toBeEnabled()
  })

  it("refuses a value outside the grammar: it is named, never previewed, and cannot be saved", async () => {
    await renderApp(themeApi().api, "/admin/theme")
    await userEvent.fill(field("color-bg"), "url(http://evil.test/x)")
    await expect.element(field("color-bg")).toHaveAttribute("aria-invalid", "true")
    await expect.element(page.getByText("Use plain ASCII without (, \\, ;, {, }, @, or /*.")).toBeVisible()
    expect(previewVar("--nava-color-bg")).toBe("#f8f9fb")
    await expect.element(save()).toBeDisabled()
  })

  it("checks the dark values too, and names the mode from the light tab", async () => {
    await renderApp(themeApi({ theme: { light: {}, dark: { "color-text": "#000000" } } }).api, "/admin/theme")
    await expect.element(page.getByRole("alert")).toMatchTextContent(has("Dark: text/surface"))
    await expect.element(save()).toBeDisabled()
    await page.getByRole("tab", { name: /^Dark/ }).click()
    await expect.element(field("color-text")).toHaveValue("#000000")
    await expect.element(field("color-bg")).toHaveValue("#0f1114")
    await expect.poll(() => previewVar("--nava-color-surface")).toBe("#171a1f")
    await expect.element(page.getByText("Live preview (Dark mode)")).toBeVisible()
  })

  it("saves the changed tokens with If-Match and an Idempotency-Key, then waits for the next edit", async () => {
    const t = themeApi()
    await renderApp(t.api, "/admin/theme")
    await userEvent.fill(field("color-accent"), "#0F766E")
    await userEvent.fill(field("radius-md"), "8px")
    await userEvent.selectOptions(page.getByRole("combobox", { name: "font-family-sans" }), "system-sans")
    await save().click()
    await expect.element(page.getByText("Theme saved. Signed-in users now see this brand in the hosted portal.")).toBeVisible()
    expect(t.puts).toEqual([{ theme: { light: { "color-accent": "#0F766E", "radius-md": "8px", "font-family-sans": "system-sans" } }, etag: '"t0"', key: expect.stringMatching(/^[0-9a-f-]{36}$/) }])
    await expect.element(page.getByRole("link", { name: "Open portal →" })).toBeVisible()
    await expect.element(save()).toBeDisabled()
    await userEvent.fill(field("radius-sm"), "2px")
    await save().click()
    await expect.poll(() => t.puts.length).toBe(2)
    expect(t.puts[1]!.etag).toBe('"t1"')
    expect(t.puts[1]!.key).not.toBe(t.puts[0]!.key)
  })

  it("shows a server theme_invalid against the field", async () => {
    const refusal = new NavaProblem({ status: 422, code: "theme_invalid", title: "Invalid theme", detail: "", fields: [{ pointer: "/light/radius-md", rule: "range", reason: "range", token: "radius-md", mode: "light" }] })
    await renderApp(themeApi({ put: [refusal] }).api, "/admin/theme")
    await save().click()
    await expect.element(page.getByRole("alert")).toMatchTextContent(has("Theme was not saved (theme_invalid). Fix the marked field and save again."))
    await expect.element(page.getByText("Server refused (range): radius-md must be 0 to 32px or 0 to 2rem.")).toBeVisible()
    await expect.element(field("radius-md")).toHaveAttribute("aria-invalid", "true")
    await expect.element(save()).toBeEnabled()
  })

  it("shows a server theme_contrast with mode, pair and ratio, on that mode's tab", async () => {
    const refusal = new NavaProblem({ status: 422, code: "theme_contrast", title: "low", detail: "", fields: [{ pointer: "/dark", rule: "contrast", mode: "dark", pair: "text/surface", ratio: 2.1, required: 4.5 }] })
    await renderApp(themeApi({ put: [refusal] }).api, "/admin/theme")
    await save().click()
    await expect.element(page.getByRole("alert")).toMatchTextContent(has("Theme was not saved (theme_contrast). Fix dark text/surface (2.1:1, needs 4.5:1)."))
    await expect.element(page.getByRole("tab", { name: /^Dark/ })).toHaveAttribute("aria-selected", "true")
    await expect.element(field("color-text")).toHaveAttribute("aria-invalid", "true")
  })

  it("re-reads after a 412 and says the theme changed elsewhere", async () => {
    const t = themeApi({ put: [new VersionConflict({ status: 412, code: "version_conflict", title: "stale", detail: "" })] })
    await renderApp(t.api, "/admin/theme")
    await userEvent.fill(field("radius-md"), "8px")
    t.change({ light: { "radius-md": "4px" } })
    await save().click()
    await expect.element(page.getByRole("alert")).toMatchTextContent(has("Someone else saved this theme first. Reloaded the latest saved values, replacing your unsaved edits. Re-enter your changes and save again if you still want them."))
    await expect.element(field("radius-md")).toHaveValue("4px")
    await save().click()
    await expect.element(page.getByText("Theme saved. Signed-in users now see this brand in the hosted portal.")).toBeVisible()
    expect(t.puts[1]!.etag).toBe('"t1"')
  })

  it("works by keyboard: arrows change the mode, Enter saves", async () => {
    const t = themeApi()
    await renderApp(t.api, "/admin/theme")
    await expect.element(field("color-accent")).toBeVisible()
    ;(page.getByRole("tab", { name: "Light" }).element() as HTMLElement).focus()
    await userEvent.keyboard("{ArrowRight}{Enter}")
    await expect.element(page.getByRole("tab", { name: "Dark" })).toHaveAttribute("aria-selected", "true")
    ;(field("radius-md").element() as HTMLElement).focus()
    await userEvent.keyboard("{Control>}a{/Control}8px{Enter}")
    await expect.poll(() => t.puts.length).toBe(1)
    expect(t.puts[0]!.theme).toEqual({ light: {}, dark: { "radius-md": "8px" } })
  })

  it("keeps the edit and the key when the save fails on the server", async () => {
    const t = themeApi({ put: [new NavaProblem({ status: 503, code: "unavailable", title: "down", detail: "" })] })
    await renderApp(t.api, "/admin/theme")
    await userEvent.fill(field("radius-md"), "8px")
    await save().click()
    await expect.element(page.getByRole("alert")).toMatchTextContent(has("We couldn't save the theme. Try again."))
    await save().click()
    await expect.poll(() => t.puts.length).toBe(2)
    expect(t.puts[1]!.key).toBe(t.puts[0]!.key)
  })

  it("locks the form while a save is pending, so nothing typed then can be lost", async () => {
    const t = themeApi()
    let answer = () => {}
    const stored = t.api.tenantSettings.setTheme
    t.api.tenantSettings.setTheme = async (body, o) => {
      await new Promise<void>((resolve) => void (answer = resolve))
      return stored(body, o)
    }
    await renderApp(t.api, "/admin/theme")
    await userEvent.fill(field("radius-md"), "8px")
    await save().click()
    const locked = () => [
      field("color-accent"),
      field("radius-md"),
      page.getByLabelText("color-accent colour picker"),
      page.getByRole("combobox", { name: "font-family-sans" }),
      page.getByRole("button", { name: "Reset color-accent", exact: true }),
      page.getByRole("button", { name: "Reset unsaved" }),
      save(),
    ]
    for (const control of locked()) await expect.element(control).toBeDisabled()
    answer()
    await expect.element(page.getByText("Theme saved. Signed-in users now see this brand in the hosted portal.")).toBeVisible()
    for (const control of locked().slice(0, -1)) await expect.element(control).toBeEnabled()
  })

  it("says why Save is off for an invalid value on the other tab, and names the mode and token", async () => {
    await renderApp(themeApi().api, "/admin/theme")
    await page.getByRole("tab", { name: "Dark" }).click()
    await userEvent.fill(field("radius-sm"), "4")
    await userEvent.fill(field("radius-md"), "99px")
    await page.getByRole("tab", { name: "Light" }).click()
    const alert = page.getByRole("alert")
    await expect.element(alert).toMatchTextContent(has("Fix 2 invalid values before saving"))
    await expect.element(alert).toMatchTextContent(has("Dark: radius-sm — Use px or rem."))
    // The range reason already starts with the token.
    await expect.element(alert).toMatchTextContent(has("Dark: radius-md must be 0 to 32px or 0 to 2rem."))
    expect(alert.element().textContent).not.toContain("radius-md — radius-md")
    expect(alert.element().textContent).not.toContain("contrast")
    await expect.element(save()).toBeDisabled()
    await expect.element(save()).toHaveAccessibleDescription("Save disabled until all values are valid and contrast pairs pass.")
    expect(await axeViolations()).toEqual([])
  })

  it("keeps the contrast wording for contrast failures, and lists both kinds under their own headings", async () => {
    await renderApp(themeApi().api, "/admin/theme")
    await userEvent.fill(field("color-accent"), "#ffd400")
    await expect.element(save()).toHaveAccessibleDescription("Save disabled until all pairs pass.")
    await userEvent.fill(field("radius-sm"), "4")
    await expect.element(save()).toHaveAccessibleDescription("Save disabled until all values are valid and contrast pairs pass.")
    await expect.element(page.getByRole("alert")).toMatchTextContent(has("Fix 1 invalid value before saving"))
    await expect.element(page.getByRole("alert")).toMatchTextContent(has("Fix 1 contrast failure before saving"))
  })

  it("leaves no dangling colon for a server reason it does not know", async () => {
    const refusal = new NavaProblem({ status: 422, code: "theme_invalid", title: "Invalid theme", detail: "", fields: [{ pointer: "/light/radius-md", rule: "type", reason: "type", token: "radius-md", mode: "light" }] })
    await renderApp(themeApi({ put: [refusal] }).api, "/admin/theme")
    await save().click()
    await expect.element(page.getByText("Server refused (type)", { exact: true })).toBeVisible()
  })

  it("shows the load error and retries", async () => {
    await renderApp(themeApi({ get: [new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" })] }).api, "/admin/theme")
    await expect.element(page.getByText("We couldn't load the portal theme. Try again.")).toBeVisible()
    await page.getByRole("button", { name: "Try again" }).click()
    await expect.element(field("color-accent")).toBeVisible()
  })
})

describe("portal theme", () => {
  const theme: TenantTheme = { light: { "color-accent": "#0f766e", "radius-md": "8px", "color-bg": "red;}" }, dark: { "color-accent": "#2dd4bf" } }

  it("applies the tenant's values on the portal, per mode, dropping any that fail the grammar", async () => {
    await renderApp(themeApi({ theme }, {}).api, "/portal")
    await expect.poll(() => rootVar("--nava-color-accent")).toBe("#0f766e")
    expect(rootVar("--nava-radius-md")).toBe("8px")
    expect(rootVar("--nava-color-bg")).toBe("#f8f9fb")
    document.documentElement.setAttribute("data-nava-theme", "dark")
    await expect.poll(() => rootVar("--nava-color-accent")).toBe("#2dd4bf")
    // Light values never fill dark.
    expect(rootVar("--nava-radius-md")).toBe("6px")
  })

  it("leaves the dark defaults when the tenant set no dark values", async () => {
    document.documentElement.setAttribute("data-nava-theme", "dark")
    const t = themeApi({ theme: { light: { "color-accent": "#0f766e" } } }, {})
    await renderApp(t.api, "/portal")
    await expect.poll(() => t.gets.count).toBe(1)
    expect(rootVar("--nava-color-accent")).toBe("#5b8def")
  })

  it("puts each mode's values on its own rule, never on a plain :root", async () => {
    await renderApp(themeApi({ theme }, {}).api, "/portal")
    await expect.poll(() => rootVar("--nava-color-accent")).toBe("#0f766e")
    const selectors = document.adoptedStyleSheets.flatMap((s) => [...s.cssRules].map((r) => (r as CSSStyleRule).selectorText))
    expect(selectors).toContain(':root:not([data-nava-theme="dark"])')
    expect(selectors).toContain(':root[data-nava-theme="dark"]')
    expect(selectors).not.toContain(":root")
  })

  it("is removed on leaving the portal", async () => {
    await renderApp(themeApi({ theme }).api, "/portal")
    await expect.poll(() => rootVar("--nava-color-accent")).toBe("#0f766e")
    await page.getByTestId("account-menu").click()
    await page.getByRole("menuitem", { name: "Admin" }).click()
    await expect.element(page.getByRole("link", { name: "Portal theme" })).toBeVisible()
    await expect.poll(() => rootVar("--nava-color-accent")).toBe("#1f5fbf")
  })

  it("is removed when the signed-in app goes away (sign-out)", async () => {
    const screen = await renderApp(themeApi({ theme }, {}).api, "/portal")
    await expect.poll(() => rootVar("--nava-color-accent")).toBe("#0f766e")
    await screen.unmount()
    expect(rootVar("--nava-color-accent")).toBe("#1f5fbf")
  })

  it("keeps the defaults and shows no error when the theme cannot be read", async () => {
    const t = themeApi({ get: [new NavaProblem({ status: 500, code: "internal", title: "x", detail: "" })] }, {})
    await renderApp(t.api, "/portal")
    await expect.element(page.getByTestId("area-portal")).toBeVisible()
    await expect.poll(() => t.gets.count).toBeGreaterThan(0)
    expect(rootVar("--nava-color-accent")).toBe("#1f5fbf")
    expect(page.getByRole("alert").elements()).toHaveLength(0)
  })

  it("is not applied outside the portal", async () => {
    const t = themeApi({ theme })
    await renderApp(t.api, "/admin")
    await expect.element(page.getByRole("link", { name: "Portal theme" })).toBeVisible()
    expect(t.gets.count).toBe(0)
    expect(rootVar("--nava-color-accent")).toBe("#1f5fbf")
  })
})
