// The CI-E9 fixture (TICK-836): every test page is watched for CSP violations, through the
// page's securitypolicyviolation listener (e2e/page/csp-watch.js) and the browser console, and
// a test fails after its body when either saw one.
import { test as base, expect, type Page } from "@playwright/test";

export interface Watched {
  csp: Array<{ directive: string; blocked: string; sample: string; source: string }>;
  navaErrors: Array<{ status: number; code: string; detail: string }>;
  navaCreated: Array<{ id: string; number: string }>;
}

/** What the page's watcher recorded so far. */
export async function watched(page: Page): Promise<Watched> {
  return page.evaluate(() => {
    const w = window as unknown as { __csp?: Watched["csp"]; __navaErrors?: Watched["navaErrors"]; __navaCreated?: Watched["navaCreated"] };
    return { csp: w.__csp ?? [], navaErrors: w.__navaErrors ?? [], navaCreated: w.__navaCreated ?? [] };
  });
}

const CSP_CONSOLE = /content[- ]security[- ]policy|securitypolicyviolation|refused to (apply|execute|load)/i;

export const test = base.extend<{ cspConsole: string[]; strictCsp: void }>({
  cspConsole: async ({ page }, use) => {
    const seen: string[] = [];
    page.on("console", (m) => {
      if (CSP_CONSOLE.test(m.text())) seen.push(`${m.type()}: ${m.text()}`);
    });
    await use(seen);
  },
  // Auto: runs for every test unless the test opts out with test.use({ strictCsp: [..., { auto: false }] }).
  strictCsp: [
    async ({ page, cspConsole }, use, info) => {
      await use();
      if (info.annotations.some((a) => a.type === "csp-canary")) return;
      const w = page.url().startsWith("http") ? await watched(page).catch(() => undefined) : undefined;
      expect(w?.csp ?? [], "CI-E9: securitypolicyviolation events under script-src 'self'; style-src 'self'").toEqual([]);
      expect(cspConsole, "CI-E9: CSP messages on the console").toEqual([]);
    },
    { auto: true },
  ],
});

export { expect };

/** The widget's shadow-root part, located by its part name (Playwright pierces open shadow roots). */
export const part = (page: Page, name: string) => page.locator(`nava-records [part~="${name}"]`);
