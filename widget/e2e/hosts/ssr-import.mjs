// Spike S1, SSR half: importing the v2 module where there is no DOM, or only a partial one, must not throw (TA-C1),
// and a server renderer must be able to render a tree holding the custom tags. Next.js, Nuxt and Angular SSR run on Node
// with exactly these conditions (no `HTMLElement`, or a DOM shim such as domino with no `customElements`).
// Usage: node e2e/hosts/ssr-import.mjs <path-to-module> [more modules...]
import { spawnSync } from "node:child_process";
import { createRequire } from "node:module";
import { pathToFileURL } from "node:url";
import { resolve } from "node:path";

const modules = process.argv.slice(2).map((m) => pathToFileURL(resolve(m)).href);
if (modules.length === 0) throw new Error("pass the module path(s)");
const here = new URL(".", import.meta.url);
const variants = {
  "bare Node (Next.js / Nuxt server bundle)": "",
  "document stub, no HTMLElement (partial shim)": "globalThis.document = { createElement() { throw new Error('no DOM'); } }; globalThis.window = globalThis;",
  "HTMLElement without customElements (domino-style shim, Angular SSR)": "globalThis.HTMLElement = class {}; globalThis.document = {}; globalThis.window = globalThis;",
};
let failed = 0;
for (const url of modules) {
  for (const [name, setup] of Object.entries(variants)) {
    const code = `${setup}\nawait import(${JSON.stringify(url)});\nif (typeof customElements !== "undefined") throw new Error("unexpected registry");`;
    const r = spawnSync(process.execPath, ["--input-type=module", "-e", code], { encoding: "utf8" });
    const ok = r.status === 0;
    if (!ok) failed++;
    console.log(`${ok ? "PASS" : "FAIL"}  ${url.split("/").slice(-2).join("/")}  ${name}${ok ? "" : "\n" + r.stderr}`);
  }
}

// A server renderer rendering the custom tags (React 19 and Vue 3), with the module imported in the same process.
const require = createRequire(import.meta.url);
await import(modules[0]);
const { renderToString } = await import(pathToFileURL(require.resolve("react-dom/server")).href);
const React = require("react");
const html = renderToString(React.createElement("nava-my-requests", { entity: "ticket", "base-url": "https://api.test" }));
if (!html.includes("<nava-my-requests")) { failed++; console.log("FAIL  react-dom/server did not render the tag", html); } else console.log("PASS  react-dom/server renders <nava-my-requests> with the module imported");
const { renderToString: vueRender } = await import(pathToFileURL(require.resolve("@vue/server-renderer")).href);
const { createSSRApp, h } = await import(pathToFileURL(require.resolve("vue")).href);
const app = createSSRApp({ render: () => h("nava-raise", { entity: "ticket" }) });
app.config.compilerOptions.isCustomElement = (t) => t.startsWith("nava-");
const vhtml = await vueRender(app);
if (!vhtml.includes("<nava-raise")) { failed++; console.log("FAIL  vue server renderer did not render the tag", vhtml); } else console.log("PASS  @vue/server-renderer renders <nava-raise> with the module imported");
void here;
process.exit(failed ? 1 : 0);
