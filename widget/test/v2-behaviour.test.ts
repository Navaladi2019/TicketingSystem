// Behaviours of the v2 elements that must fail a test when broken (review of PR #1268): paging keeps the requester filter, retries keep the
// Idempotency-Key, stale responses are dropped, a replaced getToken or changed base-url is honoured, a host re-render keeps the form, the
// contract table and the rendered parts match contract.ts.
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { installDom, findPart, findAll } from "./fake-dom.ts";

installDom();
const { NavaMyRequests, NavaRaise, EVENTS, PARTS } = await import("../src/v2/index.ts");
const { NavaRecords } = await import("../src/index.ts");
const { CSS_V2 } = await import("../src/v2/styles.ts");
type Any = any;
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 14; i++) await tick(); };
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });
const rec = (id: string, over: Any = {}) => ({ id, number: `T-${id}`, version: 1, schema_version: 1, state: "open", data: { title: `title ${id}` }, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-02T00:00:00Z", ...over });
const ME = { user_id: "11111111-1111-4111-8111-111111111111", tenant_id: "t", groups: [], display_name: null, tenant_display_name: null };
const TYPE = { key: "ticket", name: "Ticket", number_prefix: "T", numbering_mode: "gaps", version: 1, current: true, schema: { type: "object", required: ["title"], properties: { title: { type: "string", title: "Title" } } }, schema_sha256: "x", fixed_columns: {}, states: {}, compat: "initial", layout: null, created_at: "2026-01-01T00:00:00Z" };
const page = (items: unknown[], next: string | null = null) => ({ items, next_cursor: next, total: { kind: "exact", value: items.length } });

interface Call { method: string; url: URL; auth: string | null; key: string | null }
const calls: Call[] = [];
function api(handler: (c: Call, req: Request) => Response | Promise<Response>) {
  (globalThis as Any).fetch = async (req: Request) => {
    const c = { method: req.method, url: new URL(req.url), auth: req.headers.get("Authorization"), key: req.headers.get("Idempotency-Key") };
    calls.push(c);
    return handler(c, req);
  };
}
const gate = () => { let open!: () => void; const p = new Promise<void>((r) => (open = r)); return { p, open }; };
function make(Ctor: Any, attrs: Record<string, string>, getToken?: () => Promise<string>): Any {
  const el = new Ctor();
  for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
  if (getToken) el.getToken = getToken;
  return el;
}
const events = (el: Any, name: string) => { const seen: Any[] = []; el.addEventListener(name, (e: Any) => seen.push(e)); return seen; };
const rows = (el: Any) => findAll(el.shadowRoot, (n) => n.getAttribute("part") === "row");
const inputs = (el: Any) => findAll(el.shadowRoot, (n) => n.tag === "input");
const form = (el: Any) => findAll(el.shadowRoot, (n) => n.tag === "form")[0]!;
const posts = () => calls.filter((c) => c.method === "POST");
beforeEach(() => { calls.length = 0; });

// --- "Load more" drops filter[requester]
test("load more sends filter[requester] as well as the cursor", async () => {
  let n = 0;
  api((c) => (c.url.pathname === "/api/v1/me" ? json(ME) : json(++n === 1 ? page([rec("a")], "c1") : page([rec("b")]))));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  el.connect();
  await settle();
  findAll(el.shadowRoot, (x) => x.getAttribute("part") === "button ghost")[0]!.fire("click");
  await settle();
  const lists = calls.filter((c) => c.url.pathname === "/api/v1/records/ticket");
  assert.equal(lists.length, 2);
  for (const l of lists) assert.equal(l.url.searchParams.get("filter[requester]"), ME.user_id, l.url.search);
  assert.equal(lists[1]!.url.searchParams.get("cursor"), "c1");
});

test("a failed load more shows an inline alert, fires nava-error and keeps the list", async () => {
  let n = 0;
  api((c) => (c.url.pathname === "/api/v1/me" ? json(ME) : ++n === 1 ? json(page([rec("a")], "c1")) : json({ code: "unavailable", title: "Unavailable", detail: "try later", status: 503 }, 503)));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  const errs = events(el, "nava-error");
  el.connect();
  await settle();
  findAll(el.shadowRoot, (x) => x.getAttribute("part") === "button ghost")[0]!.fire("click");
  await settle();
  const alert = findAll(el.shadowRoot, (x) => x.getAttribute("part") === "error-summary" && x.getAttribute("role") === "alert")[0]!;
  assert.equal(alert.hidden, false);
  assert.equal(alert.textContent, "try later");
  assert.equal(errs.length, 1);
  assert.equal(rows(el).length, 1);
});

// --- Idempotency-Key: retry keeps it, a change gets a new one, a double submit sends one request
test("raise: a retry of the same data keeps the Idempotency-Key", async () => {
  let n = 0;
  api(async (c) => (c.url.pathname.startsWith("/api/v1/entity-types/") ? json(TYPE) : ++n === 1 ? json({ code: "unavailable", title: "x", status: 503 }, 503) : json(rec("new"), 201)));
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  el.connect();
  await settle();
  inputs(el)[0]!.value = "one";
  form(el).fire("submit");
  await settle();
  form(el).fire("submit"); // retry, same data
  await settle();
  const [first, second] = posts();
  assert.ok(first!.key && second!.key);
  assert.equal(first!.key, second!.key, "a retry must reuse the key");
});
test("raise: after a failed submit, editing the same form gets a new Idempotency-Key", async () => {
  let n = 0;
  api(async (c) => (c.url.pathname.startsWith("/api/v1/entity-types/") ? json(TYPE) : ++n === 1 ? json({ code: "unavailable", title: "x", status: 503 }, 503) : json(rec("new"), 201)));
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  el.connect();
  await settle();
  const field = inputs(el)[0]!;
  field.value = "one";
  form(el).fire("submit");
  await settle();
  field.value = "two"; // edited data is a different submission
  form(el).fire("submit");
  await settle();
  const [first, second] = posts();
  assert.ok(first!.key && second!.key);
  assert.notEqual(first!.key, second!.key, "edited data must not reuse the old key");
});
// ADR-016 D5: the tenant is suspended while the form is open.
test("raise: 403 tenant_suspended shows the server's fixed text and keeps what the user typed", async () => {
  const detail = "Your organization's access is suspended. Contact your administrator.";
  api((c) => (c.method === "GET" ? json(TYPE) : json({ code: "tenant_suspended", title: "Organization suspended", detail, status: 403 }, 403)));
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  const errs = events(el, "nava-error");
  el.connect();
  await settle();
  inputs(el)[0]!.value = "my printer is on fire";
  form(el).fire("submit");
  await settle();
  const shown = findAll(el.shadowRoot, (n) => n.getAttribute("part") === "error-summary" && !n.hidden).map((n) => n.textContent);
  assert.deepEqual(shown, [detail]);
  assert.equal(inputs(el)[0]!.value, "my printer is on fire");
  assert.equal(errs[0]!.detail.code, "tenant_suspended");
});
test("raise: a double submit while the request is in flight sends one POST", async () => {
  const g = gate();
  api(async (c) => { if (c.url.pathname.startsWith("/api/v1/entity-types/")) return json(TYPE); await g.p; return json(rec("new"), 201); });
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  const created = events(el, "nava-created");
  el.connect();
  await settle();
  inputs(el)[0]!.value = "x";
  form(el).fire("submit");
  form(el).fire("submit");
  await settle();
  g.open();
  await settle();
  assert.equal(posts().length, 1);
  assert.equal(created.length, 1);
});

// --- stale responses
test("an old list response never overwrites a newer one (entity changed while loading)", async () => {
  const slow = gate();
  api(async (c) => {
    if (c.url.pathname === "/api/v1/me") return json(ME);
    if (c.url.pathname.startsWith("/api/v1/entity-types/")) return json(TYPE);
    if (c.url.pathname.endsWith("/records/slow")) { await slow.p; return json(page([rec("old")])); }
    return json(page([rec("new")]));
  });
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "slow" }, async () => "t");
  el.connect();
  await settle();
  el.setAttribute("entity", "fast");
  await settle();
  slow.open();
  await settle();
  assert.deepEqual(rows(el).map((r: Any) => findPart(r, "row-title")!.textContent), ["title new"]);
});

