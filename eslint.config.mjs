// CI-C2 (ADR-013 D1, D2): import boundary and no direct network access in the browser packages.
import tseslint from "typescript-eslint"

// The agent bridge is a new control surface: parked until Epic 27's Security review.
const AGENT = { regex: "^@ui-sdk/[^/]+/(agent|observe)(/|$)", message: "The UI SDK agent bridge is banned (ADR-013 D1)." }
const AXIOS = { regex: "^axios(/|$)", message: "Call the platform through @nava/sdk (ADR-013 D2)." }
const UI_SDK = { regex: "^@ui-sdk/", message: "Only ui/ imports @ui-sdk/*; import from @nava/ui (ADR-013 D1)." }
const NETWORK = ["fetch", "XMLHttpRequest", "WebSocket", "EventSource"]
const message = "Call the platform through @nava/sdk (ADR-013 D2)."

export default [
  { ignores: ["**/dist/**", "**/node_modules/**", "**/playwright-report/**", "**/test-results/**"] },
  {
    files: ["{ui,console,forms-core}/**/*.{ts,tsx,js,jsx,mjs}"],
    languageOptions: { parser: tseslint.parser },
    // Vendored files carry disable comments for rules we do not load.
    linterOptions: { reportUnusedDisableDirectives: "off" },
    plugins: { "@typescript-eslint": tseslint.plugin },
    rules: {
      "no-restricted-imports": ["error", { patterns: [UI_SDK, AGENT, AXIOS] }],
      "no-restricted-globals": ["error", ...NETWORK.map((name) => ({ name, message }))],
      "no-restricted-properties": [
        "error",
        ...["window", "globalThis", "self"].flatMap((object) => NETWORK.map((property) => ({ object, property, message }))),
        { object: "navigator", property: "sendBeacon", message },
      ],
    },
  },
  {
    files: ["ui/**/*.{ts,tsx,js,jsx,mjs}"],
    rules: { "no-restricted-imports": ["error", { patterns: [AGENT, AXIOS] }] },
  },
]
