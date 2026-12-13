// Adversarial tests for <nava-request> (TICK-1409, Security & Multi-Tenancy Reviewer).
import { test } from "node:test";
import assert from "node:assert/strict";
import { installDom, findAll } from "./fake-dom.ts";

installDom();
const { NavaRequest, NavaRaise } = await import("../src/v2/index.ts");
type Any = any;
const settle = async () => { for (let i = 0; i < 16; i++) await new Promise((r) => setTimeout(r, 0)); };
const gate = () => { let open!: () => void; const p = new Promise<void>((r) => (open = r)); return { p, open }; };
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });
const dump = (n: Any): string => (n.textContent ?? "") + (n.children ?? []).map(dump).join("|");
const one = (el: Any, tag: string) => findAll(el.shadowRoot, (n) => n.tag === tag)[0] as Any;
const EVIL = '<img src=x onerror=alert(1)><script>alert(2)</script>';

type Post = { path: string; auth: string | null; body: string };
let posts: Post[] = [];
let gets: URL[] = [];
interface World { onPost?: (path: string) => Promise<Response | undefined> | Response | undefined; onGet?: (path: string) => Response | undefined; evil?: boolean }
function world(w: World = {}) {
  posts = []; gets = [];
  const t = w.evil ? EVIL : "text";
  (globalThis as Any).fetch = async (req: Request) => {
    const url = new URL(req.url), p = url.pathname;
    if (req.method === "POST") {
      posts.push({ path: p, auth: req.headers.get("Authorization"), body: await req.clone().text() });
      const o = await w.onPost?.(p);
      if (o) return o;
      if (p.endsWith("/comments")) return json({ id: "c9", record_id: "r1", visibility: "public", body: "b", author_id: "u", created_at: "2026-01-05T00:00:00Z" }, 201);
      if (p.endsWith("/transitions")) return json({ record_id: "r1", state: "open", version: 2 });
      return json({ id: "r9", number: "T-9", data: {} }, 201);
    }
    gets.push(url);
    const o = w.onGet?.(p);
    if (o) return o;
    if (p.endsWith("/comments")) return json({ items: [
      { id: "c1", record_id: "r1", visibility: "public", body: t, author_id: "u", created_at: "2026-01-02T00:00:00Z" },
      { id: "c2", record_id: "r1", visibility: "internal", body: "WORKNOTE-list", author_id: "u", created_at: "2026-01-02T00:00:00Z" }] });
    if (p.endsWith("/history")) return json({ items: [
      { at: "2026-01-03T00:00:00Z", source: "api", action: "update", changed: ["data.title", t], after: { data: { title: t }, [t]: t } },
      { at: "2026-01-03T00:00:00Z", source: "api", action: "create", subject: "comment", changed: ["body"], after: { visibility: "internal", body: "WORKNOTE-history" } }] });
    if (p.endsWith("/transitions")) return json([{ to: "open", label: w.evil ? EVIL : "Reopen" }]);
    if (p.includes("/entity-types/")) return json({ key: "ticket", version: 1, name: "T", schema: { type: "object", properties: { title: { type: "string", title: t } } } });
    return json({ id: "r1", number: "T-1", version: 1, state: w.evil ? EVIL : "resolved", data: { title: w.evil ? EVIL : "Alice private", [t]: { nested: t } } });
  };
}
function make(getToken: Any, Ctor: Any = NavaRequest): Any {
  const el = new Ctor() as Any;
  for (const [k, v] of [["base-url", "https://api.test"], ["entity", "ticket"], ["record-id", "r1"]]) el.setAttribute(k, v);
  el.getToken = getToken;
  return el;
}

test("SEC-S3: markup in every server string (comment, history, field, label, state, title) creates no element", async () => {
  world({ evil: true });
  const el = make(async () => "t"); el.connect(); await settle();
  assert.equal(findAll(el.shadowRoot, (n: Any) => ["img", "script"].includes(n.tag)).length, 0);
  assert.ok(dump(el.shadowRoot).includes(EVIL), "shown literally");
});

