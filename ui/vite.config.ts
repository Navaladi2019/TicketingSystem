import { fileURLToPath } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

// ui/ is a source package: the only thing it builds is the CSP gallery page (e2e/app).
export default defineConfig({
  root: "e2e/app",
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  build: { outDir: "../../dist", emptyOutDir: true },
});
