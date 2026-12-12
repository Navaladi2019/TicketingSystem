import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { spawnSync } from "node:child_process";
import { installDom, findPart, findAll } from "./fake-dom.ts";

// 1. Importing the module where there is no DOM must not throw (SSR: Next.js, Nuxt, Angular). Run in a clean process: no fake DOM installed.
test("importing the v2 module in plain Node does not throw and registers nothing", () => {
  const r = spawnSync(process.execPath, ["--experimental-strip-types", "--input-type=module", "-e", `const m = await import("./src/v2/index.ts"); if (typeof m.NavaMyRequests !== "function" || typeof m.NavaRaise !== "function" || typeof m.NavaRecords !== "function") throw new Error("missing export"); if (typeof customElements !== "undefined") throw new Error("registry in node");`], { encoding: "utf8" });
  assert.equal(r.status, 0, r.stderr);
});

const storage = installDom();
const { NavaMyRequests, NavaRaise, hrefFor, isModified, PARTS, EVENTS } = await import("../src/v2/index.ts");
const { CSS_V2 } = await import("../src/v2/styles.ts");
const { tok } = await import("../src/v2/tokens.ts");
const { NavaProblem } = await import("@nava/sdk");
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 12; i++) await tick(); };

type Any = any;
function make(Ctor: Any, attrs: Record<string, string>, getToken?: () => Promise<string>): Any {
  const el = new Ctor();
  for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
  if (getToken) el.getToken = getToken;
  return el;
}
const ALL_EVENTS = ["nava-created", "nava-open", "nava-commented", "nava-transitioned", "nava-error"];
/** Records every event the element fires, with its cancelable/bubbles/composed flags. */
function watch(el: Any): Any[] {
  const seen: Any[] = [];
  for (const n of ALL_EVENTS) el.addEventListener(n, (e: Any) => seen.push(e));
  return seen;
}
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });
const rec = (id: string, over: Any = {}) => ({ id, number: `T-${id}`, version: 1, schema_version: 1, state: "open", data: { title: `title ${id}` }, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-02T00:00:00Z", ...over });
const ME = { user_id: "11111111-1111-4111-8111-111111111111", tenant_id: "t", groups: [], display_name: null, tenant_display_name: null, time_zone: "UTC" };
const urls: string[] = [];
function api(handler: (u: URL, req: Request) => Response | Promise<Response>) {
  (globalThis as Any).fetch = async (req: Request) => { const u = new URL(req.url); urls.push(`${req.method} ${u.pathname}${u.search}`); return handler(u, req); };
}
const rows = (el: Any) => findAll(el.shadowRoot, (n) => n.getAttribute("part") === "row");
const TOKEN_SECRET = "tok-SECRET-123";
/** Every detail of every event must be ids/state only: no token, no payload, no field value. */
function assertCleanDetails(seen: Any[]) {
  for (const e of seen) {
    if (e.type === "nava-error") continue;
    const text = JSON.stringify(e.detail);
    assert.ok(!text.includes(TOKEN_SECRET), `${e.type} detail holds a token`);
    assert.ok(!/title |hello|secret field|data/.test(text.replace(/"record_id"/g, "")), `${e.type} detail holds a field value: ${text}`);
    const allowed = { "nava-created": ["entity", "record_id"], "nava-open": ["entity", "record_id"], "nava-commented": ["entity", "record_id", "comment_id"], "nava-transitioned": ["entity", "record_id", "state"] } as Record<string, string[]>;
    assert.deepEqual(Object.keys(e.detail).sort(), [...allowed[e.type]!].sort(), `${e.type} detail keys`);
    assert.equal(e.bubbles, true);
    assert.equal(e.composed, true);
  }
}
beforeEach(() => { urls.length = 0; storage.local.calls.length = 0; storage.session.calls.length = 0; });

// 2. Contract
test("README tables list exactly the events and parts of contract.ts", () => {
  const readme = readFileSync(new URL("../README.md", import.meta.url), "utf8");
  for (const name of Object.keys(EVENTS)) assert.match(readme, new RegExp(`^\\| \`${name}\` \\|`, "m"), `README row for ${name}`);
  const parts = /^Parts: (.+?)\. Status is shown/m.exec(readme.slice(readme.indexOf("### v2 parts")))?.[1] ?? "";
  const listed = [...parts.matchAll(/`([^`]+)`/g)].map((m) => m[1]);
  assert.deepEqual(listed, [...PARTS]);
  for (const el of ["<nava-my-requests>", "<nava-raise>"]) assert.ok(readme.includes(el));
});
test("part names are the ADR-007-A2 list and contain no json or attachment part", () => {
  assert.equal(PARTS.length, 34);
  assert.ok(!(PARTS as readonly string[]).some((p) => p === "json" || p.includes("attach")));
  assert.ok(!(Object.keys(EVENTS)).some((e) => e.includes("attach")));
});

// 3. Tokens
test("styles read tokens only as var() fallbacks, never declare --nava-*, never read --nava-color-bg", () => {
  assert.ok(!/--nava-[a-z0-9-]+\s*:/.test(CSS_V2), "declares a --nava custom property");
  assert.ok(!CSS_V2.includes("--nava-color-bg"));
  assert.ok(!/prefers-color-scheme/.test(CSS_V2));
  assert.match(CSS_V2, /container-type: inline-size/);
  assert.match(CSS_V2, /@container \(max-width: 640px\)/);
  assert.match(CSS_V2, /outline: var\(--nava-border-width-focus, 2px\) solid var\(--nava-color-focus, #[0-9a-f]{6}\); outline-offset: 3px/);
});
test("v1 aliases are fallback chains; font-family-sans defaults to inherit", () => {
  assert.match(tok("color-text-2"), /^var\(--nava-color-text-2, var\(--nava-color-muted, #[0-9a-f]{6}\)\)$/);
  assert.match(tok("color-danger"), /^var\(--nava-color-danger, var\(--nava-color-error, /);
  assert.match(tok("radius-md"), /^var\(--nava-radius-md, var\(--nava-radius, /);
  assert.match(tok("space-8"), /^var\(--nava-space-8, var\(--nava-spacing, /);
  assert.equal(tok("font-family-sans"), "var(--nava-font-family-sans, var(--nava-font-family, inherit))");
  assert.match(tok("color-text"), /^var\(--nava-color-text, #[0-9a-f]{6}\)$/);
  assert.match(tok("color-surface"), /^var\(--nava-color-surface, #[0-9a-f]{6}\)$/);
});

// 4. <nava-my-requests>
test("nava-my-requests lists the caller's own records: GET /me then filter[requester]", async () => {
  api((u) => (u.pathname === "/api/v1/me" ? json(ME) : u.pathname.startsWith("/api/v1/entity-types/") ? json(TYPE()) : json({ items: [rec("a"), rec("b", { state: "resolved" })], next_cursor: null, total: { kind: "exact", value: 2 } })));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => TOKEN_SECRET);
  const seen = watch(el);
  el.connect();
  await settle();
  assert.ok(urls[0]!.startsWith("GET /api/v1/me"), urls.join("|"));
  assert.ok(urls.some((u) => u.includes("/api/v1/records/ticket") && u.includes(`filter%5Brequester%5D=${ME.user_id}`)), urls.join("|"));
  assert.equal(rows(el).length, 2);
  assert.equal(findAll(el.shadowRoot, (n) => n.getAttribute("part") === "status status-closed").length, 1);
  assert.equal(findAll(el.shadowRoot, (n) => n.getAttribute("part") === "status status-closed")[0]!.textContent, "resolved");
  assert.equal(rows(el)[0]!.tag, "button");
  assert.deepEqual(storage.local.calls, []);
  assertCleanDetails(seen);
});
test("empty list shows the empty part", async () => {
  api((u) => (u.pathname === "/api/v1/me" ? json(ME) : u.pathname.startsWith("/api/v1/entity-types/") ? json(TYPE()) : json({ items: [], next_cursor: null, total: { kind: "exact", value: 0 } })));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  el.connect();
  await settle();
  assert.ok(findPart(el.shadowRoot, "empty"));
});
test("a plain click fires a cancelable nava-open with ids only; modified clicks never do", async () => {
  api((u) => (u.pathname === "/api/v1/me" ? json(ME) : u.pathname.startsWith("/api/v1/entity-types/") ? json(TYPE()) : json({ items: [rec("a")], next_cursor: null, total: { kind: "exact", value: 1 } })));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => TOKEN_SECRET);
  const seen = watch(el);
  el.connect();
  await settle();
  const row = rows(el)[0]!;
  for (const mod of [{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { altKey: true }, { button: 1 }]) row.fire("click", mod);
  assert.equal(seen.filter((e) => e.type === "nava-open").length, 0);
  row.fire("click", { button: 0 });
  const opens = seen.filter((e) => e.type === "nava-open");
  assert.equal(opens.length, 1);
  assert.equal(opens[0].cancelable, true);
  assert.deepEqual(opens[0].detail, { entity: "ticket", record_id: "a" });
  assertCleanDetails(seen);
});
test("with href-template rows are links: followed unless the host cancels nava-open", async () => {
  api((u) => (u.pathname === "/api/v1/me" ? json(ME) : u.pathname.startsWith("/api/v1/entity-types/") ? json(TYPE()) : json({ items: [rec("a/b")], next_cursor: null, total: { kind: "exact", value: 1 } })));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket", "href-template": "/support/{record_id}" }, async () => "t");
  el.connect();
  await settle();
  const row = rows(el)[0]!;
  assert.equal(row.tag, "a");
  assert.equal(row.getAttribute("href"), "/support/a%2Fb");
  const free = row.fire("click", { button: 0 });
  assert.equal(free.defaultPrevented, false, "uncancelled nava-open: the link is followed");
  el.addEventListener("nava-open", (e: Any) => e.preventDefault());
  const held = row.fire("click", { button: 0 });
  assert.equal(held.defaultPrevented, true, "a cancelled nava-open stops the link");
  const mod = row.fire("click", { ctrlKey: true });
  assert.equal(mod.defaultPrevented, false, "a modified click is left to the browser");
});
test("href-template cannot produce a javascript: or protocol-relative URL", () => {
  assert.equal(hrefFor("javascript:alert({record_id})", "1"), undefined);
  assert.equal(hrefFor("  JavaScript:alert(1)", "1"), undefined);
  assert.equal(hrefFor("data:text/html,{record_id}", "1"), undefined);
  assert.equal(hrefFor("//evil.test/{record_id}", "1"), undefined);
  assert.equal(hrefFor("https://portal.test/r/{record_id}", "1"), "https://portal.test/r/1");
  assert.equal(hrefFor("/r/{record_id}", "a b"), "/r/a%20b");
  assert.equal(isModified({ button: 2 }), true);
  assert.equal(isModified({}), false);
});
test("a row and its heading use the first text property in schema order, else the number", async () => {
  const type = TYPE({ schema: { type: "object", properties: { priority: { type: "string", enum: ["p1"] }, short_description: { type: "string", title: "Short description" }, title: { type: "string" } } } });
  api((u) => (u.pathname === "/api/v1/me" ? json(ME) : u.pathname.startsWith("/api/v1/entity-types/") ? json(type) : json({ items: [rec("a", { data: { priority: "p1", short_description: "S51 laptop does not start", title: "later" } }), rec("b", { data: { priority: "p1" } })], next_cursor: null, total: { kind: "exact", value: 2 } })));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  el.connect();
  await settle();
  const titles = findAll(el.shadowRoot, (n) => n.getAttribute("part") === "row-title").map((n: Any) => n.textContent);
  assert.deepEqual(titles, ["S51 laptop does not start", "T-b"]);
  assert.equal(urls.filter((x) => x.includes("/entity-types/")).length, 1, "one type read, not one per row");
});
test("a title containing markup renders literally as text", async () => {
  const evil = "<img src=x onerror=alert(1)>";
  api((u) => (u.pathname === "/api/v1/me" ? json(ME) : u.pathname.startsWith("/api/v1/entity-types/") ? json(TYPE()) : json({ items: [rec("a", { data: { title: evil }, state: evil })], next_cursor: null, total: { kind: "exact", value: 1 } })));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  el.connect();
  await settle();
  assert.equal(findPart(el.shadowRoot, "row-title")!.textContent, evil);
  assert.equal(findAll(el.shadowRoot, (n) => n.tag === "img").length, 0);
});
test("another tenant's entity (404) shows the not-found state and fires nava-error", async () => {
  api((u) => (u.pathname === "/api/v1/me" ? json(ME) : json({ code: "not_found", title: "Not found", status: 404 }, 404)));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "other-tenant" }, async () => "t");
  const seen = watch(el);
  el.connect();
  await settle();
  assert.equal(findPart(el.shadowRoot, "empty")!.textContent, "Not found");
  assert.equal(seen.filter((e) => e.type === "nava-error").length, 1);
  assert.equal(seen[0].detail.status, 404);
});
test("missing getToken, base-url or entity is a visible error and a nava-error, never a request", async () => {
  api(() => { throw new Error("no network expected"); });
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" });
  const seen = watch(el);
  el.connect();
  await settle();
  assert.match(findPart(el.shadowRoot, "error-summary")!.textContent, /getToken is required/);
  assert.equal(seen[0].detail.code, "client_config");
  assert.equal(urls.length, 0);
  const b = make(NavaMyRequests, { entity: "ticket" }, async () => "t");
  b.connect();
  assert.match(findPart(b.shadowRoot, "error-summary")!.textContent, /base-url/);
});
test("a server problem is shown and reported, and a 403 stays a 403 problem", async () => {
  api((u) => (u.pathname === "/api/v1/me" ? json({ code: "forbidden", title: "Forbidden", detail: "origin_not_allowed", status: 403 }, 403) : json({})));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  const seen = watch(el);
  el.connect();
  await settle();
  assert.equal(findPart(el.shadowRoot, "error-summary")!.textContent, "origin_not_allowed");
  assert.ok(seen[0].detail instanceof NavaProblem);
});
test("a getToken set before upgrade (own property) is used", async () => {
  api((u) => (u.pathname === "/api/v1/me" ? json(ME) : u.pathname.startsWith("/api/v1/entity-types/") ? json(TYPE()) : json({ items: [], next_cursor: null, total: { kind: "exact", value: 0 } })));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" });
  Object.defineProperty(el, "getToken", { value: async () => "early", writable: true, configurable: true, enumerable: true });
  el.connect();
  await settle();
  assert.ok(urls.length >= 2);
});
test("load more fetches the next cursor page", async () => {
  let n = 0;
  api((u) => {
    if (u.pathname === "/api/v1/me") return json(ME);
    n++;
    return n === 1 ? json({ items: [rec("a")], next_cursor: "c1", total: { kind: "exact", value: 2 } }) : json({ items: [rec("b")], next_cursor: null, total: { kind: "exact", value: 2 } });
  });
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  el.connect();
  await settle();
  const more = findAll(el.shadowRoot, (x) => x.getAttribute("part") === "button ghost")[0]!;
  more.fire("click");
  await settle();
  assert.equal(rows(el).length, 2);
  assert.ok(urls.some((u) => u.includes("cursor=c1")));
  assert.equal(findAll(el.shadowRoot, (x) => x.getAttribute("part") === "button ghost").length, 0);
});

// 5. <nava-raise>
const TYPE = (extra: Any = {}) => ({ key: "ticket", name: "Ticket", number_prefix: "T", numbering_mode: "gaps", version: 1, current: true, schema: { type: "object", required: ["title"], properties: { title: { type: "string", title: "Title" } } }, schema_sha256: "x", fixed_columns: {}, states: {}, compat: "initial", layout: null, created_at: "2026-01-01T00:00:00Z", ...extra });
test("nava-raise renders the form with v2 parts, creates, and fires nava-created with ids only", async () => {
  let posted: Any;
  api(async (u, req) => {
    if (u.pathname === "/api/v1/entity-types/ticket") return json(TYPE());
    posted = { body: await req.json(), key: req.headers.get("Idempotency-Key") };
    return json(rec("new", { data: { title: "hello" } }), 201);
  });
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => TOKEN_SECRET);
  const seen = watch(el);
  el.connect();
  await settle();
  const input = findAll(el.shadowRoot, (n) => n.tag === "input")[0]!;
  assert.equal(input.getAttribute("part"), "input", "v1 `control` is the v2 `input` part");
  assert.ok(findPart(el.shadowRoot, "field"));
  assert.ok(findAll(el.shadowRoot, (n) => (n.getAttribute("part") ?? "").includes("control")).length === 0);
  input.value = "hello";
  findAll(el.shadowRoot, (n) => n.tag === "form")[0]!.fire("submit");
  await settle();
  assert.deepEqual(posted.body, { data: { title: "hello" } });
  assert.ok(posted.key);
  const created = seen.filter((e) => e.type === "nava-created");
  assert.equal(created.length, 1);
  assert.deepEqual(created[0].detail, { entity: "ticket", record_id: "new" });
  assertCleanDetails(seen);
  assert.match(findPart(el.shadowRoot, "banner")!.textContent, /T-new/);
});
test("nava-raise prefers form_schema over schema", async () => {
  api((u) => json(TYPE({ form_schema: { type: "object", properties: { category: { type: "string", title: "Category" } } } })));
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  el.connect();
  await settle();
  const labels = findAll(el.shadowRoot, (n) => n.getAttribute("part") === "label").map((n) => n.textContent);
  assert.deepEqual(labels, ["Category"]);
});
test("nava-raise: a 422 puts the error on its field; the form keeps its data; no nava-created", async () => {
  api(async (u) =>
    u.pathname === "/api/v1/entity-types/ticket"
      ? json(TYPE())
      : json({ code: "record_invalid", title: "Invalid", status: 422, errors: [{ pointer: "/data/title", rule: "too short" }] }, 422));
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  const seen = watch(el);
  el.connect();
  await settle();
  const input = findAll(el.shadowRoot, (n) => n.tag === "input")[0]!;
  input.value = "x";
  findAll(el.shadowRoot, (n) => n.tag === "form")[0]!.fire("submit");
  await settle();
  assert.equal(findPart(el.shadowRoot, "field-error")!.textContent, "too short");
  assert.equal(input.getAttribute("part"), "input invalid");
  assert.equal(seen.filter((e) => e.type === "nava-created").length, 0);
  assert.equal(seen.filter((e) => e.type === "nava-error").length, 1);
  assert.equal(input.value, "x");
});
test("nava-raise: another tenant's entity shows the not-found state", async () => {
  api(() => json({ code: "not_found", title: "Not found", status: 404 }, 404));
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "nope" }, async () => "t");
  el.connect();
  await settle();
  assert.equal(findPart(el.shadowRoot, "empty")!.textContent, "Not found");
});
test("nava-raise without getToken is a visible error", async () => {
  api(() => { throw new Error("no network"); });
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" });
  el.connect();
  assert.match(findPart(el.shadowRoot, "error-summary")!.textContent, /getToken is required/);
});
test("elements register once and a second define is a no-op", async () => {
  const { defineMyRequests, defineRaise } = await import("../src/v2/index.ts");
  defineMyRequests(); defineRaise();
  assert.equal((globalThis as Any).customElements.get("nava-my-requests"), NavaMyRequests);
  assert.equal((globalThis as Any).customElements.get("nava-raise"), NavaRaise);
  assert.equal((globalThis as Any).customElements.get("nava-records") !== undefined, true);
});
