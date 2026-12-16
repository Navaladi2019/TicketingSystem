// S60 acceptance step 6 (TICK-1456, ADR-015 D11): the embedded create form follows the category, on the S26 sample host
// (http://localhost:5174) against a fresh stack. Never in CI: scripts/acceptance/s60-widget.sh sets
//   WIDGET_E2E=kit  HOST_CONFIG  S26_TENANTS=<kit-tenants.jsonl>  S60_EVIDENCE=<evidence dir>  PLATFORM_URL
// The sign-in is the real one (kit-host, the tenant's pair, the tenant's upstream login), and the strictCsp fixture fails
// a test that saw a CSP violation. Screenshots in Chromium only: WebKit's own screenshot style breaks the host CSP.
import { mkdirSync, readFileSync } from "node:fs";
import { join } from "node:path";
import type { Page, TestInfo } from "@playwright/test";
import { test, expect, part, hostCsp } from "../fixtures.ts";

const PLATFORM = process.env.PLATFORM_URL || "http://localhost:18080";
const HOST = "http://localhost:5174";
const EVIDENCE = process.env.S60_EVIDENCE;
test.use({ expectedCsp: hostCsp(PLATFORM) });

const A = JSON.parse(readFileSync(process.env.S26_TENANTS || "", "utf8").split("\n")[0]!) as { agent_user: string; password: string };

async function shot(page: Page, info: TestInfo, name: string) {
  if (!EVIDENCE || info.project.name !== "kit-chromium") return;
  mkdirSync(EVIDENCE, { recursive: true });
  await page.screenshot({ path: join(EVIDENCE, `${name}.png`), fullPage: true });
}

// Chromium does not always give a fetch's body back to Playwright, so the page keeps what it POSTs to /records/.
test.beforeEach(async ({ page }) => {
  await page.addInitScript(() => {
    const posts: string[] = [];
    Object.defineProperty(window, "__posts", { value: posts });
    const real = window.fetch.bind(window);
    window.fetch = async (input, init) => {
      const req = new Request(input, init);
      if (req.method === "POST" && req.url.includes("/api/v1/records/")) posts.push(await req.clone().text());
      return real(req);
    };
  });
});

/** Signs Kit A's agent in through the host and opens the create form of `entity`. */
async function openCreate(page: Page, entity: string) {
  await page.goto("/");
  await page.getByRole("button", { name: "Sign in to Kit A" }).click();
  await page.waitForURL((u) => u.pathname.includes("/realms/kit-idp-"), { timeout: 30_000 });
  await page.locator("#username").fill(A.agent_user);
  await page.locator("#password").fill(A.password);
  await page.locator("#kc-login").click();
  await page.waitForURL((u) => u.origin === HOST, { timeout: 30_000 });
  await expect(page.locator("#app")).toBeVisible({ timeout: 20_000 });
  // A hash change, not a reload: the host keeps its session in memory only.
  await page.evaluate((e) => { location.hash = `view=create&entity=${e}`; }, entity);
  await expect(page.getByLabel("Short description")).toBeVisible();
}

/** Clicks Create and returns what was sent and the stored record's data, read back with the widget's own token. */
async function create(page: Page, entity: string, number: RegExp) {
  const answer = page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === `/api/v1/records/${entity}`);
  await page.getByRole("button", { name: "Create" }).click();
  const res = await answer;
  expect(res.status(), await res.text()).toBe(201);
  await expect(part(page, "status")).toHaveText(number, { timeout: 20_000 });
  const posts = await page.evaluate(() => (window as unknown as { __posts: string[] }).__posts);
  expect(posts, "one create was sent").toHaveLength(1);
  const body = JSON.parse(posts[0]!) as { data: Record<string, unknown> };
  const { id } = (await res.json()) as { id: string };
  const stored = await page.evaluate(async (url) => {
    const el = document.querySelector("nava-records") as unknown as { getToken: () => Promise<string> };
    const r = await fetch(url, { headers: { Authorization: `Bearer ${await el.getToken()}` } });
    return { status: r.status, body: await r.json() };
  }, `${PLATFORM}/api/v1/records/${entity}/${id}`);
  expect(stored.status).toBe(200);
  return { sent: body.data, stored: stored.body.data as Record<string, unknown> };
}

