// The widget in a real browser under the strict host CSP (TICK-836; RFC-017 CI-E9; ADR-007 D7, D8).
// Runs in Chromium, Firefox and WebKit against the stub API of e2e/server.mjs, same-origin.
// The fixture fails every test that saw a CSP violation.
import { test, expect, armed, part } from "../fixtures.ts";

test.beforeEach(async ({ request }) => {
  await request.post("/__reset");
});

// The detector's control: an inline style must be reported, or "zero violations" proves nothing.
test("canary: an inline style attribute is reported as a violation", async ({ page }) => {
  test.info().annotations.push({ type: "csp-canary", description: "expects a violation" });
  await page.goto("/canary.html");
  await expect.poll(async () => (await armed(page)).csp.length, { message: "no securitypolicyviolation for an inline style" }).toBeGreaterThan(0);
  expect((await armed(page)).csp[0]!.directive).toMatch(/^style-src/);
});

// TICK-832 review: getToken is set by a classic script before the deferred module defines
// <nava-records>. On upgrade the browser runs attributeChangedCallback for every attribute already
// present, then connectedCallback. The first API request must carry the token, and no false
// "getToken is required" may fire at any point of the upgrade.
test("upgrade order: getToken set before define; first request authorised, nava-error 0 times", async ({ page }) => {
  const api: Array<{ url: string; authorization: string | undefined }> = [];
  page.on("request", (r) => {
    if (new URL(r.url()).pathname.startsWith("/api/")) api.push({ url: r.url(), authorization: r.headers()["authorization"] });
  });
  await page.goto("/?view=list");
  await expect(part(page, "rows").locator('[part~="row"]')).toHaveCount(2);

  // The case this test exists for: host.js ran while <nava-records> was undefined, and the
  // element on the page is now an upgraded instance of the defined class.
  expect(await page.evaluate(() => (window as unknown as { __definedBeforeHost?: boolean }).__definedBeforeHost), "host.js ran after the element was defined").toBe(false);
  expect(
    await page.evaluate(() => {
      const ctor = customElements.get("nava-records");
      return ctor !== undefined && document.querySelector("nava-records") instanceof ctor;
    }),
    "<nava-records> is not an upgraded instance",
  ).toBe(true);
  expect(api.length, "the list view sent no API request").toBeGreaterThan(0);
  expect(api[0]!.authorization).toBe("Bearer stub-token");
  const w = await armed(page);
  expect(w.navaErrors, "nava-error fired during the upgrade").toEqual([]);
  await expect(part(page, "error")).toHaveCount(0);
});

test("list view renders rows and the total", async ({ page }) => {
  await page.goto("/?view=list");
  await expect(part(page, "total")).toHaveText("2 records");
  await expect(part(page, "cell").filter({ hasText: "Ada" })).toHaveCount(1);
  expect((await armed(page)).navaErrors).toEqual([]);
});

test("record view renders one record", async ({ page, request }) => {
  const list = await (await request.get("/api/v1/records/loan_application", { headers: { Authorization: "Bearer stub-token" } })).json();
  const id = list.items[0].id as string;
  await page.goto(`/?view=record&record-id=${id}`);
  await expect(part(page, "record")).toContainText("Ada");
  expect((await armed(page)).navaErrors).toEqual([]);
});

test("create view: a record is created and nava-created fires", async ({ page }) => {
  await page.goto("/?view=create");
  await page.getByLabel("Applicant").fill("Margaret");
  await page.getByLabel("Amount").fill("250");
  await page.getByRole("button", { name: "Create" }).click();
  await expect(part(page, "status")).toHaveText(/^Created LA-\d+$/);
  const w = await armed(page);
  expect(w.navaCreated).toHaveLength(1);
  expect(w.navaErrors).toEqual([]);
});

test("create view: a 422 with /data/... pointers shows each error on its field", async ({ page }) => {
  await page.goto("/?view=create");
  await page.getByLabel("Applicant").fill("X");
  await page.getByLabel("Amount").fill("0");
  await page.getByRole("button", { name: "Create" }).click();
  const errs = page.locator('[part="field-error"]:not([hidden])');
  await expect(errs).toHaveCount(2);
  await expect(errs.nth(0)).toHaveText("minLength");
  await expect(errs.nth(1)).toHaveText("minimum");
});

// The browser half of CI-E8: the first create reaches the API but its response is lost; the
// retry of the same data sends the same Idempotency-Key and gets the same record back.
// (The widget_e2e stack case proves one record and one audit entry against nava-core.)
test("create replayed after a lost response sends the same Idempotency-Key", async ({ page }) => {
  const keys: string[] = [];
  let first = true;
  await page.route("**/api/v1/records/*", async (route) => {
    if (route.request().method() !== "POST") return route.continue();
    keys.push(route.request().headers()["idempotency-key"] ?? "");
    if (first) {
      first = false;
      await route.fetch(); // the API creates the record ...
      return route.abort("failed"); // ... and the browser never sees the answer
    }
    return route.continue();
  });
  await page.goto("/?view=create");
  await page.getByLabel("Applicant").fill("Replay");
  await page.getByLabel("Amount").fill("7");
  const create = page.getByRole("button", { name: "Create" });
  await create.click();
  await expect(part(page, "error")).toBeVisible();
  await expect(create).toBeEnabled();
  await create.click();
  await expect(part(page, "status")).toHaveText(/^Created LA-\d+$/);

  expect(keys).toHaveLength(2);
  expect(keys[0]).not.toBe("");
  expect(keys[1]).toBe(keys[0]);
  const w = await armed(page);
  expect(w.navaErrors).toHaveLength(1); // the lost response, reported once
  expect(w.navaCreated).toHaveLength(1);
});
