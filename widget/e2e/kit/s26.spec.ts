// S26 acceptance kit (TICK-838, PLAN-008 P8-33): the story's criteria in Chromium, Firefox and
// WebKit against a fresh stack, through the sample host app on http://localhost:5174 and the
// platform on http://localhost:18080. Never in CI: docs/acceptance/S26/tools/run-kit.sh sets
//   WIDGET_E2E=kit  HOST_CONFIG=<kit-out>/host-config.json  S26_TENANTS=<kit-tenants.jsonl>
//   S26_SETUP=<kit-out>/setup.json  S26_EVIDENCE=<evidence dir>
// Every sign-in is the real one: kit-host, PKCE, the tenant's pair, the tenant's upstream login.
// The strictCsp fixture fails any test that saw a securitypolicyviolation, or whose host page was
// not served with exactly script-src 'self' http://localhost:18080; style-src 'self'.
import { readFileSync, mkdirSync, appendFileSync, writeFileSync } from "node:fs";
import { join } from "node:path";
import type { Page, TestInfo } from "@playwright/test";
import { test, expect, armed, watched, part, hostCsp } from "../fixtures.ts";

const PLATFORM = process.env.PLATFORM_URL || "http://localhost:18080";
const HOST = "http://localhost:5174";
const KC = process.env.KEYCLOAK_PUBLIC_URL || "http://localhost:18081";
const EVIDENCE = process.env.S26_EVIDENCE || "test-results/s26";
test.use({ expectedCsp: hostCsp(PLATFORM) });

interface Tenant { tenant_id: string; admin_user: string; agent_user: string; password: string; organization_alias: string; idp_hint: string }
const tenants: Tenant[] = readFileSync(process.env.S26_TENANTS || "", "utf8").split("\n").filter((l) => l.trim()).map((l) => JSON.parse(l));
const [A, B] = tenants as [Tenant, Tenant];
const setup = JSON.parse(readFileSync(process.env.S26_SETUP || "", "utf8")).seeded as {
  loan: { id: string; number: string; data: Record<string, unknown> };
  incidents: Array<{ id: string; number: string; data: Record<string, unknown> }>;
};

interface HostStats { getToken: number; refresh: number; signedIn: string; subject: string }
const NONE: HostStats = { getToken: 0, refresh: 0, signedIn: "", subject: "" };
const stats = (page: Page) =>
  page.evaluate(() => (window as unknown as { __host?: HostStats }).__host).then((s) => s ?? NONE, () => NONE);

const engine = (info: TestInfo) => info.project.name.replace(/^kit-/, "");
// The strictCsp fixture's console log of the running test, so shot() can attribute its own lines.
let consoleLog: string[] = [];
test.beforeEach(({ cspConsole }) => { consoleLog = cspConsole; });

async function shot(page: Page, info: TestInfo, name: string) {
  mkdirSync(EVIDENCE, { recursive: true });
  const path = join(EVIDENCE, `${engine(info)}-${name}.png`);
  const host = await watched(page);
  // Not the host page (Keycloak's): nothing of ours to attribute.
  if (!host) return void (await page.screenshot({ path, fullPage: true, caret: "initial" }));
  const before = host.csp.length;
  const consoleBefore = consoleLog.length;
  await page.screenshot({ path, fullPage: true, caret: "initial" });
  // WebKit's Playwright screenshot adds an inline <style> to the page (it does so for every
  // screenshot, caret and fullPage or not), which the host CSP rightly blocks. Those reports
  // belong to the screenshot, not the widget: take exactly the ones raised during this call
  // (style-src-elem, blocked "inline", no source) out of the page's log and count them in
  // kit-log.txt. Any other violation stays and fails the test.
  const moved = await page.evaluate((from) => {
    const w = window as unknown as { __csp: Array<{ directive: string; blocked: string; source: string }> };
    const fresh = w.__csp.splice(from);
    const ours = fresh.filter((v) => v.directive === "style-src-elem" && v.blocked === "inline" && v.source === "");
    w.__csp.push(...fresh.filter((v) => !ours.includes(v)));
    return ours.length;
  }, before);
  // The same reports on the console (csp-log.js's line, and WebKit's "Refused to apply"), only
  // when the page log had them, and only as many lines of each kind as reports were moved.
  let consoleMoved = 0;
  if (moved > 0) {
    await page.waitForTimeout(200);
    const fresh = consoleLog.splice(consoleBefore);
    const isOurs = (l: string) => /style-src-elem/.test(l) && /"blocked":"inline"|inline style/i.test(l) || /Refused to apply a stylesheet|Refused to apply inline style/i.test(l);
    const kept = fresh.filter((l) => !isOurs(l));
    consoleMoved = fresh.length - kept.length;
    consoleLog.push(...kept);
    note(info, `screenshot ${name}: ${moved} inline-style report(s) and ${consoleMoved} console line(s) from Playwright's own screenshot style, not counted`);
  }
}
// One line per assertion group into the evidence log, so the README can quote what each engine saw.
function note(info: TestInfo, line: string) {
  mkdirSync(EVIDENCE, { recursive: true });
  appendFileSync(join(EVIDENCE, "kit-log.txt"), `${engine(info)} | ${info.title.split(":")[0]} | ${line}\n`);
}

