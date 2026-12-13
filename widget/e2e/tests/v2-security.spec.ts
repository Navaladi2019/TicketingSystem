// Adversarial browser tests for the v2 elements (TICK-1408, Security & Multi-Tenancy Reviewer).
import { test, expect } from "../fixtures.ts";

test("v2 security: a malformed token never reaches nava-error or the page (Firefox quotes an invalid header value)", async ({ page }) => {
  await page.goto("/v2.html");
  const r = await page.evaluate(async () => {
    const el = document.createElement("nava-my-requests") as HTMLElement & { getToken?: () => Promise<string> };
    el.setAttribute("base-url", location.origin);
    el.setAttribute("entity", "loan_application");
    el.getToken = async () => '{\n  "access_token": "SECRET-AT",\n  "refresh_token": "SECRET-RT"\n}';
    const seen = new Promise<string>((res) => document.addEventListener("nava-error", (e) => {
      const d = (e as CustomEvent).detail as Error & { detail: string };
      if (e.target === el) res(`${d.message} ${d.detail}`);
    }));
    document.body.append(el);
    const detail = await seen;
    return { detail, shown: el.shadowRoot!.textContent };
  });
  expect(r.detail).not.toContain("SECRET");
  expect(r.shown).not.toContain("SECRET");
});

test("v2 security: no href-template renders a link that runs script or leaves the origin by accident", async ({ page }) => {
  await page.goto("/v2.html");
  for (const t of ["java\tscript:alert(1)", "\u0001javascript:alert(1)", "/\\evil.test/{record_id}", "\\\\evil.test/{record_id}"]) {
    await page.evaluate((tpl) => document.querySelector("#mine")!.setAttribute("href-template", tpl), t);
    await page.locator('#mine [part~="row"]').first().waitFor();
    const bad = await page.locator('#mine a[part~="row"]').evaluateAll((as) => as.map((a) => a as HTMLAnchorElement).filter((a) => a.origin !== location.origin).map((a) => a.href));
    expect(bad, JSON.stringify(t)).toEqual([]);
  }
});
