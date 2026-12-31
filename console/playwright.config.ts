import { defineConfig, devices } from "@playwright/test"

// TICK-1378 (PLAN-014 P14-06, ADR-013 D7): every journey in Chromium, Firefox and WebKit.
//   stub-*   the built console against a stub provider (e2e/stub-server.ts): needs only `npm run build`.
//            The guard suite (guards.spec.ts) and the P14-05 journeys (stub.spec.ts). The console job.
//   negative each guard turning red (guards-negative.spec.ts); one engine is enough to prove a checker.
//   canary   CI-C5, the field-mask canary on the production build against the stub (TICK-1379, e2e/canary/README.md).
//   canary-stack-*  the same walk on the real stack, every screen, three engines (TICK-1470, TICK-1389; the console_e2e stack case);
//            the canary-stack-red-* red paths run only after every green walk.
//   stack-*  the real stack: CONSOLE_URL and the seeded users (the console_e2e stack case), the S60 journey and the
//            CI-C8 cross-role journey (workspace-stack.spec.ts, TICK-1616) included.
//   s46-kit  the S46 acceptance kit's browser part (scripts/acceptance/s46.sh).
//   s47-kit  the S47 acceptance kit's browser part (scripts/acceptance/s47.sh).
//   s48-kit  the S48 acceptance kit's browser part (scripts/acceptance/s48.sh).
const ENGINES = [
  ["chromium", devices["Desktop Chrome"]],
  ["firefox", devices["Desktop Firefox"]],
  ["webkit", devices["Desktop Safari"]],
] as const

