// Spike S1 (ADR-007-A2): React 19, Angular 19, Vue 3 and Svelte 5 sample hosts under "script-src 'self'; style-src 'self'".
// Pass: the elements render, getToken reaches the SDK, and the framework's own event binding receives nava-open and nava-created.
// Build the hosts first: `npm install --prefix e2e/hosts && node e2e/hosts/build.mjs` (the `s1` npm script).
import { existsSync } from "node:fs";
import { test, expect } from "../fixtures.ts";

for (const fw of ["react", "vue", "svelte", "angular"]) {
  test.describe(`S1 ${fw}`, () => {
    // The hosts are not part of the root install: `make widget-hosts` (npm run s1:build) installs and builds them. Locally a missing build skips;
    // in CI (CI is set) it fails, so the spike cannot go green by not running.
    test.skip(!process.env.CI && !existsSync(new URL(`../hosts/dist/${fw}.js`, import.meta.url)), "S1 hosts not built: run npm run s1:build");

    test.beforeEach(async ({ request }) => {
      await request.post("/__reset");
    });

    test(`${fw}: the elements render, getToken is passed, nava-open and nava-created reach the framework`, async ({ page, request }) => {
      await page.goto(`/hosts/${fw}.html`);
      await expect(page.locator('nava-my-requests [part~="row"]')).toHaveCount(2);
      await expect(page.locator('nava-raise [part~="primary"]')).toBeVisible();
      // getToken is a property: the elements called it and the stub accepted the bearer.
      const log = (await (await request.get("/__requests")).json()) as Array<{ path: string; authorization: string | null }>;
      expect(log.length).toBeGreaterThan(0);
      expect(log.every((l) => l.authorization === "Bearer stub-token")).toBe(true);
      // nava-open reaches the framework's handler, with ids only.
      await page.locator('nava-my-requests [part~="row"]').first().click();
      await expect(page.locator("#out")).toContainText('"opened":[{"entity":"loan_application","record_id"');
      // nava-created too.
      await page.locator('nava-raise [part~="input"]').first().fill("Zed");
      await page.locator('nava-raise [part~="input"][type="number"]').fill("5");
      await page.locator('nava-raise [part~="primary"]').click();
      await expect(page.locator("#out")).toContainText('"created":[{"entity":"loan_application","record_id"');
      // S51 line 2: on nava-created the host sets the list's entity again, and the new record shows without a page reload.
      await expect(page.locator('nava-my-requests [part~="row"]')).toHaveCount(3);
      // <nava-request> (TICK-1409): the stub's resolved request shows its status and a "Reopen" action; a comment and a reopen reach the framework.
      await expect(page.locator('nava-request [part~="status"]')).toHaveText("resolved");
      await page.locator('nava-request textarea').fill("Thanks");
      await page.locator('nava-request [part~="composer"] [part~="primary"]').click();
      await expect(page.locator('nava-request [part~="timeline"]')).toContainText("Thanks");
      await expect(page.locator("#out")).toContainText('"commented":[{"entity":"loan_application","record_id"');
      await page.locator('nava-request [part~="actions"] button', { hasText: "Reopen" }).click();
      await expect(page.locator('nava-request [part~="status"]')).toHaveText("in_progress");
      await expect(page.locator("#out")).toContainText('"transitioned":[{"entity":"loan_application","record_id"');
      const s1 = await page.evaluate(() => (window as unknown as { __s1: { tokenCalls: number } }).__s1);
      expect(s1.tokenCalls).toBeGreaterThan(0);
    });
  });
}
