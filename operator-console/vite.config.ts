import { fileURLToPath } from "node:url"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import { defineConfig } from "vite"

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url))

// The app reads its issuer and client id at run time from /operator-console/config.json, which nava-onboard serves
// (internal/consolebundle/operatorbundle). The dev server proxies it, and the API, to NAVA_DEV_TARGET.
// Every build output under assets/ is <name>-<hash>.<ext>: operator-console-hashed checks it (go run ./tools/ci/consoleembed -check-hashed).
const DEV_TARGET = process.env.NAVA_DEV_TARGET ?? "http://127.0.0.1:18082"

export default defineConfig({
  plugins: [react(), tailwindcss()],
  resolve: {
    // "@/" inside @nava/ui source is ui/src; this app's own code uses "~/".
    alias: { "~": here("./src"), "@": here("../ui/src") },
  },
  build: { outDir: "dist", emptyOutDir: true, sourcemap: false },
  server: { port: 5174, proxy: { "/api": DEV_TARGET, "/operator-console/config.json": DEV_TARGET } },
})