/** The tenant's upstream login form (kit-idp-a / kit-idp-b), then back to the host. */
async function upstreamLogin(page: Page, user: string, password: string) {
  await page.locator("#username").fill(user);
  await page.locator("#password").fill(password);
  await page.locator("#kc-login").click();
}

async function signIn(page: Page, label: "Kit A" | "Kit B", t: Tenant) {
  const auth: string[] = [];
  page.on("request", (r) => { if (r.url().startsWith(`${KC}/realms/nava/protocol/openid-connect/auth`)) auth.push(r.url()); });
  await page.goto("/");
  await page.getByRole("button", { name: `Sign in to ${label}` }).click();
  await page.waitForURL((u) => u.pathname.includes(`/realms/kit-idp-`), { timeout: 30_000 });
  await upstreamLogin(page, t.agent_user, t.password);
  await page.waitForURL((u) => u.origin === HOST, { timeout: 30_000 });
  await expect.poll(async () => (await stats(page)).signedIn, { message: "the host did not finish the sign-in", timeout: 20_000 }).not.toBe("");
  // ADR-007-A1: the host sent exactly the pair from the D13 answer.
  expect(auth.length).toBeGreaterThan(0);
  const q = new URL(auth[0]!).searchParams;
  expect(q.get("client_id")).toBe("kit-host");
  expect(q.get("scope")).toBe(`openid organization:${t.organization_alias}`);
  expect(q.get("kc_idp_hint")).toBe(t.idp_hint);
  expect(q.get("code_challenge_method")).toBe("S256");
}

/** A call with the widget's own token source, from the page (no token leaves the browser). */
async function apiFromPage(page: Page, path: string) {
  return page.evaluate(async ({ base, path }) => {
    const el = document.querySelector("nava-records") as unknown as { getToken: () => Promise<string> };
    const r = await fetch(base + path, { headers: { Authorization: `Bearer ${await el.getToken()}` } });
    return { status: r.status, body: await r.json() };
  }, { base: PLATFORM, path });
}

