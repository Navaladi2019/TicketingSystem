// The S51 sample site's server (TICK-1409). Static files only, Node's standard library, no npm install.
//
// It serves the sample site on its own origin (default http://localhost:5174), a different origin from the platform,
// with the strict host CSP
//   Content-Security-Policy: script-src 'self' <platform origin>; style-src 'self'
// The platform origin is in script-src only because the v2 module is loaded from the platform's /embed/v2/.
//
// Pages:
//   /                 plain HTML: <nava-my-requests>, <nava-raise>, <nava-request> on incident (app.js), brand theme
//   /v1-names.html    the same page themed only with v1's --nava-* names
//   /react.html  /angular.html  /vue.html  /svelte.html
//                     the S1 framework hosts (widget/e2e/hosts/dist/) against the same stack (framework.js)
// The v2 <script> tag is written from the platform's GET /embed/v2/manifest.json: the newest version, its sha384
// integrity and crossorigin="anonymous".
//
//   PORT          listen port (default 5174)
//   PLATFORM_URL  the platform (nava-core) origin (default http://localhost:18080)
//   CONFIG        the site's config.json (default .s51-kit/config.json at the repository root), written by
//                 tools/setup.mjs. Public values only: the client is public and has no secret.
// It listens on 127.0.0.1 and ::1 only.
import { createServer } from "node:http";
import { readFileSync, existsSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const repo = join(here, "..", "..", "..", "..");
const hostApp = join(repo, "examples", "host-app");
const hostsDist = join(repo, "widget", "e2e", "hosts", "dist");
const PORT = Number(process.env.PORT || 5174);
const PLATFORM_URL = (process.env.PLATFORM_URL || "http://localhost:18080").replace(/\/+$/, "");
const CONFIG = process.env.CONFIG || join(repo, ".s51-kit", "config.json");
export const FRAMEWORKS = ["react", "angular", "vue", "svelte"];
export const hostCsp = (origin) => `script-src 'self' ${origin}; style-src 'self'`;
const CSP = hostCsp(new URL(PLATFORM_URL).origin);

/** Files served as they are: [path on disk, content type]. */
const FILES = {
  "/app.js": [join(here, "app.js"), "text/javascript"],
  "/signin.js": [join(here, "signin.js"), "text/javascript"],
  "/framework.js": [join(here, "framework.js"), "text/javascript"],
  "/site.css": [join(here, "site.css"), "text/css"],
  "/theme.css": [join(here, "theme.css"), "text/css"],
  "/v1-names.css": [join(here, "v1-names.css"), "text/css"],
  "/pkce.js": [join(hostApp, "pkce.js"), "text/javascript"],
  "/csp-log.js": [join(hostApp, "csp-log.js"), "text/javascript"],
};
for (const fw of FRAMEWORKS) FILES[`/hosts/${fw}.js`] = [join(hostsDist, `${fw}.js`), "text/javascript"];

const escapeAttr = (s) => String(s).replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;");

/** The v2 module's script tag from the platform's manifest; read on every page load (it is small). */
export async function widgetTag(platformUrl = PLATFORM_URL, fetchFn = fetch) {
  // Server side only: Node may resolve localhost to ::1 alone while the platform listens on 127.0.0.1.
  const r = await fetchFn(`${platformUrl.replace(/^http:\/\/localhost(?=[:/]|$)/, "http://127.0.0.1")}/embed/v2/manifest.json`, { cache: "no-store" });
  if (!r.ok) throw new Error(`GET ${platformUrl}/embed/v2/manifest.json answered HTTP ${r.status}`);
  const m = await r.json();
  const versions = Array.isArray(m.versions) ? m.versions : [];
  const v = versions[versions.length - 1];
  if (!v || !v.file || !String(v.integrity).startsWith("sha384-")) throw new Error("the platform's v2 manifest has no version with a sha384 integrity: was nava-core built with the widget?");
  return `<script type="module" src="${escapeAttr(`${platformUrl}/embed/v2/${encodeURIComponent(v.file)}`)}" integrity="${escapeAttr(v.integrity)}" crossorigin="anonymous"></script>`;
}

/** A framework page: the brand theme, the v2 module, and framework.js, which signs in and then loads the host bundle. */
export function frameworkPage(fw, tag) {
  const nav = ["<a href=\"/\">Plain HTML</a>", "<a href=\"/v1-names.html\">v1 variable names</a>"]
    .concat(FRAMEWORKS.map((f) => `<a href="/${f}.html"${f === fw ? " aria-current=\"page\"" : ""}>${f[0].toUpperCase()}${f.slice(1)}</a>`)).join(" ");
  return `<!doctype html>
<html lang="en" class="brand">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>Acme Corp support (S51 sample site, ${fw})</title>
  <script src="/csp-log.js"></script>
  <link rel="stylesheet" href="/site.css">
  <link rel="stylesheet" href="/theme.css">
  ${tag}
  <script type="module" src="/framework.js"></script>
</head>
<body data-fw="${fw}">
  <header><strong>Acme Corp support</strong> <span class="tag">S51 sample site · ${fw}</span> <span id="who"></span></header>
  <nav class="pages">${nav}</nav>
  <main>
    <p id="host-error" role="alert" hidden></p>
    <div id="app"></div>${fw === "angular" ? "<app-root></app-root>" : ""}
  </main>
</body>
</html>
`;
}

function send(res, status, type, body) {
  res.writeHead(status, { "Content-Type": type, "Content-Security-Policy": CSP, "Cache-Control": "no-store", "X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer" });
  res.end(body);
}

async function handle(req, res) {
  const url = new URL(req.url ?? "/", "http://localhost");
  if (req.method !== "GET" && req.method !== "HEAD") return send(res, 405, "text/plain", "method not allowed");
  const page = url.pathname === "/" ? "index.html" : url.pathname === "/v1-names.html" ? "v1-names.html" : "";
  const fw = FRAMEWORKS.find((f) => url.pathname === `/${f}.html`);
  if (page || fw) {
    let tag;
    try {
      tag = await widgetTag();
    } catch (e) {
      return send(res, 502, "text/plain; charset=utf-8", `S51 sample site: ${e instanceof Error ? e.message : e}`);
    }
    const html = fw ? frameworkPage(fw, tag) : readFileSync(join(here, page), "utf8").replace("<!--WIDGET-->", tag);
    return send(res, 200, "text/html; charset=utf-8", html);
  }
  if (url.pathname === "/config.json") {
    if (!existsSync(CONFIG)) return send(res, 503, "text/plain; charset=utf-8", `S51 sample site: no ${CONFIG}; run node docs/acceptance/S51/tools/setup.mjs first`);
    return send(res, 200, "application/json", readFileSync(CONFIG));
  }
  const f = FILES[url.pathname];
  if (f) {
    if (!existsSync(f[0])) return send(res, 404, "text/plain; charset=utf-8", `S51 sample site: ${f[0]} is missing${url.pathname.startsWith("/hosts/") ? ": run npm --prefix widget run s1:build" : ""}`);
    return send(res, 200, f[1], readFileSync(f[0]));
  }
  return send(res, 404, "text/plain", "not found");
}

if (process.argv[1] && pathToFileURL(process.argv[1]).href === import.meta.url) {
  const listener = (req, res) => handle(req, res).catch((e) => { if (!res.headersSent) send(res, 500, "text/plain", String(e)); });
  createServer(listener).listen(PORT, "127.0.0.1", () => console.log(`S51 sample site on http://localhost:${PORT} (platform ${PLATFORM_URL}, config ${CONFIG})`));
  createServer(listener).on("error", () => {}).listen(PORT, "::1");
}
