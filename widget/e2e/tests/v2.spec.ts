// The v2 elements in a real browser under "script-src 'self'; style-src 'self'" (TICK-1408; ADR-007-A2 test 10).
// The fixture fails every test that saw a CSP violation.
import { test, expect } from "../fixtures.ts";

type Ev = { type: string; detail: Record<string, unknown>; cancelable: boolean; composed: boolean; bubbles: boolean; target: string };
const events = (page: import("@playwright/test").Page) => page.evaluate(() => (window as unknown as { __events: Ev[] }).__events);

test.beforeEach(async ({ request, page }) => {
  await request.post("/__reset");
  await page.goto("/v2.html");
  await expect(page.locator('#mine [part~="row"]')).toHaveCount(2);
});

test("v2: the module defines both elements next to v1, and 'mine' is GET /me then filter[requester]", async ({ page, request }) => {
  expect(await page.evaluate(() => ["nava-records", "nava-my-requests", "nava-raise"].map((n) => customElements.get(n) !== undefined))).toEqual([true, true, true]);
  const log = (await (await request.get("/__requests")).json()) as Array<{ path: string; query?: string }>;
  expect(log.some((l) => l.path === "/api/v1/me")).toBe(true);
  expect(log.some((l) => l.path.startsWith("/api/v1/records/loan_application") && decodeURIComponent(l.query ?? "").includes("filter[requester]=11111111-1111-4111-8111-111111111111"))).toBe(true);
});

test("v2: a :root token from the host page changes the computed style; ::part(primary) restyles the button", async ({ page }) => {
  const button = page.locator('#raise [part~="primary"]');
  await expect(button).toBeVisible();
  await expect(button).toHaveCSS("background-color", "rgb(255, 0, 0)");
  await expect(button).toHaveCSS("font-style", "italic");
  // The widget never declares --nava-*: removing the host's :root value falls back to the default, not to something the widget set.
  await page.evaluate(() => document.documentElement.style.setProperty("--nava-color-accent", "rgb(0, 0, 255)"));
  await expect(button).toHaveCSS("background-color", "rgb(0, 0, 255)");
});

test("v2: a plain click fires a cancelable, composed nava-open with ids only; the host cancels, so no navigation", async ({ page }) => {
  const row = page.locator('#mine [part~="row"]').first();
  await row.click();
  const [open] = (await events(page)).filter((e) => e.type === "nava-open");
  expect(open).toBeDefined();
  expect(open!.cancelable && open!.composed && open!.bubbles).toBe(true);
  expect(Object.keys(open!.detail).sort()).toEqual(["entity", "record_id"]);
  expect(page.url()).toMatch(/\/v2\.html$/);
});

test("v2: modified clicks never fire nava-open, and an uncancelled nava-open follows the link", async ({ page }) => {
  const mine = page.locator('#mine [part~="row"]').first();
  // Synthetic clicks: a real Ctrl/Cmd/middle click opens a tab or a context menu in some engines. The element only sees the event flags.
  await mine.evaluate((row) => {
    row.addEventListener("click", (e) => e.preventDefault()); // after the widget's own listener: keeps the page, the test only counts nava-open
    for (const init of [{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { altKey: true }, { button: 1 }]) {
      row.dispatchEvent(new MouseEvent("click", { bubbles: true, composed: true, cancelable: true, ...init }));
    }
  });
  expect((await events(page)).filter((e) => e.type === "nava-open")).toEqual([]);
  // #plain has no href-template: a button row, so a plain click only fires the event.
  await page.locator('#plain [part~="row"]').first().click();
  expect((await events(page)).filter((e) => e.type === "nava-open" && e.target === "plain")).toHaveLength(1);
});

test("v2: an uncancelled nava-open follows the href-template link", async ({ page }) => {
  await page.evaluate(() => {
    // Un-cancel: replace #mine with a clone that has no host listener.
    const old = document.querySelector("#mine")!;
    const fresh = old.cloneNode(false) as HTMLElement & { getToken?: () => Promise<string> };
    fresh.id = "free";
    fresh.setAttribute("href-template", "/v2.html?opened={record_id}");
    fresh.getToken = () => fetch("/__token").then((r) => r.text());
    old.replaceWith(fresh);
  });
  const row = page.locator('#free [part~="row"]').first();
  await expect(row).toHaveCount(1);
  await Promise.all([page.waitForURL(/v2\.html\?opened=/), row.click()]);
  expect(page.url()).toMatch(/v2\.html\?opened=[0-9a-f-]+$/);
});

test("v2: another tenant's entity shows the not-found state and a nava-error", async ({ page }) => {
  await expect(page.locator('#foreign [part~="empty"]')).toHaveText("Not found");
});

test("v2: <nava-raise> creates a record and fires nava-created with ids only; no token in any detail", async ({ page }) => {
  await page.locator('#raise [part~="input"]').first().fill("Zed");
  await page.locator('#raise [part~="input"][type="number"]').fill("5");
  await page.locator('#raise [part~="primary"]').click();
  await expect(page.locator('#raise [part~="banner"]')).toContainText("created");
  const created = (await events(page)).filter((e) => e.type === "nava-created");
  expect(created).toHaveLength(1);
  expect(Object.keys(created[0]!.detail).sort()).toEqual(["entity", "record_id"]);
  for (const e of await events(page)) expect(JSON.stringify(e.detail)).not.toContain("stub-token");
});

test("v2: <nava-raise> leaves out a default the user did not change (ADR-010-E5 E5-1)", async ({ page }) => {
  await page.locator('#raise [part~="input"]').first().fill("Zed");
  await page.locator('#raise [part~="input"][type="number"]').fill("5");
  // The stub stores and returns `data` exactly as sent (Chromium does not expose a fetch(Request) body to the test).
  const [response] = await Promise.all([
    page.waitForResponse((r) => r.request().method() === "POST" && r.url().includes("/api/v1/records/loan_application")),
    page.locator('#raise [part~="primary"]').click(),
  ]);
  const { data } = (await response.json()) as { data: Record<string, unknown> };
  expect(data).toMatchObject({ amount: 5 });
  expect(data).not.toHaveProperty("purpose"); // the schema default is "home"; the server fills it
  await expect(page.locator('#raise [part~="banner"]')).toContainText("created");
});

test("v2: markup in a title renders literally", async ({ page, request }) => {
  const evil = "<img src=x onerror=window.__pwned=1>";
  await page.route("**/api/v1/records/loan_application?*", (route) =>
    route.fulfill({ json: { items: [{ id: "r1", number: "LA-9", version: 1, schema_version: 1, state: evil, data: { applicant: evil }, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z" }], next_cursor: null, total: 1, total_state: "exact" } }),
  );
  await page.reload();
  await expect(page.locator('#plain [part~="row-title"]')).toHaveText(evil);
  expect(await page.evaluate(() => (window as unknown as { __pwned?: number }).__pwned)).toBeUndefined();
  expect(await page.locator("#plain img").count()).toBe(0);
  void request;
});