test("criterion 1: list with filters only on x-nava-filterable fields; record as the API returns it", async ({ page }, info) => {
  await signIn(page, "Kit A", A);
  const rows = part(page, "rows").locator('[part~="row"]');
  await expect(rows).toHaveCount(setup.incidents.length);
  // incident flags exactly one field, priority.
  const schema = await apiFromPage(page, "/api/v1/entity-types/incident");
  const flagged = Object.entries(schema.body.schema.properties as Record<string, { title?: string; "x-nava-filterable"?: boolean }>)
    .filter(([, p]) => p["x-nava-filterable"] === true).map(([k, p]) => p.title ?? k);
  await expect(part(page, "legend")).toHaveText(flagged);
  await expect(part(page, "total")).toHaveText(`${setup.incidents.length} records`);
  // The masked description is not on screen (the agent is not in A's admins).
  await expect(part(page, "root")).not.toContainText("only admins read this");
  await shot(page, info, "c1-list");
  note(info, `list: ${await rows.count()} rows; filter legends ${JSON.stringify(await part(page, "legend").allTextContents())}; flagged ${JSON.stringify(flagged)}`);

  // record view, masked: exactly the API's answer to this token.
  const inc = setup.incidents[0]!;
  // A hash change, not a reload: the host keeps its session in memory only.
  await page.evaluate((id) => { location.hash = `view=record&entity=incident&id=${id}`; }, inc.id);
  await expect(part(page, "record")).toContainText(String(inc.data.short_description));
  const api = await apiFromPage(page, `/api/v1/records/incident/${inc.id}`);
  expect(api.status).toBe(200);
  const shown = await part(page, "record").innerText();
  expect(shown).not.toContain("only admins read this");
  if (api.body.data.description !== undefined) expect(shown).toContain(String(api.body.data.description));
  await shot(page, info, "c1-record-masked");
  note(info, `record ${inc.number}: API data.description=${JSON.stringify(api.body.data.description)}; on screen without the plaintext`);

  // record view, array: tags as read-only JSON.
  await page.evaluate((id) => { location.hash = `view=record&entity=loan_application&id=${id}`; }, setup.loan.id);
  await expect(part(page, "json")).toContainText("first-home");
  expect(await part(page, "json").evaluate((e) => e.tagName === "PRE" || e.tagName === "CODE" || !(e as HTMLElement).isContentEditable)).toBe(true);
  await expect(part(page, "json").locator("input, textarea, select")).toHaveCount(0);
  await shot(page, info, "c1-record-array");
  note(info, `loan ${setup.loan.number}: tags shown as JSON: ${JSON.stringify(await part(page, "json").first().innerText())}`);
  expect((await armed(page)).navaErrors).toEqual([]);
});

test("criterion 2: the loan_application form, its rule and single-select, server field errors, one record per double-click", async ({ page }, info) => {
  await signIn(page, "Kit A", A);
  await page.getByRole("link", { name: "New loan application" }).click();
  const purpose = page.getByLabel("Purpose");
  await expect(purpose).toBeVisible();
  expect(await purpose.evaluate((e) => e.tagName)).toBe("SELECT");
  // SHOW rule: Company only for purpose = business.
  await purpose.selectOption("home");
  await expect(page.getByLabel("Company")).toBeHidden();
  await purpose.selectOption("business");
  await expect(page.getByLabel("Company")).toBeVisible();
  await shot(page, info, "c2-form-rule");

  // Invalid on the server (applicant too short, amount below the minimum): its 422 field errors.
  await page.getByLabel("Applicant").fill("X");
  await page.getByLabel("Amount").fill("5");
  await page.getByLabel("Company").fill("Acme Ltd");
  const answer = page.waitForResponse((r) => r.url().startsWith(`${PLATFORM}/api/v1/records/loan_application`) && r.request().method() === "POST");
  await page.getByRole("button", { name: "Create" }).click();
  const problem = await (await answer).json();
  expect(problem.status).toBe(422);
  // The real 422 the widget's unit test replays (widget/test/fixtures/nava-core-422-record-invalid.json):
  // nava-core must still answer this input with the same code, pointers and rules. A drift fails
  // here; the live body is saved to the evidence folder to refresh the fixture from.
  writeFileSync(join(EVIDENCE, `${engine(info)}-nava-core-422-record-invalid.json`), `${JSON.stringify(problem)}\n`);
  const fixture = JSON.parse(readFileSync(new URL("../../test/fixtures/nava-core-422-record-invalid.json", import.meta.url), "utf8"));
  const shape = (b: { status: number; code: string; type: string; errors: Array<{ pointer: string; rule: string }> }) =>
    ({ status: b.status, code: b.code, type: b.type, errors: [...b.errors].sort((x, y) => x.pointer.localeCompare(y.pointer)) });
  expect(shape(problem), "nava-core's 422 differs from the widget's real-body fixture: refresh it (README, Real 422 fixture)").toEqual(shape(fixture));
  // Each errors[] entry next to its field. When all of them land on fields the widget shows no
  // page-level alert (README: a 422 puts each error on its field), so the alert is only recorded.
  await expect(part(page, "field-error").filter({ hasText: /\S/ }), "the server's field errors are not shown against their fields").toHaveCount(problem.errors.length);
  const errors = (await part(page, "field-error").allInnerTexts()).filter((e) => e.trim());
  const alert = (await part(page, "error").count()) > 0 ? await part(page, "error").first().innerText() : "";
  await shot(page, info, "c2-field-errors");
  note(info, `422 errors ${JSON.stringify(problem.errors)}; shown against fields: ${JSON.stringify(errors)}; page alert: ${JSON.stringify(alert)}`);

  // Valid, double-clicked: one record.
  const marker = `S26 ${engine(info)} ${Date.now().toString(36)}`;
  await page.getByLabel("Applicant").fill(marker);
  await page.getByLabel("Amount").fill("120000");
  await page.getByRole("button", { name: "Create" }).dblclick();
  await expect(part(page, "status")).toHaveText(/^Created LOAN\S*\d+$/, { timeout: 20_000 });
  const found = await apiFromPage(page, `/api/v1/records/loan_application?filter[applicant]=${encodeURIComponent(marker)}`);
  expect(found.status).toBe(200);
  expect(found.body.items, "a double-click created more than one record").toHaveLength(1);
  const w = await armed(page);
  expect(w.navaCreated).toHaveLength(1);
  await shot(page, info, "c2-created");
  note(info, `double-click: ${found.body.items.length} record with applicant "${marker}" (${found.body.items[0].number}); nava-created fired ${w.navaCreated.length}x`);
});

