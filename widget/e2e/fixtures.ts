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

/**
 * The cross-origin host's CSP (TICK-838): the sample host (examples/host-app/server.mjs) loads the
 * widget from the platform URL, so script-src names that one origin besides 'self'. Still no
 * 'unsafe-inline', 'unsafe-eval' or nonce: an inline script or style is still a violation.
 */
export const hostCsp = (platformOrigin: string) => `script-src 'self' ${platformOrigin}; style-src 'self'`;

export const test = base.extend<{ expectedCsp: string; cspConsole: string[]; documents: Array<Promise<{ url: string; csp: string | undefined }>>; strictCsp: void }>({
  // The exact CSP every document must be served with; the cross-origin specs override it.
  expectedCsp: [CI_E9_CSP, { option: true }],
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
    async ({ page, cspConsole, documents, expectedCsp }, use, info) => {
      await use();
      // A test that skipped itself loaded nothing to check.
      if (info.status === "skipped") return;
      const docs = await Promise.all(documents);
      expect(docs.length, "CI-E9: the test loaded no document").toBeGreaterThan(0);
      // Only the host's own documents (the project's baseURL origin): a sign-in through the
      // identity provider's pages is not the host page.
      const origin = new URL(String(info.project.use.baseURL)).origin;
      const host = docs.filter((d) => new URL(d.url).origin === origin);
      expect(host.length, "CI-E9: the test loaded no host document").toBeGreaterThan(0);
      for (const d of host) {
        expect(d.csp, `CI-E9: CSP of ${d.url}`).toBe(expectedCsp);
        // Belt and braces for a future expectedCsp: never a relaxation.
        expect(d.csp, `CI-E9: CSP of ${d.url} relaxes the policy`).not.toMatch(/'unsafe-|'nonce-|'sha(256|384|512)-|'strict-dynamic'/);
      }
      const w = await watched(page);
      expect(w, "CI-E9: CSP watcher not armed").toBeDefined();
      // The canary expects its own violation and asserts it in its body.
      if (info.annotations.some((a) => a.type === "csp-canary")) return;
      expect(w!.csp, `CI-E9: securitypolicyviolation events under ${expectedCsp}`).toEqual([]);
      expect(cspConsole, "CI-E9: CSP messages on the console").toEqual([]);
    },
    { auto: true },
  ],
});

export { expect };

/** The widget's shadow-root part, located by its part name (Playwright pierces open shadow roots). */
export const part = (page: Page, name: string) => page.locator(`nava-records [part~="${name}"]`);