// --- a replaced getToken or changed base-url is honoured
test("changing base-url builds a new client: the next request goes to the new base", async () => {
  api((c) => (c.url.pathname === "/api/v1/me" ? json(ME) : json(page([]))));
  const el = make(NavaMyRequests, { "base-url": "https://one.test", entity: "ticket" }, async () => "t");
  el.connect();
  await settle();
  el.setAttribute("base-url", "https://two.test");
  await settle();
  assert.ok(calls.some((c) => c.url.origin === "https://one.test"));
  assert.ok(calls.some((c) => c.url.origin === "https://two.test"));
  assert.equal(calls[calls.length - 1]!.url.origin, "https://two.test");
});
test("a replaced getToken is the one used for the next request, without reloading or wiping the form", async () => {
  api((c) => (c.url.pathname.startsWith("/api/v1/entity-types/") ? json(TYPE) : json(rec("new"), 201)));
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => "old-token");
  el.connect();
  await settle();
  inputs(el)[0]!.value = "typed text";
  const typesBefore = calls.filter((c) => c.url.pathname.startsWith("/api/v1/entity-types/")).length;
  const formBefore = form(el);
  el.getToken = async () => "new-token"; // what an inline getToken={() => …} does on every host re-render
  await settle();
  assert.equal(calls.filter((c) => c.url.pathname.startsWith("/api/v1/entity-types/")).length, typesBefore, "the element reloaded");
  assert.equal(form(el), formBefore, "the form was rebuilt");
  assert.equal(inputs(el)[0]!.value, "typed text");
  form(el).fire("submit");
  await settle();
  assert.equal(posts()[0]!.auth, "Bearer new-token");
});
test("a host re-render during a submit sends one POST and nava-created still fires once", async () => {
  const g = gate();
  api(async (c) => { if (c.url.pathname.startsWith("/api/v1/entity-types/")) return json(TYPE); await g.p; return json(rec("new"), 201); });
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => "t1");
  const created = events(el, "nava-created");
  el.connect();
  await settle();
  inputs(el)[0]!.value = "x";
  form(el).fire("submit");
  await settle();
  el.getToken = async () => "t2"; // re-render mid-submit
  form(el).fire("submit"); // the user clicks again
  await settle();
  g.open();
  await settle();
  assert.equal(posts().length, 1);
  assert.equal(created.length, 1);
});
test("nava-created fires even when the element reloaded before the response came back", async () => {
  const g = gate();
  api(async (c) => { if (c.url.pathname.startsWith("/api/v1/entity-types/")) return json(TYPE); await g.p; return json(rec("new"), 201); });
  const el = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  const created = events(el, "nava-created");
  el.connect();
  await settle();
  inputs(el)[0]!.value = "x";
  form(el).fire("submit");
  await settle();
  el.setAttribute("entity", "ticket2"); // reload while the POST is in flight
  g.open();
  await settle();
  assert.equal(created.length, 1);
  assert.deepEqual(created[0].detail, { entity: "ticket", record_id: "new" });
});
test("getToken = undefined clears the element and the next function loads it fresh", async () => {
  api((c) => (c.url.pathname === "/api/v1/me" ? json(ME) : json(page([rec("mine")]))));
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "alice");
  el.connect();
  await settle();
  assert.equal(rows(el).length, 1);
  const before = calls.length;
  el.getToken = undefined;
  assert.equal(el.shadowRoot.children[0].children.length, 0, "the previous user's requests are still on screen");
  await settle();
  assert.equal(calls.length, before, "a cleared element must not call the API");
  el.getToken = async () => "bob";
  await settle();
  assert.equal(rows(el).length, 1);
  assert.equal(calls[calls.length - 1]!.auth, "Bearer bob");
});
test("clearing getToken drops a response that was still in flight", async () => {
  const g = gate();
  api(async (c) => { if (c.url.pathname === "/api/v1/me") return json(ME); await g.p; return json(page([rec("alice-only")])); });
  const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "alice");
  el.connect();
  await settle();
  el.getToken = undefined;
  g.open();
  await settle();
  assert.equal(rows(el).length, 0, "alice's late response was drawn after the switch");
});