test("criterion 3: the host CSP, zero violations, the host's --nava-* and ::part() rules apply", async ({ page, request }, info) => {
  // The exact header the host serves (story criterion 3): script-src 'self' <platform origin>;
  // style-src 'self', nothing else. Any 'unsafe-*', nonce, hash or 'strict-dynamic' fails, as does
  // a missing or extra directive. (The strictCsp fixture also checks every host document of every test.)
  const csp = (await request.get("/")).headers()["content-security-policy"];
  expect(csp, "the host's CSP header").toBe(`script-src 'self' ${new URL(PLATFORM).origin}; style-src 'self'`);
  expect(csp).not.toMatch(/'unsafe-|'nonce-|'sha(256|384|512)-|'strict-dynamic'|\*/);
  await signIn(page, "Kit A", A);
  await expect(part(page, "rows").locator('[part~="row"]')).toHaveCount(setup.incidents.length);
  expect(await part(page, "header").first().evaluate((e) => getComputedStyle(e).backgroundColor)).toBe("rgb(15, 61, 62)");
  expect(await part(page, "root").evaluate((e) => getComputedStyle(e).fontFamily)).toMatch(/Georgia/);
  await page.getByRole("link", { name: "New loan application" }).click();
  expect(await page.getByRole("button", { name: "Create" }).evaluate((b) => getComputedStyle(b).backgroundColor)).toBe("rgb(194, 65, 12)");
  const w = await armed(page);
  await shot(page, info, "c3-themed-form");
  note(info, `CSP header "${csp}" (exact; no unsafe-*, nonce or hash); securitypolicyviolation events: ${w.csp.length}`);
  // The fixture asserts the CSP header and zero violations after the body.
});

test("criterion 4: an expired token: the widget asks getToken again and continues, never leaving the host", async ({ page }, info) => {
  test.setTimeout(180_000);
  const offHost: string[] = [];
  await signIn(page, "Kit A", A);
  page.on("framenavigated", (f) => { if (f === page.mainFrame() && new URL(f.url()).origin !== HOST) offHost.push(f.url()); });
  await expect(part(page, "rows").locator('[part~="row"]')).toHaveCount(setup.incidents.length);
  const before = await stats(page);
  // kit-host's access tokens live 60 s on the kit stack (kit.mjs setup).
  await page.waitForTimeout(65_000);
  await page.getByRole("link", { name: "New loan application" }).click();
  await expect(page.getByLabel("Applicant")).toBeVisible({ timeout: 20_000 });
  await page.getByRole("link", { name: "Incidents" }).click();
  await expect(part(page, "rows").locator('[part~="row"]')).toHaveCount(setup.incidents.length);
  const after = await stats(page);
  expect(after.getToken).toBeGreaterThan(before.getToken);
  expect(after.refresh, "the host did not renew the expired token").toBeGreaterThan(before.refresh);
  expect(offHost, "the page left the host after the sign-in").toEqual([]);
  await expect(part(page, "error")).toHaveCount(0);
  await shot(page, info, "c4-after-expiry");
  note(info, `after 65 s: getToken ${before.getToken} -> ${after.getToken}, refreshes ${before.refresh} -> ${after.refresh}, navigations off the host: ${offHost.length}`);
  expect((await armed(page)).navaErrors).toEqual([]);
});

test("criterion 5: Kit B (not enabled) sees client_not_enabled and no data; the bundle's SRI matches", async ({ page, request }, info) => {
  await signIn(page, "Kit B", B);
  await expect(part(page, "error")).toBeVisible({ timeout: 20_000 });
  await expect(part(page, "rows").locator('[part~="row"]')).toHaveCount(0);
  const w = await armed(page);
  expect(w.navaErrors.length).toBeGreaterThan(0);
  expect(w.navaErrors.every((e) => e.status === 403 && e.code === "client_not_enabled"), JSON.stringify(w.navaErrors)).toBe(true);
  await expect(part(page, "root")).not.toContainText(A.tenant_id);
  await shot(page, info, "c5-kit-b-not-enabled");

  const manifest = await (await request.get(`${PLATFORM}/embed/v1/manifest.json`)).json();
  const v = manifest.versions[manifest.versions.length - 1];
  const tag = await page.evaluate(() => {
    const s = document.querySelector<HTMLScriptElement>('script[type="module"][integrity]');
    return s && { src: s.src, integrity: s.integrity, crossOrigin: s.crossOrigin };
  });
  expect(tag).toEqual({ src: `${PLATFORM}/embed/v1/${v.file}`, integrity: v.integrity, crossOrigin: "anonymous" });
  expect(await page.evaluate(() => customElements.get("nava-records") !== undefined), "the SRI-pinned bundle did not run").toBe(true);
  note(info, `Kit B: nava-error ${JSON.stringify(w.navaErrors)}; bundle ${tag?.src} integrity ${tag?.integrity} = manifest`);
});

// D1-A1.5, FAIL-UX (expected): one recorded run without kc_idp_hint. Keycloak shows its own
// username form once, then continues. The host never sends this: the test strips the hint from the
// authorization request on its way out. Chromium only: one recording is the ask.
test("criterion 5 FAIL-UX: without kc_idp_hint Keycloak asks for the username once, then continues", async ({ page, browserName }, info) => {
  test.skip(browserName !== "chromium", "one recorded run");
  await page.route(`${KC}/realms/nava/protocol/openid-connect/auth?*`, async (route) => {
    const u = new URL(route.request().url());
    if (!u.searchParams.has("kc_idp_hint")) return route.continue();
    u.searchParams.delete("kc_idp_hint");
    return route.fulfill({ status: 302, headers: { Location: u.toString() } });
  });
  await page.goto("/");
  await page.getByRole("button", { name: "Sign in to Kit A" }).click();
  await page.waitForURL((u) => u.pathname.startsWith("/realms/nava/"), { timeout: 30_000 });
  await expect(page.locator("#username")).toBeVisible();
  await expect(page.locator("#password")).toHaveCount(0);
  await shot(page, info, "c5-failux-username-form");
  note(info, `FAIL-UX: Keycloak's username form at ${new URL(page.url()).pathname}`);
  await page.locator("#username").fill(A.agent_user);
  await page.locator("#kc-login").click();
  // Keycloak then offers its own password field (the user has none: brokered) and the tenant's
  // login as a link; the user takes the link and goes on to Kit A's login page.
  const broker = page.getByRole("link", { name: "Sign in with Kit A" });
  await expect(broker).toBeVisible();
  await shot(page, info, "c5-failux-after-username");
  await broker.click();
  await page.waitForURL((u) => u.pathname.includes("/realms/kit-idp-a/"), { timeout: 30_000 });
  await upstreamLogin(page, A.agent_user, A.password);
  await page.waitForURL((u) => u.origin === HOST, { timeout: 30_000 });
  await expect(part(page, "rows").locator('[part~="row"]')).toHaveCount(setup.incidents.length, { timeout: 20_000 });
  await shot(page, info, "c5-failux-continued");
  note(info, "FAIL-UX: after the username Keycloak offered 'Sign in with Kit A'; the user went on to kit-idp-a and back to the host; the list loaded");
});
