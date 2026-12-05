// CI-E9 cross-origin (TICK-838, PLAN-008 P8-33, D-8-14; ADR-007 D1 as amended by ADR-007-A1, D7).
//
// The sample host app (examples/host-app/) on its own origin, http://localhost:5174, and the
// platform on another, http://127.0.0.1:4180 (e2e/server.mjs in platform mode: the stub API with
// nava-core's CORS answers, the CDN bundle and its SRI manifest under /embed/v1/, a stub OIDC
// provider). The host signs in with the pair through its PKCE helper, loads the widget from the
// platform URL with its integrity hash, and every API call crosses origins. Chromium, Firefox and
// WebKit. The strictCsp fixture fails any test that saw a securitypolicyviolation, or whose host
// page was not served with exactly script-src 'self' <platform>; style-src 'self'.
import type { Page } from "@playwright/test";
import { test, expect, armed, part, hostCsp } from "../fixtures.ts";

const PLATFORM = "http://127.0.0.1:4180";
const HOST = "http://localhost:5174";
test.use({ expectedCsp: hostCsp(PLATFORM) });

interface HostStats { getToken: number; refresh: number; signedIn: string; subject: string }
const NONE: HostStats = { getToken: 0, refresh: 0, signedIn: "", subject: "" };
// What the host has done so far; empty while the page is navigating or host.js has not run yet.
const stats = (page: Page) =>
  page.evaluate(() => (window as unknown as { __host?: HostStats }).__host).then((s) => s ?? NONE, () => NONE);

test.beforeEach(async ({ request }) => {
  await request.post(`${PLATFORM}/__reset`);
});

async function signIn(page: Page, tenant: "Kit A" | "Kit B") {
  await page.goto("/");
  await page.getByRole("button", { name: `Sign in to ${tenant}` }).click();
  await expect.poll(async () => (await stats(page)).signedIn, { message: "the host did not finish the sign-in" }).not.toBe("");
  expect(new URL(page.url()).origin, "the sign-in did not come back to the host").toBe(HOST);
  expect(page.url(), "code or state left in the address bar").not.toMatch(/[?&](code|state)=/);
}

// The detector's control on the host's CSP: an inline <style> added to the host page must be
// reported, or the host CSP is looser than it claims and "zero violations" proves nothing.
test("canary: the host CSP reports an inline style", async ({ page }) => {
  test.info().annotations.push({ type: "csp-canary", description: "expects a violation" });
  await page.goto("/");
  await page.evaluate(() => {
    const s = document.createElement("style");
    s.textContent = "body { outline: 1px solid red }";
    document.head.append(s);
  });
  await expect.poll(async () => (await armed(page)).csp.length, { message: "no securitypolicyviolation for an inline style" }).toBeGreaterThan(0);
  expect((await armed(page)).csp[0]!.directive).toMatch(/^style-src/);
});

test("Kit A: the pair goes to the authorization request, the SRI-pinned bundle runs, the list crosses origins", async ({ page, request }) => {
  await signIn(page, "Kit A");
  await expect(part(page, "rows").locator('[part~="row"]')).toHaveCount(2);

  // ADR-007-A1: exactly the pair, from the configured D13 object.
  const seen = await (await request.get(`${PLATFORM}/__oidc`)).json();
  expect(seen).toHaveLength(1);
  expect(seen[0]).toMatchObject({ client_id: "kit-host", scope: "openid organization:t-kit-a", kc_idp_hint: "idp-kit-a", code_challenge_method: "S256", redirect_uri: `${HOST}/` });

  // S26 criterion 5: the bundle comes from the platform URL with the manifest's hash, and runs.
  const manifest = await (await request.get(`${PLATFORM}/embed/v1/manifest.json`)).json();
  const v = manifest.versions[manifest.versions.length - 1];
  const tag = await page.evaluate(() => {
    const s = document.querySelector<HTMLScriptElement>('script[type="module"][integrity]');
    return s && { src: s.src, integrity: s.integrity, crossOrigin: s.crossOrigin };
  });
  expect(tag).toEqual({ src: `${PLATFORM}/embed/v1/${v.file}`, integrity: v.integrity, crossOrigin: "anonymous" });
  expect(await page.evaluate(() => customElements.get("nava-records") !== undefined)).toBe(true);

  // Every API call reached the platform from the host origin, with a bearer token (the server's log:
  // the browser sets Origin itself, so the page never sees it).
  const api: Array<{ path: string; origin: string | null; authorization: string | null }> = await (await request.get(`${PLATFORM}/__requests`)).json();
  expect(api.length).toBeGreaterThan(0);
  for (const r of api) {
    expect(r.origin, r.path).toBe(HOST);
    expect(r.authorization, r.path).toMatch(/^Bearer stub-/);
  }
  expect((await armed(page)).navaErrors).toEqual([]);
});