// --- contract: detail keys and cancelable in the README table, and only listed parts are rendered
test("README event table: detail keys and cancelable match contract.ts", () => {
  const readme = readFileSync(new URL("../README.md", import.meta.url), "utf8");
  for (const [name, c] of Object.entries(EVENTS) as Array<[string, Any]>) {
    const row = new RegExp(`^\\| \`${name}\` \\| (.+?) \\| (yes|no) \\|`, "m").exec(readme);
    assert.ok(row, `README row for ${name}`);
    if (name !== "nava-error") {
      const keys = [...row![1]!.matchAll(/\b([a-z_]+)\b/g)].map((m) => m[1]);
      assert.deepEqual(keys, [...c.detail], `${name} detail keys`);
    }
    assert.equal(row![2] === "yes", c.cancelable, `${name} cancelable`);
  }
});
test("every part the elements render, and every part the styles name, is in contract.ts", async () => {
  const listed = new Set<string>(PARTS);
  const seen = new Set<string>();
  const collect = (el: Any) => findAll(el.shadowRoot, () => true).forEach((n) => (n.getAttribute("part") ?? "").split(/\s+/).filter(Boolean).forEach((p: string) => seen.add(p)));
  // list (two tones, row, paging, empty, not found, error), raise (form, invalid field, error, banner)
  api((c) => (c.url.pathname === "/api/v1/me" ? json(ME) : json(page([rec("a"), rec("b", { state: "resolved" })], "c"))));
  const list = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket", "href-template": "/r/{record_id}" }, async () => "t");
  list.connect(); await settle(); collect(list);
  api((c) => (c.url.pathname === "/api/v1/me" ? json(ME) : json(page([]))));
  const empty = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  empty.connect(); await settle(); collect(empty);
  api(() => json({ code: "not_found", title: "x", status: 404 }, 404));
  const nf = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  nf.connect(); await settle(); collect(nf);
  const cfg = make(NavaMyRequests, { entity: "ticket" }); cfg.connect(); collect(cfg);
  api(async (c) => (c.url.pathname.startsWith("/api/v1/entity-types/") ? json(TYPE) : json({ code: "record_invalid", title: "x", status: 422, errors: [{ pointer: "/data/title", rule: "bad" }] }, 422)));
  const raise = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  raise.connect(); await settle(); inputs(raise)[0]!.value = "x"; form(raise).fire("submit"); await settle(); collect(raise);
  api(async (c) => (c.url.pathname.startsWith("/api/v1/entity-types/") ? json(TYPE) : json(rec("n"), 201)));
  const ok = make(NavaRaise, { "base-url": "https://api.test", entity: "ticket" }, async () => "t");
  ok.connect(); await settle(); inputs(ok)[0]!.value = "x"; form(ok).fire("submit"); await settle(); collect(ok);
  assert.ok(seen.size > 8, `only ${[...seen]} rendered`);
  for (const p of seen) assert.ok(listed.has(p), `rendered part "${p}" is not in contract.ts`);
  for (const m of CSS_V2.matchAll(/\[part~="([^"]+)"\]/g)) assert.ok(listed.has(m[1]!), `styled part "${m[1]}" is not in contract.ts`);
});

// --- v1: the token leak (TICK-1408 Security finding, fixed here at the Technical Lead's request)
test("v1 <nava-records>: a malformed token and a getToken rejection never reach nava-error or the page", async () => {
  for (const getToken of [async () => '{\n  "access_token": "SECRET-AT"\n}', async () => { throw new Error("refresh failed for SECRET-RT"); }]) {
    const el = make(NavaRecords, { "base-url": "https://api.test", entity: "ticket", view: "list" }, getToken);
    const errs = events(el, "nava-error");
    el.connect();
    await settle();
    assert.equal(errs.length >= 1, true);
    for (const e of errs) assert.ok(!JSON.stringify([e.detail.message, e.detail.detail, e.detail.title]).includes("SECRET"), "nava-error holds the token");
    const shown = findAll(el.shadowRoot, () => true).map((n: Any) => n.textContent).join("|");
    assert.ok(!shown.includes("SECRET"), "the token is on the page");
  }
});

// --- sign-out values: anything that is not a function clears (plain JavaScript hosts pass null, or false from `signedIn && fn`)
for (const signedOut of [undefined, null, false, 0, ""] as Any[]) {
  test(`getToken = ${JSON.stringify(signedOut) ?? "undefined"} clears the element; the next function loads it fresh`, async () => {
    api((c) => (c.url.pathname === "/api/v1/me" ? json(ME) : json(page([rec("alice")]))));
    const el = make(NavaMyRequests, { "base-url": "https://api.test", entity: "ticket" }, async () => "alice");
    el.connect();
    await settle();
    assert.equal(rows(el).length, 1);
    const before = calls.length;
    el.getToken = signedOut;
    assert.equal(el.shadowRoot.children[0].children.length, 0, "the previous user's requests are still on screen");
    assert.equal(el.getToken, undefined);
    await settle();
    assert.equal(calls.length, before);
    el.getToken = async () => "bob";
    await settle();
    assert.equal(calls[calls.length - 1]!.auth, "Bearer bob");
    assert.equal(rows(el).length, 1);
  });
}
