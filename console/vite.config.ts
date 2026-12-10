import { fileURLToPath } from "node:url"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig } from "vite"

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url))

// BUILD_ID reaches the page only through /console/config.json (served by nava-core); the dev server
// has no such file, so src/auth/oidc.ts also accepts a config from the dev proxy below.
// `vite build --mode canary` is the e2e canary build (ADR-013 D5, TICK-1379): it adds the test-only
// route of src/canary/ and writes to dist-canary/, never to dist/, which task console:embed copies.
// Every other mode compiles __NAVA_CANARY__ to false, so the route is dead code and is dropped;
// e2e/canary/canary.spec.ts and consolebundle.Check both fail if it is not.
// `vite build --mode drafts` (S57, TICK-1443) is the drafts build: .env.drafts sets VITE_NAVA_DRAFTS, so
// src/main.tsx loads src/drafts/ through a dynamic import, and it writes to dist-drafts/, never to dist/.
// Every other mode leaves VITE_NAVA_DRAFTS unset, so the import is dead code and the release bundle has no
// trace of drafts; scripts/check-no-drafts.mjs (task console-drafts-check) proves it in CI.
const DEV_TARGET = process.env.NAVA_DEV_TARGET ?? "http://127.0.0.1:18080"

export default defineConfig(({ mode }) => ({
  define: {
    __NAVA_CANARY__: JSON.stringify(mode === "canary"),
    // Only `--mode drafts` may see the flag: a VITE_NAVA_DRAFTS in the shell or a .env must not put drafts in a release build.
    ...(mode === "drafts" ? {} : { "import.meta.env.VITE_NAVA_DRAFTS": "undefined" }),
  },
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      // "@/" inside @nava/ui source is ui/src; the console's own code uses "~/".
      "~": here("./src"),
      "@": here("../ui/src"),
      // The SDK is consumed from source so the console build does not depend on `npm run build -w @nava/sdk`.
      "@nava/sdk": here("../sdk/ts/src/index.ts"),
      "@nava/forms-core": here("../forms-core/src/index.ts"),
    },
  },
  build: { outDir: mode === "canary" ? "dist-canary" : mode === "drafts" ? "dist-drafts" : "dist", emptyOutDir: true, sourcemap: false,
    // Drafts chunks live under assets/drafts/, so the CI check can name them (TICK-1444).
    rollupOptions: { output: { chunkFileNames: (c) => (c.moduleIds.some((m) => m.includes("/src/drafts/")) ? "assets/drafts/[name]-[hash].js" : "assets/[name]-[hash].js") } },
  },
  // 127.0.0.1, not localhost: where Node resolves localhost to ::1 first, the proxy got ECONNREFUSED, because the
  // compose stack publishes IPv4 only (TICK-1453). NAVA_DEV_TARGET lets e2e/dev-server.spec.ts point it at a stub.
  server: { port: 5173, proxy: { "/api": DEV_TARGET, "/console/config.json": DEV_TARGET } },
}))
