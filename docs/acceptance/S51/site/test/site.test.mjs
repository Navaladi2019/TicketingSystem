// The S51 sample site (TICK-1409): its CSP, the v2 script tag from the platform manifest, the framework pages, and the
// sign-in request. Run: node --test docs/acceptance/S51/site/test/site.test.mjs (the widget's npm test runs it).
import { test } from "node:test";
import assert from "node:assert/strict";
import { copyFileSync, mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { fileURLToPath, pathToFileURL } from "node:url";
import { FRAMEWORKS, frameworkPage, hostCsp, widgetTag } from "../server.mjs";

const site = fileURLToPath(new URL("..", import.meta.url));
const manifest = (body, status = 200) => async () => new Response(JSON.stringify(body), { status });

test("the host CSP allows only same-origin scripts and styles plus the platform's script origin", () => {
  assert.equal(hostCsp("http://localhost:18080"), "script-src 'self' http://localhost:18080; style-src 'self'");
});

test("the v2 script tag is the manifest's newest file with its sha384 integrity", async () => {
  const tag = await widgetTag("http://localhost:18080", manifest({ versions: [
    { version: "2.0.0-alpha.1", file: "nava-widget.2.0.0-alpha.1.js", integrity: "sha384-old" },
    { version: "2.0.0-alpha.2", file: "nava-widget.2.0.0-alpha.2.js", integrity: "sha384-new" },
  ] }));
  assert.equal(tag, '<script type="module" src="http://localhost:18080/embed/v2/nava-widget.2.0.0-alpha.2.js" integrity="sha384-new" crossorigin="anonymous"></script>');
});

test("no tag without a sha384 integrity or when the manifest is missing", async () => {
  await assert.rejects(widgetTag("http://localhost:18080", manifest({ versions: [] })), /no version with a sha384/);
  await assert.rejects(widgetTag("http://localhost:18080", manifest({ versions: [{ version: "2", file: "x.js", integrity: "sha256-x" }] })), /no version with a sha384/);
  await assert.rejects(widgetTag("http://localhost:18080", manifest({}, 404)), /HTTP 404/);
});

test("each framework page loads the v2 module and framework.js, with no inline script or style", () => {
  assert.deepEqual(FRAMEWORKS, ["react", "angular", "vue", "svelte"]);
  for (const fw of FRAMEWORKS) {
    const html = frameworkPage(fw, '<script type="module" src="http://p/embed/v2/w.js"></script>');
    assert.match(html, new RegExp(`<body data-fw="${fw}">`));
    assert.match(html, /<script type="module" src="\/framework\.js"><\/script>/);
    assert.match(html, /src="http:\/\/p\/embed\/v2\/w\.js"/);
    assert.doesNotMatch(html, /<script(?![^>]*\bsrc=)[^>]*>/, "inline script");
    assert.doesNotMatch(html, /<style|style="/, "inline style");
    assert.equal(html.includes("<app-root></app-root>"), fw === "angular");
  }
});

test("the sign-in request names acme's organization, uses PKCE S256 and the page as redirect URI", async () => {
  // signin.js imports /pkce.js as the site serves it: load both from one folder.
  const dir = mkdtempSync(join(tmpdir(), "s51-signin-"));
  try {
    copyFileSync(join(site, "signin.js"), join(dir, "signin.mjs"));
    copyFileSync(join(site, "..", "..", "..", "..", "examples", "host-app", "pkce.js"), join(dir, "pkce.mjs"));
    const { readFileSync, writeFileSync } = await import("node:fs");
    writeFileSync(join(dir, "signin.mjs"), readFileSync(join(dir, "signin.mjs"), "utf8").replace('from "/pkce.js"', 'from "./pkce.mjs"'));
    const { authorizeUrl } = await import(pathToFileURL(join(dir, "signin.mjs")).href);
    const cfg = { issuer: "http://localhost:18081/realms/nava", client_id: "s51-host", organization_alias: "tenant-a" };
    const u = new URL(authorizeUrl(cfg, "http://localhost:5174/react.html", { challenge: "c", state: "s" }));
    assert.equal(u.origin + u.pathname, "http://localhost:18081/realms/nava/protocol/openid-connect/auth");
    assert.deepEqual(Object.fromEntries(u.searchParams), {
      client_id: "s51-host", redirect_uri: "http://localhost:5174/react.html", response_type: "code",
      scope: "openid organization:tenant-a", code_challenge: "c", code_challenge_method: "S256", state: "s",
    });
    // Never a bare "organization" scope (ADR-007-A1 D1-A1.6).
    for (const bad of [undefined, "", "tenant a", "a b", "x organization"]) {
      assert.throws(() => authorizeUrl({ ...cfg, organization_alias: bad }, "http://localhost:5174/", { challenge: "c", state: "s" }), TypeError, String(bad));
    }
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});

test("the header email comes from the id token, then the access token, then preferred_username", async () => {
  const dir = mkdtempSync(join(tmpdir(), "s51-email-"));
  try {
    const { readFileSync, writeFileSync } = await import("node:fs");
    copyFileSync(join(site, "..", "..", "..", "..", "examples", "host-app", "pkce.js"), join(dir, "pkce.mjs"));
    writeFileSync(join(dir, "signin.mjs"), readFileSync(join(site, "signin.js"), "utf8").replace('from "/pkce.js"', 'from "./pkce.mjs"'));
    const { emailOf } = await import(pathToFileURL(join(dir, "signin.mjs")).href);
    const jwt = (c) => `h.${Buffer.from(JSON.stringify(c)).toString("base64url")}.s`;
    assert.equal(emailOf({ access_token: jwt({}), id_token: jwt({ email: "a@t.test" }) }), "a@t.test");
    assert.equal(emailOf({ access_token: jwt({ email: "b@t.test" }) }), "b@t.test");
    assert.equal(emailOf({ access_token: jwt({}), id_token: jwt({ preferred_username: "c@t.test" }) }), "c@t.test");
    assert.equal(emailOf({ access_token: "garbage" }), "");
  } finally {
    rmSync(dir, { recursive: true, force: true });
  }
});