test("AC6: Hardware shows Device model, Software hides it, and a Hardware ticket saves", async ({ page }, info) => {
  await openCreate(page, "incident_by_category");
  const category = page.getByLabel("Category");
  const model = page.getByLabel("Device model");
  const app = page.getByLabel("App name");
  await expect(model).toBeHidden();
  await expect(app).toBeHidden();
  await category.selectOption("hardware");
  await expect(model).toBeVisible();
  await expect(app).toBeHidden();
  await shot(page, info, "ac6-embedded-hardware");
  await model.fill("typed, then hidden");
  await category.selectOption("software");
  await expect(model).toBeHidden();
  await expect(app).toBeVisible();
  await shot(page, info, "ac6-embedded-software");

  await category.selectOption("hardware");
  await page.getByLabel("Short description").fill(`S60 embedded ${info.project.name}`);
  await model.fill("X1 Carbon");
  const { sent, stored } = await create(page, "incident_by_category", /^Created IBC\S*\d+$/);
  expect(sent).toMatchObject({ category: "hardware", device_model: "X1 Carbon" });
  expect(sent).not.toHaveProperty("app_name");
  expect(stored).toMatchObject({ category: "hardware", device_model: "X1 Carbon" });
  await shot(page, info, "ac6-embedded-saved");
});

test("AC6: Hardware without Device model is refused, with the server's error on that field", async ({ page }, info) => {
  await openCreate(page, "incident_by_category");
  await page.getByLabel("Short description").fill(`S60 embedded refused ${info.project.name}`);
  await page.getByLabel("Category").selectOption("hardware");
  const answer = page.waitForResponse((r) => r.request().method() === "POST" && new URL(r.url()).pathname === "/api/v1/records/incident_by_category");
  await page.getByRole("button", { name: "Create" }).click();
  const res = await answer;
  expect(res.status()).toBe(422);
  expect(((await res.json()) as { errors: Array<{ pointer: string }> }).errors.map((e) => e.pointer)).toEqual(["/data/device_model"]);
  const model = page.getByLabel("Device model");
  await expect(model).toHaveAttribute("aria-invalid", "true");
  await expect(part(page, "field-error").filter({ hasText: /\S/ })).toHaveCount(1);
  await expect(part(page, "status").filter({ hasText: /Created/ })).toHaveCount(0);
  await shot(page, info, "ac6-embedded-required");
});

test("AC6: a value typed for Hardware is not sent once Software is picked", async ({ page }, info) => {
  await openCreate(page, "incident_by_category");
  await page.getByLabel("Short description").fill(`S60 embedded hidden ${info.project.name}`);
  await page.getByLabel("Category").selectOption("hardware");
  await page.getByLabel("Device model").fill("typed, then hidden");
  await page.getByLabel("Category").selectOption("software");
  await page.getByLabel("App name").fill("Mail");
  const { sent, stored } = await create(page, "incident_by_category", /^Created IBC\S*\d+$/);
  expect(sent).toMatchObject({ category: "software", app_name: "Mail" });
  expect(sent).not.toHaveProperty("device_model");
  expect(stored).not.toHaveProperty("device_model");
});

// PR #1328: before it, this form showed every category's fields.
test("AC6: a user who may read Category but not set it sees no category field, and the ticket saves", async ({ page }, info) => {
  await openCreate(page, "incident_category_ro");
  // The control: Category is readable and not settable, and its fields are settable.
  const caps = await page.evaluate(async (url) => {
    const el = document.querySelector("nava-records") as unknown as { getToken: () => Promise<string> };
    return (await fetch(url, { headers: { Authorization: `Bearer ${await el.getToken()}` } })).json();
  }, `${PLATFORM}/api/v1/entity-types/incident_category_ro/capabilities`);
  expect(caps.readable).toContain("category");
  expect(caps.writable).not.toContain("category");
  expect(caps.writable).toEqual(expect.arrayContaining(["device_model", "app_name"]));
  await expect(page.getByLabel("Category")).toBeHidden();
  await expect(page.getByLabel("Device model")).toBeHidden();
  await expect(page.getByLabel("App name")).toBeHidden();
  await shot(page, info, "ac6-embedded-category-not-settable");
  await page.getByLabel("Short description").fill(`S60 embedded read-only ${info.project.name}`);
  const { sent } = await create(page, "incident_category_ro", /^Created IBR\S*\d+$/);
  for (const k of ["category", "device_model", "app_name"]) expect(sent).not.toHaveProperty(k);
});
