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
export default defineConfig(({ mode }) => ({
  define: { __NAVA_CANARY__: JSON.stringify(mode === "canary") },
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
  build: { outDir: mode === "canary" ? "dist-canary" : "dist", emptyOutDir: true, sourcemap: false },
  server: { port: 5173, proxy: { "/api": "http://localhost:18080", "/console/config.json": "http://localhost:18080" } },
}))
