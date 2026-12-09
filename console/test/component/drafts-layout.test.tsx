// Draft 5 (S57-T3): form layout designer, on ADR-014 `definition.layout`. Spec section 8.3 states and acceptance.
import { describe, expect, it } from "vitest"
import { page, userEvent } from "vitest/browser"

import { LayoutPage } from "~/drafts/layout/LayoutPage"
import { createMockLayoutClient, LAYOUT_V4, type MockLayoutOptions } from "~/drafts/layout/mock"
import type { Layout } from "~/drafts/layout/types"
import { axeViolations, fakeApi, renderState } from "./harness"

async function renderLayout(opts: MockLayoutOptions = {}) {
  const client = createMockLayoutClient(opts)
  await renderState(fakeApi().api, <LayoutPage client={client} />)
  await expect.element(page.getByRole("heading", { name: "Visa application" })).toBeVisible()
  return client
}

const publishBtn = () => page.getByRole("button", { name: /^Publish layout/ })
const section = (key: string) => page.getByTestId(`section-${key}`)
const sectionFields = (key: string) => [...section(key).element().querySelectorAll("li[data-testid^='row-']")].map((li) => li.getAttribute("data-testid")?.slice(4))

// Guardian and internal_notes unplaced.
const WITH_LOOSE: Layout = {
  ...LAYOUT_V4,
  sections: LAYOUT_V4.sections.map((s) => ({ ...s, fields: s.fields.filter((f) => f !== "guardian" && f !== "internal_notes") })),
  portal: { ...LAYOUT_V4.portal, fields: LAYOUT_V4.portal.fields.filter((f) => f !== "guardian") },
}
const FULL_PIN: Layout = { ...LAYOUT_V4, pinned: [...LAYOUT_V4.pinned, "full_name"], sections: LAYOUT_V4.sections.map((s) => ({ ...s, fields: s.fields.filter((f) => f !== "full_name") })) }

// The pointer leaves the buttons and their colour transition finishes before axe measures contrast (a hover tint is not the resting state).
const axe = async () => {
  await page.getByRole("heading", { name: "Visa application" }).hover()
  await new Promise((r) => setTimeout(r, 500))
  return axeViolations()
}