export default defineConfig({
  testDir: "e2e",
  forbidOnly: !!process.env.CI,
  reporter: [["list"], ["html", { open: "never" }]],
  use: { baseURL: process.env.CONSOLE_URL ?? "http://localhost:18080", trace: "retain-on-failure" },
  projects: [
    // 60 s: a journey signs in twice and runs axe at several states; WebKit under a full worker pool
    // needed up to ~35 s on a laptop (TICK-1378).
    ...ENGINES.map(([name, device]) => ({ name: `stub-${name}`, testMatch: /(guards|stub|portal-stub)\.spec\.ts/, timeout: 60_000, use: { ...device } })),
    // TICK-1453: sign-in on the Vite dev server (StrictMode on); one engine is enough.
    { name: "dev-server", testMatch: "dev-server.spec.ts", timeout: 60_000, use: { ...devices["Desktop Chrome"] } },
    { name: "negative", testMatch: /guards-(negative|close|body-canary|body-canary-gaps|body-canary-sent)\.spec\.ts/, use: { ...devices["Desktop Chrome"] } },
    // CI-C5 (ADR-013 D5): the production build (dist) against the stub stack; e2e/canary/README.md.
    { name: "canary", testMatch: /canary\/(?!real-stack)[^/]*\.spec\.ts/, use: { ...devices["Desktop Chrome"] } },
    // TICK-1470, TICK-1389: the same walk on the real stack, as the seeded requester and the masked admin, in each engine (each on its own canary type).
    // canary-stack-<engine> is the green walk; canary-stack-red-<engine> removes its engine's mask. Every red path waits for
    // all three green walks: the audit log lists every type in the tenant, so one engine's red path running beside another
    // engine's green walk shows the green walk the other type's unmasked entries (TICK-1389, ci:full 49179036460).
    ...ENGINES.map(([name, device]) => ({ name: `canary-stack-${name}`, testMatch: "canary/real-stack.spec.ts", grepInvert: /red path/, timeout: 300_000, use: { ...device } })),
    ...ENGINES.map(([name, device]) => ({
      name: `canary-stack-red-${name}`,
      testMatch: "canary/real-stack.spec.ts",
      grep: /red path/,
      dependencies: ENGINES.map(([n]) => `canary-stack-${n}`),
      timeout: 300_000,
      use: { ...device },
    })),
    // The theme journey changes tenant A's one stored theme, so only one engine runs it (engines run side by side);
    // Retry against the real route (workflow-retry-stack.spec.ts, TICK-1970) is the same call in every engine.
    ...ENGINES.map(([name, device]) => ({ name: `stack-${name}`, testMatch: name === "chromium" ? /(session|portal-stack|workspace-stack|category-stack|category-admin-stack|theme-stack|workflow-retry-stack).spec.ts/ : /(session|portal-stack|workspace-stack|category-stack|category-admin-stack).spec.ts/, timeout: 60_000, use: { ...device } })),
    // The S46 acceptance kit (scripts/acceptance/s46.sh runs it on a fresh stack; screenshots are evidence).
    { name: "s46-kit", testMatch: "s46-kit.spec.ts", timeout: 120_000, use: { ...devices["Desktop Chrome"] } },
    // The S47 acceptance kit (scripts/acceptance/s47.sh): the requester portal on a fresh stack.
    { name: "s47-kit", testMatch: "s47-kit.spec.ts", timeout: 120_000, use: { ...devices["Desktop Chrome"] } },
    // The S48 acceptance kit (scripts/acceptance/s48.sh): the fulfiller workspace on a fresh stack.
    { name: "s48-kit", testMatch: "s48-kit.spec.ts", timeout: 120_000, use: { ...devices["Desktop Chrome"] } },
    // The S49 acceptance kit (scripts/acceptance/s49.sh): the admin console on a fresh stack.
    { name: "s49-kit", testMatch: "s49-kit.spec.ts", timeout: 120_000, use: { ...devices["Desktop Chrome"] } },
    // The S76 acceptance kit (scripts/acceptance/s76.sh): the No group queue on a fresh stack with no routing workflow.
    { name: "s76-kit", testMatch: "s76-kit.spec.ts", timeout: 120_000, use: { ...devices["Desktop Chrome"] } },
    // The S87 acceptance kit (scripts/acceptance/s87.sh): the workflow builder on the real API. It draws, checks and publishes in one test.
    { name: "s87-kit", testMatch: "s87-kit.spec.ts", timeout: 240_000, use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 }, actionTimeout: 15_000 } },
    // The S89 acceptance kit (scripts/acceptance/s89.sh): the Workflows card and the run page on the real API.
    { name: "s89-kit", testMatch: "s89-kit.spec.ts", timeout: 180_000, use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 }, actionTimeout: 15_000 } },
    // The S88 acceptance kit (scripts/acceptance/s88.sh): Retry and the run diagram on the real API.
    { name: "s88-kit", testMatch: "s88-kit.spec.ts", timeout: 180_000, use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 }, actionTimeout: 15_000 } },
    // The S52 acceptance kit (scripts/acceptance/s52.sh): the branded portal and its Reopen and Cancel actions.
    { name: "s52-kit", testMatch: "s52-kit.spec.ts", timeout: 120_000, use: { ...devices["Desktop Chrome"] } },
    // The S58 acceptance kit (scripts/acceptance/s58.sh), the same way.
    { name: "s58-kit", testMatch: "s58-kit.spec.ts", timeout: 120_000, use: { ...devices["Desktop Chrome"] } },
    // The S67 acceptance kit (scripts/acceptance/s67.sh): the suspended notice against the real API. Up to 45 s of it waits for a list refresh.
    { name: "s67-kit", testMatch: "s67-kit.spec.ts", timeout: 180_000, use: { ...devices["Desktop Chrome"] } },
    // The S55 acceptance kit (docs/acceptance/S55/README.md): the Access tab as two admins, after sh docs/acceptance/S55/run-seed.sh.
    { name: "s55-kit", testMatch: "s55-kit.spec.ts", timeout: 120_000, use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } },
    // The S57 acceptance kit (docs/acceptance/S57/README.md): `npm run dev:drafts` against a fresh stack.
    { name: "s57-kit", testMatch: "s57-kit.spec.ts", timeout: 120_000, use: { ...devices["Desktop Chrome"], viewport: { width: 1440, height: 900 } } },
  ],
})
