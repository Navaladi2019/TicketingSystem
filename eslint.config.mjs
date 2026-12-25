// CI-C2 (ADR-013 D1, D2): import boundary and no direct network access in the browser packages.
import tseslint from "typescript-eslint"

// The agent bridge is a new control surface: parked until Epic 27's Security review.
const AGENT = { regex: "^@ui-sdk/[^/]+/(agent|observe)(/|$)", message: "The UI SDK agent bridge is banned (ADR-013 D1)." }
const AXIOS = { regex: "^axios(/|$)", message: "Call the platform through @nava/sdk (ADR-013 D2)." }
const UI_SDK = { regex: "^@ui-sdk/", message: "Only ui/ imports @ui-sdk/*; import from @nava/ui (ADR-013 D1)." }
const NETWORK = ["fetch", "XMLHttpRequest", "WebSocket", "EventSource"]
const message = "Call the platform through @nava/sdk (ADR-013 D2)."
// stylelint only sees .css: this covers Tailwind arbitrary values and inline styles in scripts.
// esquery drops backslashes in selector regexes, so no backslash escapes here.
const COLOUR = "/#[0-9a-fA-F]{3,8}(?![0-9a-zA-Z_])|(^|[^a-zA-Z])(rgb|hsl|oklch)a?[(]/"
const colourMessage = "Use a --nava-* token; colour literals belong in @nava/tokens (tokens/src/nava.tokens.json)."
// ADR-013 D6: no literal user-facing strings in components; labels come from console/src/i18n/en.json.
// Attribute names that carry text a user reads or a screen reader speaks.
const TEXT_ATTRIBUTES = "/^(aria-label|aria-description|aria-roledescription|aria-placeholder|aria-valuetext|title|placeholder|alt|label)$/"
const literalMessage = "No literal strings in components: add a message to console/src/i18n/en.json (ADR-013 D6)."
const LITERALS = [
  { selector: "JSXText[value=/[A-Za-z]/]", message: literalMessage },
  { selector: "JSXExpressionContainer > Literal[value=/[A-Za-z]/]", message: literalMessage },
  { selector: `JSXAttribute[name.name=${TEXT_ATTRIBUTES}] > Literal`, message: literalMessage },
]

export default [
  { ignores: ["**/dist/**", "**/dist-canary/**", "**/dist-drafts/**", "**/node_modules/**", "**/playwright-report/**", "**/test-results/**", "**/.next/**", "**/.nuxt/**", "**/.output/**", "widget/e2e/hosts/build/**"] },
  {
    files: ["{ui,console,operator-console,portal,forms-core}/**/*.{ts,tsx,js,jsx,mjs}"],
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
  {
    files: ["{ui,console,operator-console,portal}/**/*.{ts,tsx,js,jsx,mjs}"],
    // The gate tests hold the banned literals on purpose.
    ignores: ["ui/test/**"],
    rules: {
      "no-restricted-syntax": [
        "error",
        { selector: `Literal[value=${COLOUR}]`, message: colourMessage },
        { selector: `TemplateElement[value.raw=${COLOUR}]`, message: colourMessage },
      ],
    },
  },
  {
    // Components of the console and the vendored @nava/ui: strings come from the catalog. The gallery
    // page and the tests are not product UI.
    files: ["{ui,console,operator-console,portal}/src/**/*.tsx"],
    rules: {
      "no-restricted-syntax": [
        "error",
        { selector: `Literal[value=${COLOUR}]`, message: colourMessage },
        { selector: `TemplateElement[value.raw=${COLOUR}]`, message: colourMessage },
        ...LITERALS,
      ],
    },
  },
  {
    // CI-C2 (TICK-1377): the OIDC module is the one place in console/ that may call the network:
    // /console/config.json and Keycloak's token endpoint. Everything else goes through @nava/sdk.
    files: ["console/src/auth/oidc.ts", "operator-console/src/auth/oidc.ts"],
    // Only bare `fetch` is allowed there: XMLHttpRequest, WebSocket, EventSource, window.fetch and
    // sendBeacon stay banned.
    rules: { "no-restricted-globals": ["error", ...NETWORK.filter((name) => name !== "fetch").map((name) => ({ name, message }))] },
  },
  {
    // ADR-013 D1: forms-core is framework-free: no React, DOM or UI SDK, and no platform client.
    files: ["forms-core/**/*.{ts,tsx,js,jsx,mjs}"],
    rules: {
      "no-restricted-imports": ["error", { patterns: [UI_SDK, AGENT, AXIOS,
        { regex: "^(react|react-dom|@nava/ui|@nava/sdk)(/|$)", message: "forms-core is framework-free: no React, UI or SDK import (ADR-013 D1)." }] }],
      "no-restricted-globals": ["error", ...NETWORK.map((name) => ({ name, message })),
        ...["document", "window", "HTMLElement", "Element", "Node", "navigator"].map((name) => ({ name, message: "forms-core has no DOM access (ADR-013 D1)." }))],
    },
  },
  // D1 "only ui/ imports @ui-sdk/*": hoisting lets these resolve it too. No network ban: the SDK uses fetch.
  {
    files: ["{widget,sdk/ts}/src/**/*.ts"],
    languageOptions: { parser: tseslint.parser },
    linterOptions: { reportUnusedDisableDirectives: "off" },
    rules: { "no-restricted-imports": ["error", { patterns: [UI_SDK, AGENT] }] },
  },
]
