// The CI-E9 fixture (TICK-836): every test page is watched for CSP violations, through the
// page's securitypolicyviolation listener (e2e/page/csp-watch.js) and the browser console, and
// a test fails after its body when either saw one. It cannot pass vacuously: the teardown also
// fails when the page's watcher is not armed (csp-watch.js not loaded, page never navigated,
// page gone), and when any document the page loaded was not served with exactly the CI-E9 CSP.
import { test as base, expect, type Page } from "@playwright/test";

/** The host CSP of CI-E9, exactly as e2e/server.mjs sends it. */
export const CI_E9_CSP = "script-src 'self'; style-src 'self'";

export interface Watched {
  csp: Array<{ directive: string; blocked: string; sample: string; source: string }>;
  navaErrors: Array<{ status: number; code: string; detail: string }>;
  navaCreated: Array<{ id: string; number: string }>;
}

/** What the page's watcher recorded so far, or undefined when the watcher is not armed on this page. */
export async function watched(page: Page): Promise<Watched | undefined> {
  return page.evaluate(() => {
    const w = window as unknown as { __csp?: unknown; __navaErrors?: unknown; __navaCreated?: unknown };
    if (!Array.isArray(w.__csp) || !Array.isArray(w.__navaErrors) || !Array.isArray(w.__navaCreated)) return undefined;
    return { csp: w.__csp, navaErrors: w.__navaErrors, navaCreated: w.__navaCreated } as Watched;
  });
}

/** Like watched(), for test bodies: fails the test when the watcher is not armed. */
export async function armed(page: Page): Promise<Watched> {
  const w = await watched(page);
  expect(w, "CI-E9: CSP watcher not armed").toBeDefined();
  return w!;
}

const CSP_CONSOLE = /content[- ]security[- ]policy|securitypolicyviolation|refused to (apply|execute|load)/i;

export const test = base.extend<{ cspConsole: string[]; documents: Array<Promise<{ url: string; csp: string | undefined }>>; strictCsp: void }>({
  cspConsole: async ({ page }, use) => {
    const seen: string[] = [];
    page.on("console", (m) => {
      if (CSP_CONSOLE.test(m.text())) seen.push(`${m.type()}: ${m.text()}`);
    });
    await use(seen);
  },
  // Every main-frame document response (each goto), with the CSP header it was served with.
  documents: async ({ page }, use) => {
    const docs: Array<Promise<{ url: string; csp: string | undefined }>> = [];
    page.on("response", (r) => {
      if (r.request().isNavigationRequest() && r.frame() === page.mainFrame()) {
        docs.push(r.allHeaders().then((h) => ({ url: r.url(), csp: h["content-security-policy"] })));
      }
    });
    await use(docs);
  },
  strictCsp: [
    async ({ page, cspConsole, documents }, use, info) => {
      await use();
      const docs = await Promise.all(documents);
      expect(docs.length, "CI-E9: the test loaded no document").toBeGreaterThan(0);
      for (const d of docs) expect(d.csp, `CI-E9: CSP of ${d.url}`).toBe(CI_E9_CSP);
      const w = await watched(page);
      expect(w, "CI-E9: CSP watcher not armed").toBeDefined();
      // The canary expects its own violation and asserts it in its body.
      if (info.annotations.some((a) => a.type === "csp-canary")) return;
      expect(w!.csp, "CI-E9: securitypolicyviolation events under script-src 'self'; style-src 'self'").toEqual([]);
      expect(cspConsole, "CI-E9: CSP messages on the console").toEqual([]);
    },
    { auto: true },
  ],
});

export { expect };

/** The widget's shadow-root part, located by its part name (Playwright pierces open shadow roots). */
export const part = (page: Page, name: string) => page.locator(`nava-records [part~="${name}"]`);