test("SEC-S3: markup in a problem detail is text", async () => {
  world({ onPost: () => json({ status: 403, code: "x", title: EVIL, detail: EVIL }, 500) });
  const el = make(async () => "t"); el.connect(); await settle();
  one(el, "textarea").value = "x"; one(el, "form").fire("submit"); await settle();
  assert.equal(findAll(el.shadowRoot, (n: Any) => ["img", "script"].includes(n.tag)).length, 0);
});

test("work notes: an agent's reply that holds them (list or history) renders none, no read asks for them, a comment is public", async () => {
  world();
  const el = make(async () => "agent"); el.connect(); await settle();
  assert.ok(!dump(el.shadowRoot).includes("WORKNOTE"));
  assert.ok(gets.every((u) => !/internal|work.?note|visibility/i.test(u.search)));
  one(el, "textarea").value = "x"; one(el, "form").fire("submit"); await settle();
  assert.equal(JSON.parse(posts[0]!.body).visibility, "public");
});

// The host's function reads its current session when its refresh ends, as a keycloak-js host does: updateToken().then(() => kc.token).
function switchingHost() {
  const g = gate();
  const s = { user: "alice", slow: false };
  const getToken = async () => { if (s.slow) await g.p; return s.user; };
  return { g, s, getToken };
}
function switchUser(el: Any, s: { user: string; slow: boolean }) {
  el.getToken = undefined; // the documented sign-out
  s.user = "bob"; s.slow = false;
  el.getToken = async () => "bob";
}
test("user switch while getToken is pending: Alice's comment is never sent with Bob's token", async () => {
  world();
  const { g, s, getToken } = switchingHost();
  const el = make(getToken); el.connect(); await settle();
  s.slow = true;
  one(el, "textarea").value = "alice's private text"; one(el, "form").fire("submit"); await settle();
  switchUser(el, s); await settle(); g.open(); await settle();
  assert.deepEqual(posts, []);
});
test("user switch while getToken is pending: Alice's action is never sent with Bob's token", async () => {
  world();
  const { g, s, getToken } = switchingHost();
  const el = make(getToken); el.connect(); await settle();
  s.slow = true;
  findAll(el.shadowRoot, (n: Any) => n.tag === "button" && n.textContent === "Reopen")[0]!.fire("click"); await settle();
  switchUser(el, s); await settle(); g.open(); await settle();
  assert.deepEqual(posts, []);
});
test("user switch while the 401 refresh is pending: the retry is never sent with Bob's token", async () => {
  world({ onPost: () => json({ status: 401, code: "unauthenticated", title: "x" }, 401) });
  const { g, s, getToken } = switchingHost();
  const el = make(async (ctx?: Any) => { if (ctx?.rejected) s.slow = true; return getToken(); }); el.connect(); await settle();
  one(el, "textarea").value = "x"; one(el, "form").fire("submit"); await settle();
  switchUser(el, s); await settle(); g.open(); await settle();
  assert.deepEqual(posts.map((p) => p.auth), ["Bearer alice"]);
});
test("user switch while getToken is pending: <nava-raise> never creates Alice's request as Bob (in Bob's tenant)", async () => {
  world();
  const { g, s, getToken } = switchingHost();
  const el = make(getToken, NavaRaise); el.connect(); await settle();
  s.slow = true;
  one(el, "input").value = "alice's private text"; one(el, "form").fire("submit"); await settle();
  switchUser(el, s); await settle(); g.open(); await settle();
  assert.deepEqual(posts, []);
});

