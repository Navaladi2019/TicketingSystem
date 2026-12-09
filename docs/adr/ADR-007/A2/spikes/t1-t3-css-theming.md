# Spike T1–T3: CSS theming of web components (TICK-1397, Technical Architect, 2026-12-09)

> Archived from the Technical Architect's round-1 critique of RFC-033 (`../critique/technical-architect-round1.md`). It settles TA-4, TA-5 and TA-6 and is the evidence for ADR-007-A2 A2-4 and A2-5. No CPU slot was needed (6 page loads).

**Verdict:** settled. CSP does not cover constructed sheets, `setProperty` resists breakout where concatenation does not, `:host` defaults hide the host page's theme, and `::part` needs `exportparts` to reach nested elements.
**Hypotheses (stated before running):** T1: a `:host` declaration of a token beats the host page's inherited `:root` value. T2: `::part` does not cross a nested shadow root without `exportparts`. T3: `style-src 'self'` does not block constructed sheets, concatenation allows breakout, and `setProperty` does not.
**Setup:** `playwright@1.65.2` (the version `widget/` pins), Chromium 159.0.8154.6, Firefox 159.0, WebKit 27.2, headless, Windows 11. Each page ran under two CSPs: the widget host fixture (`script-src 'self'; style-src 'self'`) and ADR-013 D4's console CSP.

**Raw results:** the same in all 3 engines and both CSPs, except for the exfil request.

| Probe | Result |
|---|---|
| T1 `:root` red vs `:host` default blue | blue (host theme lost) |
| T1 `:root` red vs `var(--x, blue)` fallback | red |
| T1 `nava-a.direct{green}` vs `:host` | green |
| T2 `::part(btn)`, nested, no `exportparts` | not applied (`rgb(0,0,0)`; WebKit `rgba(0,0,0,0.8)`) |
| T2 the same with `exportparts="btn"` | applied (red) |
| T3 concatenated value → rule count | 3 (breakout) |
| T3 `setProperty` with the same value | rule count 1, value `""` |
| T3 constructed sheets adopted under `style-src 'self'` | yes, 0 style violations |
| T3 `url(http://evil.test/…)` fetched, widget host CSP | **yes** (`/exfil-var`, `/exfil-concat`) |
| T3 the same under the console CSP (`img-src 'self' data:`) | none (blocked) |

**Rerun:** `npm i playwright@1.65.2 && node spike.mjs`. No CPU slot is needed: 6 page loads.

<details><summary>spike.mjs</summary>

```js
import { chromium, firefox, webkit } from "playwright";
const PAGE = `<!doctype html><html><head><link rel="stylesheet" href="/host.css"></head><body>
<nava-a id="a"></nava-a><nava-b id="b"></nava-b><nava-a id="c" class="direct"></nava-a>
<nava-outer id="o1"></nava-outer><nava-outer id="o2" exp></nava-outer>
<div id="bg">x</div><script type="module" src="/app.js"></script></body></html>`;
const HOST_CSS = `:root{--nava-color-text: rgb(255, 0, 0)}
nava-a.direct{--nava-color-text: rgb(0, 128, 0)}
nava-outer::part(btn){color: rgb(255, 0, 0)}`;
const APP = `
const s = (css) => { const x = new CSSStyleSheet(); x.replaceSync(css); return x; };
customElements.define("nava-a", class extends HTMLElement { constructor(){ super();
  const r = this.attachShadow({mode:"open"}); r.adoptedStyleSheets=[s(":host{--nava-color-text: rgb(0, 0, 255)} p{color:var(--nava-color-text)}")];
  r.innerHTML = "<p>t</p>"; }});
customElements.define("nava-b", class extends HTMLElement { constructor(){ super();
  const r = this.attachShadow({mode:"open"}); r.adoptedStyleSheets=[s("p{color:var(--nava-color-text, rgb(0, 0, 255))}")];
  r.innerHTML = "<p>t</p>"; }});