// TICK-1288: Firefox reloaded the used ?code= URL when a fragment link was clicked right after sign-in.
test("a fragment link clicked as soon as the host is signed in stays on the page and never returns to ?code=", async ({ page }) => {
  await signIn(page, "Kit A");
  await page.getByRole("link", { name: "New loan application" }).click();
  await expect(page.getByLabel("Applicant")).toBeVisible();
  expect(page.url()).toMatch(/#view=create$/);
  expect(page.url()).not.toMatch(/[?&](code|state)=/);
});

test("Kit A: record and create across origins; a double-click creates one record; the host's --nava-* and ::part() apply", async ({ page, request }) => {
  await signIn(page, "Kit A");
  await page.getByRole("link", { name: "New loan application" }).click();
  await page.getByLabel("Applicant").fill("Margaret");
  await page.getByLabel("Amount").fill("250");

  // S26 criterion 3: the host's look reaches the shadow root only through its variables and parts.
  const button = page.getByRole("button", { name: "Create" });
  expect(await button.evaluate((b) => getComputedStyle(b).backgroundColor)).toBe("rgb(194, 65, 12)");
  expect(await part(page, "root").evaluate((r) => getComputedStyle(r).fontFamily)).toMatch(/Georgia/);

  await button.dblclick();
  await expect(part(page, "status")).toHaveText(/^Created LA-\d+$/);
  const posts = (await (await request.get(`${PLATFORM}/__requests`)).json()).filter((r: { method: string }) => r.method === "POST");
  expect(posts, "a double-click sent more than one create").toHaveLength(1);

  await page.locator("#created").click();
  await expect(part(page, "record")).toContainText("Margaret");
  const w = await armed(page);
  expect(w.navaCreated).toHaveLength(1);
  expect(w.navaErrors).toEqual([]);
});

test("token expiry: after a 401 the widget calls getToken again and continues; the host renews and never leaves its page", async ({ page }) => {
  const navigations: string[] = [];
  page.on("framenavigated", (f) => { if (f === page.mainFrame()) navigations.push(f.url()); });
  await signIn(page, "Kit A");
  await expect(part(page, "rows").locator('[part~="row"]')).toHaveCount(2);
  const before = await stats(page);
  const navigationsAfterSignIn = navigations.length;

  // The platform answers the next API call 401 once (the token expired early, say a clock skew).
  let refused = 0;
  await page.route(`${PLATFORM}/api/**`, async (route) => {
    if (route.request().method() !== "OPTIONS" && refused === 0) {
      refused++;
      return route.fulfill({ status: 401, contentType: "application/problem+json", headers: { "Access-Control-Allow-Origin": HOST, Vary: "Origin" }, body: JSON.stringify({ type: "about:blank", status: 401, code: "unauthenticated", title: "unauthenticated", detail: "the access token has expired" }) });
    }
    return route.continue();
  });
  await page.getByRole("link", { name: "New loan application" }).click();
  await expect(page.getByLabel("Applicant")).toBeVisible();
  expect(refused).toBe(1);
  const after401 = await stats(page);
  expect(after401.getToken - before.getToken, "the widget did not ask for a token again after the 401").toBeGreaterThanOrEqual(2);

  // The token's own lifetime (TOKEN_TTL=5 s in this project): the host renews it with the refresh token.
  await page.waitForTimeout(6_000);
  await page.getByRole("link", { name: "Incidents" }).click();
  await expect(part(page, "rows").locator('[part~="row"]')).toHaveCount(2);
  expect((await stats(page)).refresh, "the host did not renew the expired token").toBeGreaterThan(before.refresh);

  // The widget never redirected to a login page: the only navigations after the sign-in are hash changes on the host.
  for (const u of navigations.slice(navigationsAfterSignIn)) expect(new URL(u).origin, u).toBe(HOST);
  expect(new URL(page.url()).origin).toBe(HOST);
  await expect(part(page, "error")).toHaveCount(0);
  expect((await armed(page)).navaErrors).toEqual([]);
});

test("Kit B (host app not enabled): the widget shows the server's client_not_enabled and no data", async ({ page, request }) => {
  await signIn(page, "Kit B");
  await expect(part(page, "error")).toContainText("not enabled");
  await expect(part(page, "rows").locator('[part~="row"]')).toHaveCount(0);
  const seen = await (await request.get(`${PLATFORM}/__oidc`)).json();
  expect(seen[0]).toMatchObject({ scope: "openid organization:t-kit-b", kc_idp_hint: "idp-kit-b" });
  const w = await armed(page);
  expect(w.navaErrors.map((e) => e.code)).toContain("client_not_enabled");
  expect(w.navaErrors.every((e) => e.status === 403)).toBe(true);
});
