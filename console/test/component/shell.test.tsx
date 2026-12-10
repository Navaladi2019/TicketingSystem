import { describe, expect, it, vi } from "vitest"
import { page } from "vitest/browser"

import { axeViolations, fakeApi, ME, renderApp, REQUESTER_TYPE } from "./harness"

const auth = vi.hoisted(() => ({ signOut: vi.fn(), switchTenant: vi.fn(), expireSession: vi.fn(), signIn: vi.fn() }))
vi.mock("~/auth/session", async (orig) => ({ ...(await orig<typeof import("~/auth/session")>()), ...auth }))

async function openMenu() {
  await page.getByTestId("account-menu").click()
}

describe("the shell", () => {
  it("shows the brand and area in the top bar, the name in the menu, the tenant and role in the sidebar", async () => {
    const { api } = fakeApi()
    await renderApp(api)
    await expect.element(page.getByTestId("account-menu")).toBeVisible()
    expect(document.querySelector('[data-testid="account-menu"]')!.textContent).toContain("AL")
    await expect.element(page.getByTestId("tenant-name")).toHaveTextContent("Acme Corp · Fulfiller")
    await openMenu()
    await expect.element(page.getByTestId("user-name")).toHaveTextContent("Ada Lovelace")
  })

  it("does not put a permanent time-zone line in the header", async () => {
    const { api } = fakeApi({ timeZone: "Europe/Berlin" })
    await renderApp(api)
    await expect.element(page.getByTestId("account-menu")).toBeVisible()
    expect(document.body.textContent).not.toContain("Times are shown")
  })

  it("shows no tenant label when tenant_display_name is null: never the id, alias or an email", async () => {
    const { api } = fakeApi({ me: { tenant_display_name: null } })
    await renderApp(api)
    await expect.element(page.getByTestId("account-menu")).toBeVisible()
    expect(document.querySelector('[data-testid="tenant-name"]')).toBeNull()
    expect(document.body.textContent).not.toContain(ME.tenant_id)
    expect(document.body.textContent).not.toContain(ME.idp_alias)
  })

  it("with no tenant display name the requester's sidebar still shows the role and a My requests link (TICK-1469)", async () => {
    const { api } = fakeApi({ me: { tenant_display_name: null, group_paths: [{ id: "g2", path: "/requesters" }] }, types: [REQUESTER_TYPE] })
    await renderApp(api)
    await expect.element(page.getByTestId("role-name")).toHaveTextContent("Requester")
    await expect.element(page.getByRole("link", { name: "My requests" })).toBeVisible()
    expect(document.body.textContent).not.toContain(ME.tenant_id)
    expect(document.body.textContent).not.toContain(ME.idp_alias)
  })

  it("with a tenant display name the sidebar shows tenant and role, and the My requests link", async () => {
    const { api } = fakeApi({ me: { group_paths: [{ id: "g2", path: "/requesters" }] }, types: [REQUESTER_TYPE] })
    await renderApp(api)
    await expect.element(page.getByTestId("tenant-name")).toHaveTextContent("Acme Corp · Requester")
    await expect.element(page.getByRole("link", { name: "My requests" })).toBeVisible()
  })

  it("shows no tenant label before TICK-1393: the field is absent", async () => {
    const { api } = fakeApi({ me: { tenant_display_name: undefined } })
    await renderApp(api)
    await expect.element(page.getByTestId("account-menu")).toBeVisible()
    expect(document.querySelector('[data-testid="tenant-name"]')).toBeNull()
  })

  it("renders a display name that holds markup as text, never as elements", async () => {
    const evil = '<img src=x onerror="window.__pwned=1"><script>window.__pwned=2</script>'
    const { api } = fakeApi({ me: { display_name: evil, tenant_display_name: "<b>Acme</b>" } })
    await renderApp(api)
    await openMenu()
    await expect.element(page.getByTestId("user-name")).toHaveTextContent(evil)
    await expect.element(page.getByTestId("tenant-name")).toHaveTextContent("<b>Acme</b> · Fulfiller")
    expect(document.querySelector('[data-testid="user-name"] img, [data-testid="user-name"] script')).toBeNull()
    expect(document.querySelector('[data-testid="tenant-name"] b')).toBeNull()
    expect((window as unknown as { __pwned?: number }).__pwned).toBeUndefined()
  })

  it("never uses the display name as an identity: not in an attribute, a link or an id", async () => {
    const { api } = fakeApi({ me: { display_name: "Zed Unique" } })
    await renderApp(api)
    await openMenu()
    await expect.element(page.getByTestId("user-name")).toHaveTextContent("Zed Unique")
    // aria-label is the control's accessible name, a label like the visible text; anything else would be identity.
    const attrs = [...document.querySelectorAll("*")].flatMap((e) => [...e.attributes].filter((a) => a.name !== "aria-label").map((a) => a.value))
    expect(attrs.filter((v) => v.includes("Zed Unique"))).toEqual([])
  })

  it("falls back to User + short id for a null display name", async () => {
    const { api } = fakeApi({ me: { display_name: null } })
    await renderApp(api)
    await openMenu()
    await expect.element(page.getByTestId("user-name")).toHaveTextContent("User 0b9f1c2e")
  })

  it("a requester has no area switcher; the avatar menu lists only what they can open", async () => {
    const { api } = fakeApi({ me: { group_paths: [] }, types: [REQUESTER_TYPE] })
    await renderApp(api)
    await openMenu()
    await expect.element(page.getByRole("menuitem", { name: "Sign out" })).toBeVisible()
    expect(document.querySelector('[role="menuitem"][href="/workspace"]')).toBeNull()
    expect(document.querySelector('[role="menuitem"][href="/admin"]')).toBeNull()
  })

  it("the avatar menu switches between all three areas for an admin in a group", async () => {
    const { api } = fakeApi({ me: { group_paths: [{ id: "a", path: "admins" }, { id: "b", path: "service-desk" }] } })
    await renderApp(api)
    await openMenu()
    await expect.element(page.getByRole("menuitem", { name: "Portal" })).toBeVisible()
    await expect.element(page.getByRole("menuitem", { name: "Workspace" })).toBeVisible()
    await expect.element(page.getByRole("menuitem", { name: "Admin" })).toBeVisible()
  })

  it("shows the area name next to the product mark", async () => {
    const { api } = fakeApi()
    await renderApp(api, "/workspace")
    await expect.element(page.getByTestId("account-menu")).toBeVisible()
    const bar = document.querySelector("header")!.textContent ?? ""
    expect(bar).toContain("Nava")
    expect(bar).toContain("Workspace")
  })

  it("renders the area's navSections slot in the sidebar", async () => {
    const { api } = fakeApi()
    const { QueryClient } = await import("@tanstack/react-query")
    const { createMemoryHistory, RouterProvider } = await import("@tanstack/react-router")
    const { createAppRouter } = await import("~/routes/router")
    const { Providers } = await import("./harness")
    const { render } = await import("vitest-browser-react")
    const router = createAppRouter(new QueryClient(), createMemoryHistory({ initialEntries: ["/workspace"] }), { workspace: <p>Queues slot</p> })
    await render(
      <Providers api={api}>
        <RouterProvider router={router} />
      </Providers>,
    )
    await expect.element(page.getByText("Queues slot")).toBeVisible()
  })

  it("a 403 on /me shows the no-access sign-in card with a way to another account", async () => {
    const { NavaProblem } = await import("@nava/sdk")
    const { api } = fakeApi({ me: new NavaProblem({ status: 403, code: "forbidden", title: "forbidden", detail: "" }) })
    await renderApp(api)
    await expect.element(page.getByText("This account has no access here.")).toBeVisible()
    await expect.element(page.getByText("Ask your IT team to add you, or sign in as someone else.")).toBeVisible()
    await page.getByRole("button", { name: "Sign in with another account" }).click()
    expect(auth.switchTenant).toHaveBeenCalled()
    expect(await axeViolations()).toEqual([])
  })

  it("opening an area the caller lacks shows the 403 state", async () => {
    const { api } = fakeApi({ me: { group_paths: [] }, types: [REQUESTER_TYPE] })
    await renderApp(api, "/admin")
    await expect.element(page.getByTestId("state-forbidden")).toBeVisible()
  })

  it("the admin 403 uses the design copy, names the tenant and offers a way out", async () => {
    const { api } = fakeApi({ me: { group_paths: [{ id: "b", path: "service-desk" }] } })
    await renderApp(api, "/admin")
    await expect.element(page.getByText("You don't have access to the admin console")).toBeVisible()
    await expect.element(page.getByText("Ask an admin of Acme Corp to add you.", { exact: false })).toBeVisible()
    await expect.element(page.getByRole("link", { name: "Go to Portal" })).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("the admin 403 names no tenant when there is no display name", async () => {
    const { api } = fakeApi({ me: { group_paths: [], tenant_display_name: null } })
    await renderApp(api, "/admin")
    await expect.element(page.getByText("Ask a tenant admin to add you.", { exact: false })).toBeVisible()
    expect(document.body.textContent).not.toContain(ME.idp_alias)
  })

  it("an unknown path shows the reference 404", async () => {
    const { api } = fakeApi()
    await renderApp(api, "/nope")
    await expect.element(page.getByTestId("state-not-found")).toBeVisible()
  })

  it("signs out and switches tenant from the account menu", async () => {
    const { api } = fakeApi()
    await renderApp(api)
    await page.getByRole("button", { name: /account menu/ }).click()
    await page.getByRole("menuitem", { name: "Switch tenant" }).click()
    expect(auth.switchTenant).toHaveBeenCalled()
    await page.getByRole("button", { name: /account menu/ }).click()
    await page.getByRole("menuitem", { name: "Sign out" }).click()
    expect(auth.signOut).toHaveBeenCalled()
  })

  it("passes axe on the signed-in shell", async () => {
    const { api } = fakeApi()
    await renderApp(api)
    await expect.element(page.getByTestId("account-menu")).toBeVisible()
    expect(await axeViolations()).toEqual([])
  })

  it("shows the server error state with retry when /me fails", async () => {
    const { NavaProblem } = await import("@nava/sdk")
    const { api } = fakeApi({ me: new NavaProblem({ status: 500, code: "internal", title: "boom", detail: "" }) })
    await renderApp(api)
    await expect.element(page.getByTestId("state-server-error")).toBeVisible()
  })
})

describe("the role label (S46 acceptance carry-over)", () => {
  const requesterGroups = [{ id: "g1", path: "/ou/EMEA" }, { id: "g2", path: "/requesters" }]
  it("requester-emea, in groups but holding no internal, sees Requester and no Workspace", async () => {
    const { api } = fakeApi({ me: { group_paths: requesterGroups }, types: [REQUESTER_TYPE] })
    await renderApp(api)
    await expect.element(page.getByTestId("tenant-name")).toHaveTextContent("Acme Corp · Requester")
    await openMenu()
    await expect.element(page.getByRole("menuitem", { name: "Sign out" })).toBeVisible()
    expect(document.querySelector('[role="menuitem"][href="/workspace"]')).toBeNull()
  })
  it("alice, who holds internal on a type, sees Fulfiller and the Workspace", async () => {
    const { api } = fakeApi({ me: { group_paths: [{ id: "g3", path: "/t/agents" }] } })
    await renderApp(api)
    await expect.element(page.getByTestId("tenant-name")).toHaveTextContent("Acme Corp · Fulfiller")
    await openMenu()
    await expect.element(page.getByRole("menuitem", { name: "Workspace" })).toBeVisible()
  })
  it("a capabilities read that fails leaves the caller a requester", async () => {
    const { api } = fakeApi({ types: [] })
    await renderApp(api)
    await expect.element(page.getByTestId("tenant-name")).toHaveTextContent("Acme Corp · Requester")
  })
})
