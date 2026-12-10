import { fileURLToPath } from "node:url"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { playwright } from "@vitest/browser-playwright"
import { defineConfig } from "vitest/config"

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url))

// Projects extend this file, so plugins and aliases are declared once.
export default defineConfig({
  define: { __NAVA_CANARY__: "false" },
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "~": here("./src"), "@": here("../ui/src"), "@nava/sdk": here("../sdk/ts/src/index.ts"), "@nava/forms-core": here("../forms-core/src/index.ts") } },
  test: {
    projects: [
      // Logic with no DOM: the session state machine, formatting, the storage scan.
      { extends: true, test: { name: "unit", environment: "node", include: ["test/unit/**/*.test.ts"] } },
      // Screens and shared states in a real browser (Vitest browser mode, ADR-013 D7).
      {
        extends: true,
        test: {
          name: "component",
          include: ["test/component/**/*.test.tsx"],
          browser: { enabled: true, headless: true, provider: playwright(), instances: [{ browser: "chromium" }], viewport: { width: 1280, height: 800 } },
        },
      },
    ],
  },
})
