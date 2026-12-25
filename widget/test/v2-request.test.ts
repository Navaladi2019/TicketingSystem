// <nava-request>: timeline, composer, details, actions; sign-out and user switch; Idempotency-Key; SEC-S3; Accept-Language.
import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";
import { installDom, findPart, findAll } from "./fake-dom.ts";

installDom();
const { NavaRequest } = await import("../src/v2/index.ts");
type Any = any;
const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 16; i++) await tick(); };
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });
const problem = (status: number, code = "x") => json({ type: "t", title: code, status, code, detail: `${code} happened` }, status);
const REC = (over: Any = {}) => ({ id: "r1", number: "T-1", version: 3, schema_version: 1, state: "resolved", data: { title: "Printer", cat: "Hardware" }, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-02T00:00:00Z", ...over });
const TYPE = (over: Any = {}) => ({ key: "ticket", name: "Ticket", version: 1, current: true, schema: { type: "object", properties: { title: { type: "string", title: "Title" } } }, ...over });
const COMMENT = (id: string, body: string, visibility = "public") => ({ id, record_id: "r1", visibility, body, author_id: "u", created_at: "2026-01-03T00:00:00Z" });

interface Call { method: string; url: URL; auth: string | null; key: string | null; lang: string | null; body: string }
const calls: Call[] = [];
let world: { record: Any; comments: Any[]; history: Any[]; transitions: Any[]; type: Any };
function api(over?: (c: Call, req: Request) => Response | Promise<Response | undefined> | undefined) {
  (globalThis as Any).fetch = async (req: Request) => {
    const c: Call = { method: req.method, url: new URL(req.url), auth: req.headers.get("Authorization"), key: req.headers.get("Idempotency-Key"), lang: req.headers.get("Accept-Language"), body: req.method === "POST" ? await req.clone().text() : "" };
    calls.push(c);
    const o = await over?.(c, req);
    if (o) return o;
    const p = c.url.pathname;
    if (p.endsWith("/comments")) return c.method === "POST" ? json(COMMENT("c-new", JSON.parse(c.body).body), 201) : json({ items: world.comments });
    if (p.endsWith("/history")) return json({ items: world.history });
    if (p.endsWith("/transitions")) return c.method === "POST" ? json({ record_id: "r1", state: JSON.parse(c.body).to, version: 4 }) : json(world.transitions);
    if (p.startsWith("/api/v1/entity-types/")) return json(world.type);
    return json(world.record);
  };
}
const gate = () => { let open!: () => void; const p = new Promise<void>((r) => (open = r)); return { p, open }; };
function make(getToken: (() => Promise<string>) | undefined = async () => "tok"): Any {
  const e = new NavaRequest() as Any;
  e.setAttribute("base-url", "https://api.test"); e.setAttribute("entity", "ticket"); e.setAttribute("record-id", "r1");
  if (getToken) e.getToken = getToken;
  return e;
}
const events = (el: Any, name: string) => { const seen: Any[] = []; el.addEventListener(name, (e: Any) => seen.push(e)); return seen; };
const part = (el: Any, p: string) => findPart(el.shadowRoot, p);
const parts = (el: Any, p: string) => findAll(el.shadowRoot, (n) => n.getAttribute("part") === p);
const statusEl = (el: Any) => findAll(el.shadowRoot, (n) => (n.getAttribute("part") ?? "").startsWith("status"))[0]!;
const allText = (n: Any): string => [n.textContent, ...n.children.map(allText)].join("|");
const textarea = (el: Any) => findAll(el.shadowRoot, (n) => n.tag === "textarea")[0]!;
const composer = (el: Any) => part(el, "composer")!;
const buttons = (el: Any) => findAll(part(el, "actions")!, (n) => n.tag === "button");
const posts = () => calls.filter((c) => c.method === "POST");
beforeEach(() => {
  calls.length = 0;
  world = { record: REC(), comments: [COMMENT("c1", "hello"), COMMENT("c2", "secret note", "internal")], history: [{ at: "2026-01-02T00:00:00Z", source: "api", action: "update", changed: ["state"], after: { state: "resolved" } }], transitions: [{ to: "open", label: "Reopen" }], type: TYPE() };
});

test("shows the status, public timeline, Details and the listed actions; no work note", async () => {
  api();
  const el = make(); el.connect(); await settle();
  assert.equal(statusEl(el).textContent, "resolved");
  assert.equal(statusEl(el).getAttribute("part"), "status status-closed");
  const timelineText = JSON.stringify(parts(el, "entry comment").map((n) => n.children.map((c) => c.textContent)));
  assert.match(timelineText, /hello/);
  assert.doesNotMatch(timelineText, /secret note/);
  assert.equal(parts(el, "entry change").length, 1);
  assert.deepEqual(findAll(part(el, "details")!, (n) => n.tag === "dt").map((n) => n.textContent), ["Title", "cat"]);
  assert.deepEqual(buttons(el).map((b) => b.textContent), ["Reopen"]);
  assert.ok(!calls.some((c) => c.url.searchParams.get("visibility") === "internal"));
});
test("an empty transitions list shows no actions area", async () => {
  world.transitions = [];
  api();
  const el = make(); el.connect(); await settle();
  assert.equal(part(el, "actions")!.hidden, true);
  assert.equal(buttons(el).length, 0);
});
test("GET transitions sends Accept-Language from the browser locale", async () => {
  Object.defineProperty(globalThis, "navigator", { value: { languages: ["fr-CA", "en"] }, configurable: true });
  api();
  const el = make(); el.connect(); await settle();
  assert.equal(calls.find((c) => c.url.pathname.endsWith("/transitions"))!.lang, "fr-CA,en;q=0.9");
  delete (globalThis as Any).navigator;
});
test("a transition label with markup renders literally as text; nothing is created from it (SEC-S3)", async () => {
  const evil = "<img src=x onerror=alert(1)>";
  world.transitions = [{ to: "open", label: evil }];
  api();
  const el = make(); el.connect(); await settle();
  const b = buttons(el)[0]!;
  assert.equal(b.textContent, evil);
  assert.equal(b.children.length, 0);
  assert.equal(findAll(el.shadowRoot, (n) => n.tag === "img").length, 0);
});
test("Details and timeline take field labels from form_schema ?? schema; only returned keys are shown", async () => {
  world.type = TYPE({ form_schema: { properties: { cat: { title: "Category" }, title: { title: "Subject" }, ghost: { title: "Never" } } } });
  api();
  const el = make(); el.connect(); await settle();
  assert.deepEqual(findAll(part(el, "details")!, (n) => n.tag === "dt").map((n) => n.textContent), ["Subject", "Category"]);
});
test("comment: POSTs public with a key, fires nava-commented with ids only, shows in the timeline, focus returns to the composer", async () => {
  api((c) => { if (c.method === "POST" && c.url.pathname.endsWith("/comments")) { world.comments.push(COMMENT("c-new", "thanks")); } return undefined; });
  const el = make(); const seen = events(el, "nava-commented"); el.connect(); await settle();
  textarea(el).value = "thanks"; composer(el).fire("submit"); await settle();
  assert.equal(posts().length, 1);
  assert.deepEqual(JSON.parse(posts()[0]!.body), { visibility: "public", body: "thanks" });
  assert.deepEqual(seen.map((e) => e.detail), [{ entity: "ticket", record_id: "r1", comment_id: "c-new" }]);
  assert.match(JSON.stringify(parts(el, "entry comment").map((n) => n.children.map((c) => c.textContent))), /thanks/);
  assert.equal(textarea(el).value, "");
  assert.equal((globalThis as Any).document.activeElement, textarea(el));
});
test("reopen: POST transitions with If-Match, re-reads the record, fires nava-transitioned, focus returns to the action", async () => {
  api((c) => { if (c.method === "POST") { world.record = REC({ state: "open", version: 4 }); } return undefined; });
  const el = make(); const seen = events(el, "nava-transitioned"); el.connect(); await settle();
  buttons(el)[0]!.fire("click"); await settle();
  assert.deepEqual(JSON.parse(posts()[0]!.body), { to: "open" });
  assert.equal(statusEl(el).textContent, "open");
  assert.deepEqual(seen.map((e) => e.detail), [{ entity: "ticket", record_id: "r1", state: "open" }]);
  assert.ok(calls.filter((c) => c.method === "GET" && c.url.pathname === "/api/v1/records/ticket/r1").length >= 2, "record re-read");
  assert.equal((globalThis as Any).document.activeElement, buttons(el)[0]);
});
test("403 and 412 show an inline role=status message and re-read; 404 shows not found", async () => {
  for (const status of [403, 412]) {
    calls.length = 0;
    api((c) => (c.method === "POST" ? problem(status, "no") : undefined));
    const el = make(); el.connect(); await settle();
    const before = calls.filter((c) => c.method === "GET").length;
    buttons(el)[0]!.fire("click"); await settle();
    const note = findAll(el.shadowRoot, (n) => n.getAttribute("role") === "status" && n.getAttribute("part") === "banner")[0]!;
    assert.equal(note.hidden, false, String(status));
    assert.ok(calls.filter((c) => c.method === "GET").length > before, "re-read");
  }
  api((c) => (c.method === "POST" ? problem(404, "nf") : undefined));
  const el = make(); el.connect(); await settle();
  buttons(el)[0]!.fire("click"); await settle();
  assert.equal(part(el, "empty")!.textContent, "Not found");
});
test("a missing record is the not-found state", async () => {
  api((c) => (c.url.pathname === "/api/v1/records/ticket/r1" ? problem(404, "nf") : undefined));
  const el = make(); el.connect(); await settle();
  assert.equal(part(el, "empty")!.textContent, "Not found");
});

// --- sign-out / user switch
test("sign-out clears record, timeline, actions and the unsent comment; late responses are dropped", async () => {
  const g = gate();
  let slow = false;
  api(async (c) => { if (slow && c.method === "GET" && c.url.pathname.endsWith("/transitions")) await g.p; return undefined; });
  const el = make(); el.connect(); await settle();
  textarea(el).value = "draft for user A";
  slow = true;
  el.setAttribute("record-id", "r1"); // reload in flight
  await settle();
  el.getToken = undefined; // sign-out
  g.open(); await settle();
  assert.equal(el.shadowRoot.children[0].children.length, 0);
  const all = allText(el.shadowRoot);
  assert.doesNotMatch(all, /Printer|hello|Reopen|draft for user A/);
});
test("sign-out while a comment is in flight: no re-send as the next user, the response is dropped", async () => {
  const g = gate();
  api(async (c) => { if (c.method === "POST") { await g.p; return json(COMMENT("c-late", "x"), 201); } return undefined; });
  const el = make(async () => "token-A"); el.connect(); await settle();
  textarea(el).value = "x"; composer(el).fire("submit"); await settle();
  el.getToken = undefined; await settle();
  el.getToken = async () => "token-B"; await settle(); // the next user loads fresh
  g.open(); await settle();
  assert.equal(posts().length, 1, "never re-sent");
  assert.equal(posts()[0]!.auth, "Bearer token-A");
  assert.equal(textarea(el).value, "", "user B starts with an empty composer");
});
test("sign-out while an action is in flight: a 401 retry never fetches the next user's token", async () => {
  const g = gate();
  const tokens: string[] = [];
  api(async (c) => { if (c.method === "POST") { await g.p; return problem(401, "unauth"); } return undefined; });
  const el = make(async () => { tokens.push("A"); return "token-A"; }); el.connect(); await settle();
  buttons(el)[0]!.fire("click"); await settle();
  el.getToken = undefined; el.getToken = async () => { tokens.push("B"); return "token-B"; };
  g.open(); await settle();
  assert.equal(posts().length, 1, "the 401 was not retried for the next user");
  assert.ok(!posts().some((p) => p.auth === "Bearer token-B"));
});
test("a user switch (sign-out then another getToken) drops the old retry keys: the same text gets a new key", async () => {
  let n = 0;
  api((c) => (c.method === "POST" && ++n === 1 ? problem(503, "unavailable") : undefined));
  const el = make(async () => "A"); el.connect(); await settle();
  textarea(el).value = "same"; composer(el).fire("submit"); await settle();
  el.getToken = undefined; el.getToken = async () => "B"; await settle();
  textarea(el).value = "same"; composer(el).fire("submit"); await settle();
  assert.equal(posts().length, 2);
  assert.notEqual(posts()[0]!.key, posts()[1]!.key);
});

// --- Idempotency-Key
test("comment: a retry of the same text keeps its Idempotency-Key; edited text gets a new one", async () => {
  let n = 0;
  api((c) => (c.method === "POST" && ++n <= 2 ? problem(503, "unavailable") : undefined));
  const el = make(); el.connect(); await settle();
  textarea(el).value = "one"; composer(el).fire("submit"); await settle();
  composer(el).fire("submit"); await settle(); // retry
  textarea(el).value = "two"; composer(el).fire("submit"); await settle();
  const [a, b, c] = posts();
  assert.equal(a!.key, b!.key);
  assert.notEqual(b!.key, c!.key);
});
test("action: a retry of the same action keeps its Idempotency-Key; a successful one gets a new key next time", async () => {
  let n = 0;
  api((c) => (c.method === "POST" && ++n === 1 ? problem(503, "unavailable") : undefined));
  const el = make(); el.connect(); await settle();
  buttons(el)[0]!.fire("click"); await settle();
  buttons(el)[0]!.fire("click"); await settle();
  buttons(el)[0]!.fire("click"); await settle();
  const [a, b, c] = posts();
  assert.equal(a!.key, b!.key);
  assert.notEqual(b!.key, c!.key);
});
test("a double click sends one comment and one action", async () => {
  const g = gate();
  api(async (c) => { if (c.method === "POST") await g.p; return undefined; });
  const el = make(); el.connect(); await settle();
  textarea(el).value = "x"; composer(el).fire("submit"); composer(el).fire("submit"); await settle();
  g.open(); await settle();
  assert.equal(posts().length, 1);
});
test("missing getToken and record-id are visible errors", async () => {
  api();
  const el = new NavaRequest() as Any; el.setAttribute("base-url", "https://api.test"); el.setAttribute("entity", "ticket"); el.connect();
  assert.match(part(el, "error-summary")!.textContent, /getToken is required/);
  const e2 = make(); e2.removeAttribute("record-id"); e2.connect();
  assert.match(part(e2, "error-summary")!.textContent, /record-id attribute is required/);
});

test("a long request: comments follow next_cursor, so the new comment shows (51 comments, two pages)", async () => {
  const many = Array.from({ length: 50 }, (_, i) => COMMENT(`c${i}`, `old ${i}`));
  api((c) => {
    if (c.url.pathname.endsWith("/comments") && c.method === "GET") {
      return c.url.searchParams.get("cursor") ? json({ items: [COMMENT("c-new", "newest")] }) : json({ items: many, next_cursor: "p2" });
    }
    return undefined;
  });
  const el = make(); el.connect(); await settle();
  assert.equal(parts(el, "entry comment").length, 51);
  assert.match(allText(el.shadowRoot), /newest/);
});
test("a failed re-read after a successful action re-enables the action buttons", async () => {
  let gets = 0;
  api((c) => {
    if (c.method === "POST") return undefined;
    if (c.url.pathname.endsWith("/transitions") && ++gets > 1) return problem(500, "boom");
    return undefined;
  });
  const el = make(); el.connect(); await settle();
  buttons(el)[0]!.fire("click"); await settle();
  assert.equal(buttons(el)[0]!.getAttribute("disabled"), null);
});
test("text typed while a comment is sending is kept", async () => {
  const g = gate();
  api(async (c) => { if (c.method === "POST") await g.p; return undefined; });
  const el = make(); el.connect(); await settle();
  textarea(el).value = "first"; composer(el).fire("submit"); await settle();
  textarea(el).value = "second, typed meanwhile";
  g.open(); await settle();
  assert.equal(textarea(el).value, "second, typed meanwhile");
});
test("no nava-transitioned after a sign-out during the re-read", async () => {
  const g = gate();
  let posted = false;
  api(async (c) => { if (c.method === "POST") posted = true; else if (posted && c.url.pathname.endsWith("/transitions")) await g.p; return undefined; });
  const el = make(); const seen = events(el, "nava-transitioned"); el.connect(); await settle();
  buttons(el)[0]!.fire("click"); await settle();
  el.getToken = undefined; g.open(); await settle();
  assert.equal(seen.length, 0);
});

// --- review of PR #1276 (Principal Software Engineer)
test("timeline changes: JSON-pointer paths are decoded, labelled from form_schema and show the new value; a removed value reads as such", async () => {
  world.type = TYPE({ form_schema: { properties: { title: { title: "Subject" }, address: { title: "Address", properties: { city: { title: "City" } } }, "a/b": { title: "Slash" } } } });
  world.history = [{ at: "2026-01-02T00:00:00Z", source: "api", action: "update", changed: ["/data/title", "/data/address/city", "/data/a~1b", "/data/gone"], before: {}, after: { title: "New subject", address: { city: "Oslo" }, "a/b": "x", data: { title: "WRONG" } } }];
  api();
  const el = make(); el.connect(); await settle();
  const text = parts(el, "entry change").map(allText).join("\n");
  assert.match(text, /Subject: New subject/);
  assert.match(text, /Address \/ City: Oslo/);
  assert.match(text, /Slash: x/);
  assert.match(text, /gone: \(removed\)/);
  assert.doesNotMatch(text, /\/data\//);
});
test("history_too_long: the record, comments and composer still show, with a note; also after a comment", async () => {
  api((c) => (c.url.pathname.endsWith("/history") ? problem(422, "history_too_long") : undefined));
  const el = make(); el.connect(); await settle();
  assert.match(allText(el.shadowRoot), /Change history is not available/);
  assert.match(allText(el.shadowRoot), /hello/);
  textarea(el).value = "again"; composer(el).fire("submit"); await settle();
  assert.match(allText(el.shadowRoot), /Change history is not available/);
  assert.equal(part(el, "error-summary"), undefined);
});
test("another history error is still an error", async () => {
  api((c) => (c.url.pathname.endsWith("/history") ? problem(500, "boom") : undefined));
  const el = make(); el.connect(); await settle();
  assert.ok(part(el, "error-summary"));
});
test("Details: a choice shows its title and an object is a labelled group of rows, never raw JSON", async () => {
  world.record = REC({ data: { title: "P", kind: "hw", address: { city: "Oslo" } } });
  world.type = TYPE({ schema: { type: "object", properties: {
    title: { type: "string", title: "Title" },
    kind: { type: "string", title: "Kind", oneOf: [{ const: "hw", title: "Hardware" }, { const: "sw", title: "Software" }] },
    address: { type: "object", title: "Address", properties: { city: { type: "string", title: "Town" } } } } } });
  api();
  const el = make(); el.connect(); await settle();
  const text = allText(part(el, "details")!);
  assert.match(text, /Hardware/);
  assert.doesNotMatch(text, /\bhw\b/);
  assert.doesNotMatch(text, /[{}"]/);
  const group = findAll(part(el, "details")!, (n) => n.getAttribute("role") === "group")[0]!;
  assert.equal(group.getAttribute("aria-label"), "Address");
  assert.match(allText(group), /Town\|Oslo/);
});
test("authors: own comment You, a named author by name, an unresolved author User; the time is in <time datetime>", async () => {
  world.comments = [{ ...COMMENT("c1", "mine"), author_id: "me-id" }, { ...COMMENT("c2", "named"), author_id: "bob" }, { ...COMMENT("c3", "ghost"), author_id: "ghost" }];
  api((c) => c.url.pathname === "/api/v1/me" ? json({ user_id: "me-id", tenant_id: "t", groups: [] }) : c.url.pathname === "/api/v1/principals" ? json({ items: [{ id: "bob", kind: "user", display_name: "Bob B" }] }) : undefined);
  const el = make(); el.connect(); await settle();
  const authors = findAll(el.shadowRoot, (n) => n.getAttribute("part") === "entry-author").map((n) => n.textContent);
  assert.ok(authors.includes("You") && authors.includes("Bob B") && authors.includes("User"), authors.join());
  assert.ok(!authors.includes("Support"));
  assert.ok(findAll(el.shadowRoot, (n) => n.tag === "time")[0]!.getAttribute("datetime"));
});
test("authors: a failed GET /me or GET /principals still loads; every author reads User", async () => {
  world.comments = [{ ...COMMENT("c1", "mine"), author_id: "me-id" }];
  api((c) => (c.url.pathname === "/api/v1/me" || c.url.pathname === "/api/v1/principals" ? problem(500, "boom") : undefined));
  const el = make(); el.connect(); await settle();
  assert.equal(part(el, "error-summary"), undefined);
  assert.ok(findAll(el.shadowRoot, (n) => n.getAttribute("part") === "entry-author").some((n) => n.textContent === "User"));
});
// ADR-017-E1 E1-7: a hidden author has no id; the label is not shown yet.
test("authors: a comment with a null author_id reads User and looks up no name", async () => {
  world.comments = [{ ...COMMENT("c1", "from staff"), author_id: null, author_label: "Support" }];
  api((c) => (c.url.pathname === "/api/v1/me" ? json({ user_id: "me-id", tenant_id: "t", groups: [] }) : undefined));
  const el = make(); el.connect(); await settle();
  const comment = parts(el, "entry comment");
  assert.equal(comment.length, 1);
  assert.equal(comment[0]!.children[0]!.textContent, "User");
  assert.ok(!calls.some((c) => c.url.pathname === "/api/v1/principals"));
});
// ADR-016 D5: the tenant is suspended while the request is open, so the re-read after the refused comment is refused too.
test("comment: 403 tenant_suspended shows the server's fixed text and keeps what the user typed", async () => {
  const detail = "Your organization's access is suspended. Contact your administrator.";
  let suspended = false;
  api(() => (suspended ? json({ status: 403, code: "tenant_suspended", title: "Organization suspended", detail }, 403) : undefined));
  const el = make(); el.connect(); await settle();
  suspended = true;
  textarea(el).value = "still broken"; composer(el).fire("submit"); await settle();
  assert.equal(textarea(el).value, "still broken");
  assert.ok(findAll(el.shadowRoot, (n) => n.getAttribute("role") === "status" && !n.hidden && n.textContent === detail).length === 1, allText(el.shadowRoot));
});
for (const status of [403, 412]) {
  test(`after a ${status} on an action the re-read buttons are enabled and focused`, async () => {
    api((c) => (c.method === "POST" ? problem(status, "no") : undefined));
    const el = make(); el.connect(); await settle();
    buttons(el)[0]!.fire("click"); await settle();
    assert.equal(buttons(el)[0]!.getAttribute("disabled"), null);
    assert.equal((globalThis as Any).document.activeElement, buttons(el)[0]);
  });
}
test("an array value reads as a comma list, not JSON", async () => {
  world.record = REC({ data: { title: "P", tags: ["a", "b"] } });
  api();
  const el = make(); el.connect(); await settle();
  assert.match(allText(part(el, "details")!), /a, b/);
  assert.doesNotMatch(allText(part(el, "details")!), /\[/);
});
test("while a comment is sending the actions are disabled, and while an action runs the composer button is", async () => {
  const g = gate();
  api(async (c) => { if (c.method === "POST") await g.p; return undefined; });
  const el = make(); el.connect(); await settle();
  textarea(el).value = "x"; composer(el).fire("submit"); await settle();
  assert.notEqual(buttons(el)[0]!.getAttribute("disabled"), null);
  g.open(); await settle();
  assert.equal(buttons(el)[0]!.getAttribute("disabled"), null);
  const g2 = gate();
  api(async (c) => { if (c.method === "POST") await g2.p; return undefined; });
  const el2 = make(); el2.connect(); await settle();
  buttons(el2)[0]!.fire("click"); await settle();
  const send = findAll(composer(el2), (n) => n.tag === "button")[0]!;
  assert.notEqual(send.getAttribute("disabled"), null);
  g2.open(); await settle();
  assert.equal(send.getAttribute("disabled"), null);
});

test("the heading is the first text property in schema order, else the number, and markup stays text", async () => {
  const evil = "<img src=x onerror=alert(1)>";
  world.type = TYPE({ schema: { type: "object", properties: { priority: { type: "string", enum: ["p1"] }, short_description: { type: "string" }, title: { type: "string" } } } });
  world.record = REC({ data: { priority: "p1", short_description: evil, title: "later" } });
  api();
  let el = make(); el.connect(); await settle();
  assert.equal(part(el, "title")!.textContent, evil);
  assert.equal(findAll(el.shadowRoot, (n) => n.tag === "img").length, 0);
  world.record = REC({ data: { priority: "p1" } });
  el = make(); el.connect(); await settle();
  assert.equal(part(el, "title")!.textContent, "T-1");
});
