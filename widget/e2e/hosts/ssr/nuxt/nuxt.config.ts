import { fileURLToPath } from "node:url";
export default defineNuxtConfig({
  ssr: true,
  alias: { "@nava/records-widget/v2": fileURLToPath(new URL("../../../../dist/v2.js", import.meta.url)) },
  telemetry: false,
  compatibilityDate: "2025-01-01",
  vue: { compilerOptions: { isCustomElement: (tag: string) => tag.startsWith("nava-") } },
  routeRules: { "/": { ssr: true } },
});
