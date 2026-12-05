import { test, beforeEach } from "node:test";
import assert from "node:assert/strict";
import { installDom, findPart } from "./fake-dom.ts";

const storage = installDom();
const { NavaRecords } = await import("../src/index.ts");
const { NavaProblem } = await import("@nava/sdk");

type El = InstanceType<typeof NavaRecords> & { connect(): void; shadowRoot: any; setAttribute(k: string, v: string): void };
const tick = () => new Promise((r) => setTimeout(r, 0));

function make(attrs: Record<string, string>, getToken?: () => Promise<string>): El {
  const el = new NavaRecords() as unknown as El;
  for (const [k, v] of Object.entries(attrs)) el.setAttribute(k, v);
  if (getToken) (el as any).getToken = getToken;
  return el;
}
function events(el: El, name: string): any[] {
  const seen: any[] = [];
  (el as any).addEventListener(name, (e: any) => seen.push(e.detail));
  return seen;
}
const errorText = (el: El) => findPart(el.shadowRoot, "error")?.textContent;

beforeEach(() => { storage.local.calls.length = 0; storage.session.calls.length = 0; });

test("registers <nava-records> once", () => {
  assert.equal((globalThis as any).customElements.get("nava-records"), NavaRecords);
});

test("styles only through adoptedStyleSheets", () => {
  const el = make({});
  assert.equal(el.shadowRoot.adoptedStyleSheets.length, 1);
  assert.match(el.shadowRoot.adoptedStyleSheets[0].text, /--nava-color-error/);
});

test("missing getToken renders a visible error and fires nava-error; never a login", async () => {
  const el = make({ "base-url": "https://api.test", entity: "loan", view: "list" });
  const errs = events(el, "nava-error");
  const fetched: unknown[] = [];
  (globalThis as any).fetch = (...a: unknown[]) => { fetched.push(a); throw new Error("no network expected"); };
  el.connect();
  await tick();
  assert.match(errorText(el) ?? "", /getToken is required/);
  assert.equal(errs.length, 1);
  assert.equal(errs[0].code, "client_config");
  assert.equal(fetched.length, 0);
});

test("bad view and missing record-id are visible errors", () => {
  const el = make({ "base-url": "https://api.test", entity: "loan", view: "grid" }, async () => "t");
  el.connect();
  assert.match(errorText(el) ?? "", /view must be one of list, record, create/);
  const r = make({ "base-url": "https://api.test", entity: "loan", view: "record" }, async () => "t");
  r.connect();
  assert.match(errorText(r) ?? "", /record-id/);
});

test("nava-error carries the NavaProblem from an SDK error", async () => {
  (globalThis as any).fetch = async () =>
    new Response(JSON.stringify({ code: "forbidden", title: "Forbidden", detail: "origin_not_allowed" }), { status: 403, headers: { "Content-Type": "application/problem+json" } });
  const el = make({ "base-url": "https://api.test", entity: "loan", view: "record", "record-id": "r1" }, async () => "tok");
  const errs = events(el, "nava-error");
  el.connect();
  await tick(); await tick();
  assert.equal(errs.length, 1);
  assert.ok(errs[0] instanceof NavaProblem);
  assert.equal(errs[0].status, 403);
  assert.equal(errs[0].detail, "origin_not_allowed");
  assert.equal(errorText(el), "origin_not_allowed");
});

test("getToken is called per request with the bearer header; storage is untouched", async () => {
  let tokens = 0;
  const auth: string[] = [];
  (globalThis as any).fetch = async (req: Request) => {
    auth.push(req.headers.get("Authorization") ?? "");
    return new Response(JSON.stringify({ items: [], next_cursor: null }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  const el = make({ "base-url": "https://api.test", entity: "loan", view: "list" }, async () => `tok${++tokens}`);
  el.connect();
  await tick(); await tick();
  el.setAttribute("entity", "other");
  await tick(); await tick();
  // Each list refresh reads the entity type, then the first page: two requests, one token call each.
  assert.deepEqual(auth, ["Bearer tok1", "Bearer tok2", "Bearer tok3", "Bearer tok4"]);
  assert.deepEqual(storage.local.calls, []);
  assert.deepEqual(storage.session.calls, []);
});

test("nava-created is fired with {id, number}", () => {
  const el = make({});
  const seen = events(el, "nava-created");
  (el as any).created({ id: "i1", number: "LA-1" });
  assert.deepEqual(seen, [{ id: "i1", number: "LA-1" }]);
});

test("a getToken set before the element upgrades (own property) is used", async () => {
  const auth: string[] = [];
  (globalThis as any).fetch = async (req: Request) => {
    auth.push(req.headers.get("Authorization") ?? "");
    return new Response(JSON.stringify({ items: [], next_cursor: null }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  const el = make({ "base-url": "https://api.test", entity: "loan", view: "list" });
  const errs = events(el, "nava-error");
  Object.defineProperty(el, "getToken", { value: async () => "early", writable: true, configurable: true, enumerable: true });
  el.connect();
  await tick(); await tick();
  assert.deepEqual(auth, ["Bearer early", "Bearer early"]);
  assert.equal(errs.length, 0);
  assert.equal(Object.prototype.hasOwnProperty.call(el, "getToken"), false, "own property removed; accessor restored");
});

test("upgrade order: attributeChangedCallback before connectedCallback fires no false error and sends one request", async () => {
  const auth: string[] = [];
  (globalThis as any).fetch = async (req: Request) => {
    auth.push(req.headers.get("Authorization") ?? "");
    return new Response(JSON.stringify({ items: [], next_cursor: null }), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  const attrs = { "base-url": "https://api.test", entity: "loan", view: "list" };
  const el = make(attrs);
  const errs = events(el, "nava-error");
  Object.defineProperty(el, "getToken", { value: async () => "early", writable: true, configurable: true, enumerable: true });
  // What the browser does when it upgrades an element already in the document.
  (el as any).isConnected = true;
  for (const [k, v] of Object.entries(attrs)) (el as any).attributeChangedCallback(k, null, v);
  (el as any).connectedCallback();
  await tick(); await tick();
  assert.equal(errs.length, 0);
  assert.deepEqual(auth, ["Bearer early", "Bearer early"]);
});

test("after disconnectedCallback an attribute change does not refresh", async () => {
  let calls = 0;
  (globalThis as any).fetch = async () => { calls++; return new Response(JSON.stringify({ items: [], next_cursor: null }), { status: 200, headers: { "Content-Type": "application/json" } }); };
  const el = make({ "base-url": "https://api.test", entity: "loan", view: "list" }, async () => "t");
  el.connect();
  await tick(); await tick();
  (el as any).disconnectedCallback();
  el.setAttribute("entity", "other");
  await tick(); await tick();
  assert.equal(calls, 2, "entity type and first page, then nothing after disconnect");
});