test("sign-out while a comment is in flight: no late nava-commented reaches the next user's page", async () => {
  const g = gate();
  world({ onPost: async () => { await g.p; return undefined; } });
  const el = make(async () => "alice"); const seen: Any[] = [];
  el.addEventListener("nava-commented", (e: Any) => seen.push(e.detail));
  el.connect(); await settle();
  one(el, "textarea").value = "x"; one(el, "form").fire("submit"); await settle();
  el.getToken = undefined; el.getToken = async () => "bob"; await settle();
  g.open(); await settle();
  assert.deepEqual(seen, []);
});

test("a host that signs out inside nava-error (a 401 on load): the element stays empty", async () => {
  world({ onGet: () => json({ status: 401, code: "unauthenticated", title: "x", detail: "ALICE-DETAIL" }, 401) });
  const el = make(async () => "alice");
  el.addEventListener("nava-error", () => { el.getToken = undefined; });
  el.connect(); await settle();
  assert.equal(dump(el.shadowRoot).replace(/\|/g, ""), "");
});

// Anyone who can read the record can post a public comment (records.yaml, addRecordComment): a colleague it is shared with, an auditor. The API does not
// say who is staff, so the element must not vouch for one: "Support: confirm your password at ..." would be believed.
test("author names: a commenter the API did not identify as staff is never labelled as staff", async () => {
  world({ onGet: (p) => (p === "/api/v1/me" ? json({ user_id: "me-id" }) : undefined) }); // the comment's author is "u"
  const el = make(async () => "t"); el.connect(); await settle();
  const authors = findAll(el.shadowRoot, (n: Any) => n.getAttribute("part") === "entry-author").map((n: Any) => n.textContent);
  assert.ok(!authors.some((a: string) => /support|agent|staff/i.test(a)), JSON.stringify(authors));
});
test("author names: when GET /me fails, the caller's own comment is not labelled as staff", async () => {
  world({ onGet: (p) => (p === "/api/v1/me" ? json({ status: 503, code: "unavailable", title: "x" }, 503) : undefined) });
  const el = make(async () => "t"); el.connect(); await settle();
  const authors = findAll(el.shadowRoot, (n: Any) => n.getAttribute("part") === "entry-author").map((n: Any) => n.textContent);
  assert.ok(!authors.some((a: string) => /support|agent|staff/i.test(a)), JSON.stringify(authors));
});
test("GET /me: the next user's comments are matched against the next user's id, and a late answer for Alice draws nothing", async () => {
  const g = gate();
  let who = "u";
  world();
  const base = (globalThis as Any).fetch;
  (globalThis as Any).fetch = async (req: Request) => {
    if (!new URL(req.url).pathname.endsWith("/me")) return base(req);
    const id = who;
    if (id === "u") await g.p;
    return json({ user_id: id });
  };
  const el = make(async () => "alice"); el.connect(); await settle();
  el.getToken = undefined; who = "bob"; el.getToken = async () => "bob"; await settle();
  g.open(); await settle();
  const authors = findAll(el.shadowRoot, (n: Any) => n.getAttribute("part") === "entry-author").map((n: Any) => n.textContent);
  assert.ok(authors.length > 0 && !authors.includes("You"), JSON.stringify(authors));
});
test("timeline values: markup in nested, choice and array values, and prototype names in a pointer, stay text", async () => {
  world({ onGet: (p) => (p.endsWith("/history") ? json({ items: [{ at: "2026-01-03T00:00:00Z", source: "api", action: "update",
    changed: ["/data/o", "/data/o/k", "/data/a", "/data/__proto__", "/data/constructor/prototype", "/data/secret", EVIL],
    after: { o: { k: EVIL, [EVIL]: { z: EVIL } }, a: [EVIL, { b: EVIL }], secret: { redacted: "mask" } } }] }) : undefined) });
  const el = make(async () => "t"); el.connect(); await settle();
  assert.equal(findAll(el.shadowRoot, (n: Any) => ["img", "script"].includes(n.tag)).length, 0);
  assert.ok(dump(el.shadowRoot).includes(EVIL));
  assert.equal(({} as Any).k, undefined);
});