customElements.define("nava-inner", class extends HTMLElement { constructor(){ super();
  const r = this.attachShadow({mode:"open"}); r.innerHTML = '<button part="btn">b</button>'; }});
customElements.define("nava-outer", class extends HTMLElement { constructor(){ super();
  const r = this.attachShadow({mode:"open"});
  r.innerHTML = this.hasAttribute("exp") ? '<nava-inner exportparts="btn"></nava-inner>' : "<nava-inner></nava-inner>"; }});
const col = (el) => getComputedStyle(el).color;
const out = {};
out.T1_root_theme_vs_host_default = col(document.querySelector("#a").shadowRoot.querySelector("p"));
out.T1_root_theme_vs_fallback = col(document.querySelector("#b").shadowRoot.querySelector("p"));
out.T1_selector_on_element_vs_host_default = col(document.querySelector("#c").shadowRoot.querySelector("p"));
const btn = (id) => document.querySelector(id).shadowRoot.querySelector("nava-inner").shadowRoot.querySelector("button");
out.T2_part_nested_no_exportparts = col(btn("#o1"));
out.T2_part_nested_exportparts = col(btn("#o2"));
const evil = "red} #bg{background-image:url(http://evil.test/exfil-concat)} :root{--z:1";
const t1 = new CSSStyleSheet();
try { t1.replaceSync(":root{--nava-color-bg: " + evil + "}"); out.T3_concat_rules = t1.cssRules.length; } catch(e){ out.T3_concat_rules = "threw " + e; }
const t2 = new CSSStyleSheet(); t2.replaceSync(":root{}");
t2.cssRules[0].style.setProperty("--nava-color-bg", evil);
out.T3_setProperty_rules = t2.cssRules.length;
out.T3_setProperty_value = JSON.stringify(t2.cssRules[0].style.getPropertyValue("--nava-color-bg"));
const t3 = new CSSStyleSheet(); t3.replaceSync(":root{}");
t3.cssRules[0].style.setProperty("--nava-bg-img", "url(http://evil.test/exfil-var)");
document.adoptedStyleSheets = [t1, t3, s("#bg{display:block;width:10px;height:10px} #bg{border-image: none} body{background-image: var(--nava-bg-img)}")];
out.T3_constructed_allowed = document.adoptedStyleSheets.length === 3;
await new Promise(r => setTimeout(r, 800));
window.__out = out;`;
async function run(bt, csp) {
  const browser = await bt.launch(); const page = await browser.newPage();
  const exfil = []; const violations = [];
  page.on("console", (m) => { if (/Content Security Policy|CSP/i.test(m.text())) violations.push(m.text()); });
  await page.route("**/*", async (route) => {
    const p = new URL(route.request().url()).pathname;
    if (p.startsWith("/exfil")) { exfil.push(p); return route.fulfill({ status: 204 }); }
    const body = p === "/" ? PAGE : p === "/host.css" ? HOST_CSS : p === "/app.js" ? APP : "";
    const ct = p === "/" ? "text/html" : p.endsWith(".css") ? "text/css" : "text/javascript";
    return route.fulfill({ status: 200, body, headers: { "content-type": ct, "content-security-policy": csp } });
  });
  await page.goto("http://spike.test/");
  await page.waitForFunction(() => window.__out, null, { timeout: 10000 });
  const out = await page.evaluate(() => window.__out); await browser.close();
  return { ...out, exfil_requests: exfil.join(",") || "none", csp_violations: violations.length };
}
const CSPS = {
  widget_host_fixture: "script-src 'self'; style-src 'self'",
  console_adr013_d4: "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; connect-src 'self'",
};
for (const [name, bt] of [["chromium", chromium], ["firefox", firefox], ["webkit", webkit]])
  for (const [cn, csp] of Object.entries(CSPS)) console.log(name, cn, JSON.stringify(await run(bt, csp)));
```
</details>