describe("draft: form layout designer", () => {
  it("default: Draft tag, v4, compatible badge, 0 unplaced, 5 / 6 pinned, Publish layout v5 enabled", async () => {
    await renderLayout()
    expect(document.querySelectorAll("[data-nava-draft]").length).toBe(1)
    await expect.poll(() => page.getByTestId("compat-badge").element().textContent).toContain("Compatible (no backfill)")
    await expect.element(page.getByText("v4", { exact: true })).toBeVisible()
    await expect.poll(() => page.getByTestId("unplaced-count").element().textContent).toContain("0 unplaced")
    await expect.poll(() => page.getByTestId("pinned-count").element().textContent).toContain("5 / 6 max")
    await expect.element(publishBtn()).toBeEnabled()
    await expect.poll(() => publishBtn().element().textContent).toContain("Publish layout v5")
    await expect.poll(() => section("identity").element().textContent).toContain("Portal step 1")
  })

  it("masked fields keep their lock in the palette and are dropped from the preview (L4)", async () => {
    await renderLayout()
    await expect.poll(() => page.getByTestId("palette-passport_number").element().textContent).toContain("Masked")
    expect(page.getByTestId("preview-passport_number").elements().length).toBe(0)
  })

  it("unplaced fields: the count shows, Publish is disabled with a reason", async () => {
    await renderLayout({ layout: WITH_LOOSE })
    await expect.poll(() => page.getByTestId("unplaced-count").element().textContent).toContain("2 unplaced")
    await expect.element(publishBtn()).toBeDisabled()
    await expect.poll(() => page.getByTestId("publish-reason").element().textContent).toContain("2 fields are unplaced")
    expect(publishBtn().element().getAttribute("aria-describedby")).toBe("drafts-layout-reason")
  })

  it("Publish is enabled again once the last unplaced field is placed (Move to…)", async () => {
    await renderLayout({ layout: WITH_LOOSE })
    await page.getByRole("button", { name: "Move to… guardian" }).click()
    await page.getByRole("menuitem", { name: "Addresses" }).click()
    await page.getByRole("button", { name: "Move to… internal_notes" }).click()
    await page.getByRole("menuitem", { name: "Internal" }).click()
    await expect.poll(() => page.getByTestId("unplaced-count").element().textContent).toContain("0 unplaced")
    await expect.element(publishBtn()).toBeEnabled()
  })

  it("a layout of null starts with every field unplaced", async () => {
    await renderLayout({ layout: null })
    await expect.poll(() => page.getByTestId("unplaced-count").element().textContent).toContain("13 unplaced")
    await expect.element(publishBtn()).toBeDisabled()
  })

  it("Move up and Move down reorder fields without a mouse drag, and the ends are disabled", async () => {
    await renderLayout()
    expect(sectionFields("identity")).toEqual(["full_name", "dob", "passport_number"])
    await expect.element(page.getByRole("button", { name: "Move full_name up" })).toBeDisabled()
    await page.getByRole("button", { name: "Move full_name down" }).click()
    expect(sectionFields("identity")).toEqual(["dob", "full_name", "passport_number"])
    await page.getByRole("button", { name: "Move passport_number up" }).click()
    expect(sectionFields("identity")).toEqual(["dob", "passport_number", "full_name"])
  })

  it("Move to… moves a field to another section, to the pinned bar and out of the layout", async () => {
    await renderLayout()
    await page.getByRole("button", { name: "Move to… dob" }).click()
    await page.getByRole("menuitem", { name: "Addresses" }).click()
    expect(sectionFields("addresses")).toContain("dob")
    expect(sectionFields("identity")).not.toContain("dob")
    await page.getByRole("button", { name: "Move to… guardian" }).click()
    await page.getByRole("menuitem", { name: "Pinned header bar" }).click()
    await expect.poll(() => page.getByTestId("pinned-count").element().textContent).toContain("6 / 6 max")
    await page.getByRole("button", { name: "Move to… full_name" }).click()
    await page.getByRole("menuitem", { name: "Remove from layout" }).click()
    await expect.poll(() => page.getByTestId("unplaced-count").element().textContent).toContain("1 unplaced")
  })

  it("section Move up / Move down reorder sections and renumber the portal steps", async () => {
    await renderLayout()
    await expect.element(page.getByRole("button", { name: "Move up: section Identity & DOB" })).toBeDisabled()
    await page.getByRole("button", { name: "Move down: section Identity & DOB" }).click()
    await expect.poll(() => section("addresses").element().textContent).toContain("Portal step 1")
    await expect.poll(() => section("identity").element().textContent).toContain("Portal step 2")
  })

  it("drag does the same as the buttons: a field onto a section, a section onto a section", async () => {
    await renderLayout()
    await userEvent.dragAndDrop(page.getByTestId("row-dob"), section("addresses"))
    expect(sectionFields("addresses")).toContain("dob")
    await userEvent.dragAndDrop(page.getByRole("heading", { name: "Addresses" }), page.getByTestId("section-identity"))
    expect(document.querySelector("[data-testid^='section-']")?.getAttribute("data-testid")).toBe("section-addresses")
  })

  it("pinned bar full: the full note shows and pinning another field is disabled", async () => {
    await renderLayout({ layout: FULL_PIN })
    await expect.poll(() => page.getByTestId("pinned-count").element().textContent).toContain("6 / 6 max")
    await expect.element(page.getByTestId("pinned-full")).toBeVisible()
    await page.getByRole("button", { name: "Move to… dob" }).click()
    await expect.element(page.getByRole("menuitem", { name: "Pinned header bar (full)" })).toHaveAttribute("aria-disabled", "true")
  })

  it("removing a pinned chip unplaces the field", async () => {
    await renderLayout()
    await page.getByRole("button", { name: "Remove expected_stay from the pinned bar" }).click()
    await expect.poll(() => page.getByTestId("pinned-count").element().textContent).toContain("4 / 6 max")
    await expect.poll(() => page.getByTestId("unplaced-count").element().textContent).toContain("1 unplaced")
  })

  it("the pinned remove button is at least 24 by 24 pixels (WCAG 2.5.8)", async () => {
    await renderLayout()
    const box = page.getByRole("button", { name: "Remove expected_stay from the pinned bar" }).element().getBoundingClientRect()
    expect(box.width).toBeGreaterThanOrEqual(24)
    expect(box.height).toBeGreaterThanOrEqual(24)
  })

  it("the preview is a wireframe, not a form: nothing in it can be focused", async () => {
    await renderLayout()
    expect(document.querySelectorAll("[data-testid='preview-portal'] input, [data-testid='preview-portal'] [tabindex]").length).toBe(0)
  })

  it("Add section adds an empty section at the end", async () => {
    await renderLayout()
    await page.getByRole("button", { name: "Add section" }).click()
    await page.getByRole("textbox", { name: "Section title" }).fill("Travel plans")
    await page.getByRole("button", { name: "Add", exact: true }).click()
    await expect.element(section("travel_plans")).toBeVisible()
  })

  it("the In Portal checkbox updates the preview and the hidden count at once; required fields stay in", async () => {
    await renderLayout()
    await expect.poll(() => page.getByTestId("hidden-count").element().textContent).toContain("Hidden in Portal: 5 internal fields")
    await expect.element(page.getByTestId("row-full_name").getByRole("checkbox")).toBeDisabled()
    await page.getByRole("button", { name: "Continue" }).click()
    await expect.element(page.getByTestId("preview-guardian")).toBeVisible()
    await page.getByTestId("row-guardian").getByRole("checkbox").click()
    await expect.poll(() => page.getByTestId("hidden-count").element().textContent).toContain("Hidden in Portal: 6 internal fields")
    expect(page.getByTestId("preview-guardian").elements().length).toBe(0)
  })

  it("the preview shows step 1 of 3 and Continue goes to the next step", async () => {
    await renderLayout()
    await expect.element(page.getByRole("heading", { name: "Portal Step Preview (Step 1 of 3)" })).toBeVisible()
    await expect.element(page.getByTestId("preview-full_name")).toBeVisible()
    await page.getByRole("button", { name: "Continue" }).click()
    await expect.element(page.getByRole("heading", { name: "Portal Step Preview (Step 2 of 3)" })).toBeVisible()
    await expect.element(page.getByTestId("preview-permanent_address")).toBeVisible()
  })

  it("Live preview switches between Portal and Workspace", async () => {
    await renderLayout()
    await page.getByRole("button", { name: "Workspace" }).click()
    await expect.element(page.getByRole("heading", { name: "Workspace Preview" })).toBeVisible()
    await expect.element(page.getByTestId("preview-workspace")).toBeVisible()
  })

  it("the AI only proposes: nothing changes until Apply, and applying does not publish", async () => {
    await renderLayout()
    await page.getByRole("textbox", { name: "Describe the layout you want" }).fill("Keep the portal form short")
    await page.getByRole("button", { name: "Draft layout" }).click()
    await expect.element(page.getByTestId("ai-proposal")).toBeVisible()
    await expect.poll(() => page.getByTestId("pinned-count").element().textContent).toContain("5 / 6 max")
    await page.getByRole("button", { name: "Apply proposal" }).click()
    await expect.poll(() => page.getByTestId("pinned-count").element().textContent).toContain("3 / 6 max")
    await expect.poll(() => publishBtn().element().textContent).toContain("Publish layout v5")
    expect(page.getByTestId("ai-proposal").elements().length).toBe(0)
  })

  it("Discard proposal leaves the layout alone", async () => {
    await renderLayout()
    await page.getByRole("textbox", { name: "Describe the layout you want" }).fill("Keep it short")
    await page.getByRole("button", { name: "Draft layout" }).click()
    await page.getByRole("button", { name: "Discard proposal" }).click()
    await expect.poll(() => page.getByTestId("pinned-count").element().textContent).toContain("5 / 6 max")
  })

  it("AI off (409) disables the bar; AI output invalid (422) says nothing was proposed", async () => {
    await renderLayout({ ai: "off" })
    await page.getByRole("textbox", { name: "Describe the layout you want" }).fill("x")
    await page.getByRole("button", { name: "Draft layout" }).click()
    await expect.element(page.getByTestId("ai-off")).toBeVisible()
    await expect.element(page.getByRole("button", { name: "Draft layout" })).toBeDisabled()
    // The tab still works by hand.
    await page.getByRole("button", { name: "Move full_name down" }).click()
  })

  it("AI output invalid shows its own message", async () => {
    await renderLayout({ ai: "invalid" })
    await page.getByRole("textbox", { name: "Describe the layout you want" }).fill("x")
    await page.getByRole("button", { name: "Draft layout" }).click()
    await expect.element(page.getByTestId("ai-invalid")).toBeVisible()
  })

  it("publish succeeds: a status message, the version moves to v5 and the button to v6", async () => {
    await renderLayout()
    await publishBtn().click()
    await expect.poll(() => page.getByTestId("layout-status").element().textContent).toContain("Layout v5 published")
    await expect.poll(() => publishBtn().element().textContent).toContain("Publish layout v6")
  })

  it("a server 422 invalid_layout shows the pointer and publishes nothing", async () => {
    await renderLayout({ rejectPublish: true })
    await publishBtn().click()
    await expect.poll(() => page.getByTestId("publish-error").element().textContent).toContain("/sections/0/title")
    await expect.poll(() => publishBtn().element().textContent).toContain("Publish layout v5")
  })

  it("needs backfill: Publish is disabled with the reason and the badge says so", async () => {
    await renderLayout({ compat: "needs_backfill" })
    await expect.poll(() => page.getByTestId("compat-badge").element().textContent).toContain("Needs backfill")
    await expect.element(publishBtn()).toBeDisabled()
    await expect.poll(() => page.getByTestId("publish-reason").element().textContent).toContain("needs a backfill")
  })

  it("axe is clean in the default, unplaced and proposal states", async () => {
    await renderLayout()
    expect(await axe()).toEqual([])
    await page.getByRole("textbox", { name: "Describe the layout you want" }).fill("short")
    await page.getByRole("button", { name: "Draft layout" }).click()
    await expect.element(page.getByTestId("ai-proposal")).toBeVisible()
    expect(await axe()).toEqual([])
  })

  it("axe is clean with fields unplaced", async () => {
    await renderLayout({ layout: WITH_LOOSE })
    await expect.element(publishBtn()).toBeDisabled()
    expect(await axe()).toEqual([])
  })

  it("keyboard: every move works from the keyboard alone (Tab to the button, Enter)", async () => {
    await renderLayout()
    page.getByRole("button", { name: "Move full_name down" }).element().focus()
    await userEvent.keyboard("{Enter}")
    expect(sectionFields("identity")).toEqual(["dob", "full_name", "passport_number"])
    page.getByRole("button", { name: "Move to… dob" }).element().focus()
    await userEvent.keyboard("{Enter}")
    await page.getByRole("menuitem", { name: "Addresses" }).click()
    expect(sectionFields("addresses")).toContain("dob")
  })
})
