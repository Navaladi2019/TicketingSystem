// The S26 sample host app's server (TICK-838). Static files only, no dependencies.
//
// It serves the host page on its own origin (default http://localhost:5174), a different origin
// from the platform, with the strict host CSP
//   Content-Security-Policy: script-src 'self' <platform origin>; style-src 'self'
// The platform origin is in script-src only because the widget is loaded from the platform URL
// (S26 criterion 5); there is no 'unsafe-inline', no 'unsafe-eval' and no nonce, so any inline
// script or style the widget added would be a violation.
//
// The widget's <script> tag is written from the platform's GET /embed/v1/manifest.json: the
// newest version (or WIDGET_VERSION), with its sha384 integrity and crossorigin="anonymous", so
// the browser refuses a file that does not match the published hash.
//
//   PORT          listen port (default 5174)
//   PLATFORM_URL  the platform (nava-core) origin (default http://localhost:18080)
//   CONFIG        the host's config.json (default ./config.json next to this file):
//                 platform_url, issuer, client_id, redirect_uri, entity, create_entity, tenants
//                 [{id, label, pair}], where pair is the GET /api/v1/embedding-clients/<client>
//                 answer. It holds public values only (no secret: the client is public).
//   WIDGET_VERSION pin a manifest version instead of the newest.
//
// It listens on 127.0.0.1 and ::1, so http://localhost:5174 works whichever the browser picks,
// and nothing else on the network can reach it.
import { createServer } from "node:http";
import { readFileSync } from "node:fs";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const here = dirname(fileURLToPath(import.meta.url));
const PORT = Number(process.env.PORT || 5174);
const PLATFORM_URL = (process.env.PLATFORM_URL || "http://localhost:18080").replace(/\/+$/, "");
const CONFIG = process.env.CONFIG || join(here, "config.json");
const platformOrigin = new URL(PLATFORM_URL).origin;

export const hostCsp = (origin) => `script-src 'self' ${origin}; style-src 'self'`;
const CSP = hostCsp(platformOrigin);

const FILES = {
  "/pkce.js": "text/javascript",
  "/host.js": "text/javascript",
  "/csp-log.js": "text/javascript",
  "/host.css": "text/css",
};

const escapeAttr = (s) => String(s).replace(/&/g, "&amp;").replace(/"/g, "&quot;").replace(/</g, "&lt;");

/** The widget's script tag from the platform's manifest; read on every page load (it is small). */
async function widgetTag() {
  // Server side only: Node may resolve localhost to ::1 alone while the platform listens on
  // 127.0.0.1. The browser keeps PLATFORM_URL as given.
  const r = await fetch(`${PLATFORM_URL.replace(/^http:\/\/localhost(?=[:/]|$)/, "http://127.0.0.1")}/embed/v1/manifest.json`, { cache: "no-store" });
  if (!r.ok) throw new Error(`GET ${PLATFORM_URL}/embed/v1/manifest.json answered HTTP ${r.status}`);
  const m = await r.json();
  const versions = Array.isArray(m.versions) ? m.versions : [];
  const want = process.env.WIDGET_VERSION;
  const v = want ? versions.find((x) => x.version === want) : versions[versions.length - 1];
  if (!v || !v.file || !String(v.integrity).startsWith("sha384-")) throw new Error(`the platform manifest has no ${want ? `version ${want}` : "widget version"} with a sha384 integrity`);
  const src = `${PLATFORM_URL}/embed/v1/${encodeURIComponent(v.file)}`;
  return `<script type="module" src="${escapeAttr(src)}" integrity="${escapeAttr(v.integrity)}" crossorigin="anonymous"></script>`;
}

function send(res, status, type, body) {
  res.writeHead(status, { "Content-Type": type, "Content-Security-Policy": CSP, "Cache-Control": "no-store", "X-Content-Type-Options": "nosniff", "Referrer-Policy": "no-referrer" });
  res.end(body);
}

async function handle(req, res) {
  const url = new URL(req.url ?? "/", "http://localhost");
  if (req.method !== "GET" && req.method !== "HEAD") return send(res, 405, "text/plain", "method not allowed");
  if (url.pathname === "/" || url.pathname === "/index.html") {
    let tag;
    try {
      tag = await widgetTag();
    } catch (e) {
      return send(res, 502, "text/plain; charset=utf-8", `sample host: ${e instanceof Error ? e.message : e}`);
    }
    return send(res, 200, "text/html; charset=utf-8", readFileSync(join(here, "index.html"), "utf8").replace("<!--WIDGET-->", tag));
  }
  if (url.pathname === "/config.json") return send(res, 200, "application/json", readFileSync(CONFIG));
  const type = FILES[url.pathname];
  if (type) return send(res, 200, type, readFileSync(join(here, url.pathname.slice(1))));
  return send(res, 404, "text/plain", "not found");
}

const listener = (req, res) => handle(req, res).catch((e) => { if (!res.headersSent) send(res, 500, "text/plain", String(e)); });
createServer(listener).listen(PORT, "127.0.0.1", () => console.log(`sample host on http://localhost:${PORT} (platform ${platformOrigin}, CSP "${CSP}")`));
// ::1 as well, when the host has IPv6 loopback; without it 127.0.0.1 is enough.
createServer(listener).on("error", () => {}).listen(PORT, "::1");
