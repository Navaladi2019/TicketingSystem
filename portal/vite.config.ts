import { fileURLToPath } from "node:url"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig } from "vite"

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url))

// The support page of outside users (ADR-017 D6). nava-portal serves the build under /portal/.
export default defineConfig({
  base: "/portal/",
  plugins: [react(), tailwindcss()],
  resolve: {
    alias: {
      // "@/" is @nava/ui's own source; the SDK and forms-core are consumed from source.
      "@": here("../ui/src"),
      "@nava/sdk": here("../sdk/ts/src/index.ts"),
      "@nava/forms-core": here("../forms-core/src/index.ts"),
    },
  },
  // Never inline a font or worker as a data: URL: the policy allows only this address.
  build: { outDir: "dist", emptyOutDir: true, sourcemap: false, assetsInlineLimit: 0 },
  worker: { format: "es" },
  // The development proxy of compose.portal.yaml: a tenant's address picks the tenant, so keep the Host.
  server: { port: 5174, proxy: { "/api": "http://127.0.0.1:18083", "^/portal/(config|puzzle|code|logout|sso)": "http://127.0.0.1:18083" } },
})
