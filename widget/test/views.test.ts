import { test } from "node:test";
import assert from "node:assert/strict";
import { installDom, findPart, findAll } from "./fake-dom.ts";

installDom();
const { NavaRecords } = await import("../src/index.ts");

const tick = () => new Promise((r) => setTimeout(r, 0));
const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });
const rec = (id: string, data: Record<string, unknown>, state = "new") => ({
  id, number: `LA-${id}`, version: 1, schema_version: 1, state, data, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
});

const schema = {
  type: "object",
  properties: {
    amount: { type: "number", "x-nava-filterable": true },
    status: { type: "string", enum: ["open", "closed"], "x-nava-filterable": true },
    applicant: { type: "string", "x-nava-filterable": true },
    notes: { type: "string" },
    address: { type: "object", properties: { city: { type: "string" } } },
  },
};
const entityType = { key: "loan", schema, version: 1 };

function mount(view: string, fetchFn: (url: URL) => Response | Promise<Response>, extra: Record<string, string> = {}) {
  const urls: URL[] = [];
  (globalThis as any).fetch = async (req: Request) => {
    const u = new URL(req.url);
    urls.push(u);
    return fetchFn(u);
  };
  const el: any = new NavaRecords();
  for (const [k, v] of Object.entries({ "base-url": "https://api.test", entity: "loan", view, ...extra })) el.setAttribute(k, v);
  el.getToken = async () => "t";
  el.connect();
  return { el, urls, records: () => urls.filter((u) => u.pathname.startsWith("/api/v1/records")) };
}
const parts = (root: any, part: string) => findAll(root, (n) => n.getAttribute("part") === part);
const tag = (root: any, t: string) => findAll(root, (n) => n.tag === t);
const legends = (el: any) => tag(el.shadowRoot, "fieldset").map((f) => parts(f, "legend")[0]!.textContent);
/** The control labelled `text` inside the fieldset whose legend is `field`. */
const byLabel = (el: any, field: string, text: string) => {
  const fs = tag(el.shadowRoot, "fieldset").find((f) => parts(f, "legend")[0]!.textContent === field);
  assert.ok(fs, `no fieldset ${field}`);
  const l = parts(fs, "label").find((n) => n.textContent === text)!;
  assert.ok(l, `no label ${text} in ${field}`);
  return findAll(fs, (n) => n.getAttribute("id") === l.getAttribute("for"))[0]!;
};
const rowsOf = (el: any) => tag(tag(el.shadowRoot, "tbody")[0] ?? el.shadowRoot, "tr");
const settle = async () => { for (let i = 0; i < 6; i++) await tick(); };
const route = (page: (u: URL) => unknown) => (u: URL) => (u.pathname.startsWith("/api/v1/entity-types") ? json(200, entityType) : json(200, page(u)));
const page1 = { items: [rec("1", { amount: 5, applicant: "Ada" })], next_cursor: "c1", total: 2, total_state: "exact" };
const page2 = { items: [rec("2", { amount: 9 })], next_cursor: null, total: 2, total_state: "exact" };

test("list: filter inputs only for x-nava-filterable fields, one fieldset per field", async () => {
  const { el } = mount("list", route(() => page1));
  await settle();
  assert.deepEqual(legends(el), ["amount", "status", "applicant"]);
  assert.deepEqual(parts(el.shadowRoot, "legend").length, 3);
  // number fields: bounds only, no "Equals" that would silently override them
  const labelsIn = (f: string) => parts(tag(el.shadowRoot, "fieldset").find((x) => parts(x, "legend")[0]!.textContent === f)!, "label").map((n) => n.textContent);
  assert.deepEqual(labelsIn("amount"), ["From", "To"]);
});

test("list: selects have an Any option; booleans read Yes/No but send true/false", async () => {
  const bool = { ...entityType, schema: { type: "object", properties: { active: { type: "boolean", "x-nava-filterable": true } } } };
  const { el, records } = mount("list", (u) => (u.pathname.startsWith("/api/v1/entity-types") ? json(200, bool) : json(200, page1)));
  await settle();
  const select = byLabel(el, "active", "Value");
  assert.deepEqual(select.children.map((o: any) => o.textContent), ["Any", "Yes", "No"]);
  select.value = "1";
  findPart(el.shadowRoot, "form")!.fire("submit");
  await settle();
  assert.equal(records().at(-1)!.searchParams.get("filter[active]"), "false");
});

test("list: filter query matches the ADR-006 grammar (eq, in, range)", async () => {
  const { el, records } = mount("list", route(() => page1));
  await settle();
  byLabel(el, "amount", "From").value = "10";
  byLabel(el, "amount", "To").value = "20";
  byLabel(el, "applicant", "Any of (comma separated)").value = "Ada, Bob";
  byLabel(el, "status", "Value").value = "1";
  findPart(el.shadowRoot, "form")!.fire("submit");
  await settle();
  const q = records().at(-1)!.searchParams;
  assert.equal(q.get("filter[amount][gte]"), "10");
  assert.equal(q.get("filter[amount][lte]"), "20");
  assert.equal(q.get("filter[applicant][in]"), "Ada,Bob");
  assert.equal(q.get("filter[status]"), "closed");
  assert.equal(q.get("cursor"), null);
  assert.ok(![...q.keys()].some((k) => /notes|address/.test(k)));
});

test("list: next page sends the cursor and appends; the button hides on the last page and focus moves to the first new row", async () => {
  const { el, records } = mount("list", route((u) => (u.searchParams.get("cursor") === "c1" ? page2 : page1)));
  await settle();
  const next = findPart(el.shadowRoot, "next")!;
  assert.equal(next.hidden, false);
  next.fire("click");
  await settle();
  assert.equal(records().at(-1)!.searchParams.get("cursor"), "c1");
  assert.equal(rowsOf(el).length, 2);
  assert.equal(next.hidden, true);
  assert.equal((globalThis as any).document.activeElement, rowsOf(el)[1]);
  assert.equal(rowsOf(el)[1]!.getAttribute("tabindex"), "-1");
});

test("list: a table with th scope=col per column; an omitted key is an empty cell, columns stay aligned", async () => {
  const { el } = mount("list", route(() => ({
    items: [rec("1", { amount: "***", applicant: "Ada" }), rec("2", { applicant: "Bob" })], next_cursor: null, total: 2, total_state: "exact",
  })));
  await settle();
  const ths = tag(el.shadowRoot, "th");
  assert.deepEqual(ths.map((t) => t.textContent), ["Number", "State", "amount", "status", "applicant", "notes", "address"]);
  assert.ok(ths.every((t) => t.getAttribute("scope") === "col"));
  const [r1, r2] = rowsOf(el);
  const cells = (r: any) => tag(r, "td");
  assert.equal(cells(r1).length, 7);
  assert.equal(cells(r1)[2]!.textContent + parts(cells(r1)[2]!, "value")[0]!.textContent, "***");
  // masked/omitted: empty cell, no text, in the same column
  assert.equal(cells(r2).length, 7);
  assert.equal(cells(r2)[2]!.children.length, 0);
  assert.equal(cells(r2)[2]!.textContent, "");
  assert.equal(parts(cells(r2)[4]!, "value")[0]!.textContent, "Bob");
});

test("list: a null value is an empty cell", async () => {
  const { el } = mount("list", route(() => ({ items: [rec("1", { notes: null })], next_cursor: null, total: 1, total_state: "exact" })));
  await settle();
  assert.equal(tag(rowsOf(el)[0], "td")[5]!.textContent, "");
});

test("list: total and status are live regions; unknown total is never 0", async () => {
  const { el } = mount("list", route(() => ({ items: [rec("1", {})], next_cursor: null, total: null, total_state: "unknown" })));
  await settle();
  const total = findPart(el.shadowRoot, "total")!;
  assert.equal(total.textContent, "1+ records");
  assert.equal(total.getAttribute("role"), "status");
});

test("status part has role=status while loading", async () => {
  let release: (r: Response) => void = () => {};
  const { el } = mount("list", () => new Promise<Response>((r) => { release = r; }));
  await settle();
  assert.equal(findPart(el.shadowRoot, "status")!.getAttribute("role"), "status");
  release(json(200, entityType));
});

test("list: empty states, with and without filters", async () => {
  const { el } = mount("list", route(() => ({ items: [], next_cursor: null, total: 0, total_state: "exact" })));
  await settle();
  assert.equal(findPart(el.shadowRoot, "empty")!.textContent, "No records yet.");
  byLabel(el, "applicant", "Equals").value = "Zed";
  findPart(el.shadowRoot, "form")!.fire("submit");
  await settle();
  assert.equal(findPart(el.shadowRoot, "empty")!.textContent, "No records match these filters.");
});

test("list: Apply during a load replaces it; the new filter is never sent with the old cursor, the old response is dropped", async () => {
  const pending: Array<{ u: URL; done: (r: Response) => void }> = [];
  const { el, records } = mount("list", (u) =>
    u.pathname.startsWith("/api/v1/entity-types") ? json(200, entityType) : new Promise<Response>((done) => pending.push({ u, done })));
  await settle();
  pending.shift()!.done(json(200, page1)); // first page, cursor c1
  await settle();
  // Next page starts (filter A: none), then Apply with filter B while it is in flight.
  findPart(el.shadowRoot, "next")!.fire("click");
  await settle();
  byLabel(el, "applicant", "Equals").value = "Ada";
  findPart(el.shadowRoot, "form")!.fire("submit");
  await settle();
  assert.equal(findPart(el.shadowRoot, "next")!.hidden, true, "old cursor is gone at once");
  const [oldLoad, newLoad] = pending;
  assert.equal(newLoad!.u.searchParams.get("cursor"), null);
  assert.equal(newLoad!.u.searchParams.get("filter[applicant]"), "Ada");
  newLoad!.done(json(200, { items: [rec("9", { applicant: "Ada" })], next_cursor: null, total: 1, total_state: "exact" }));
  await settle();
  oldLoad!.done(json(200, page2)); // late response of the replaced load
  await settle();
  assert.equal(rowsOf(el).length, 1);
  assert.equal(parts(rowsOf(el)[0], "value").some((v: any) => v.textContent === "Ada"), true);
  assert.equal(records().length, 3);
});

test("list: the server's problem is shown (field_not_filterable)", async () => {
  const { el } = mount("list", (u) =>
    u.pathname.startsWith("/api/v1/entity-types") ? json(200, entityType) : json(400, { code: "field_not_filterable", title: "x", detail: "amount is not filterable" }));
  await settle();
  assert.equal(findPart(el.shadowRoot, "error")!.textContent, "amount is not filterable");
});

test("record: fields as returned; objects and arrays as read-only JSON; no schema defaults filled in", async () => {
  const { el } = mount("record", (u) =>
    u.pathname.startsWith("/api/v1/entity-types") ? json(200, entityType) : json(200, rec("7", { amount: 3, address: { city: "Oslo" }, tags: ["a"] })), { "record-id": "7" });
  await settle();
  assert.equal(tag(el.shadowRoot, "dl").length, 1);
  assert.ok(tag(el.shadowRoot, "dt").length >= 3 && tag(el.shadowRoot, "dd").length >= 3);
  const fields = findAll(el.shadowRoot, (n) => n.getAttribute("data-field") !== null);
  assert.deepEqual(fields.map((f) => f.getAttribute("data-field")), ["amount", "address", "tags"]);
  const json1 = findAll(fields[1]!, (n) => n.getAttribute("part") === "json")[0]!;
  assert.match(json1.textContent, /"city": "Oslo"/);
  assert.ok(findAll(fields[2]!, (n) => n.getAttribute("part") === "json")[0]);
});

test("styles: 44px targets, focus ring, scrolling json", () => {
  const css = (new NavaRecords() as any).shadowRoot.adoptedStyleSheets[0].text as string;
  assert.match(css, /\[part~="button"\][^}]*min-height: 44px/s);
  assert.match(css, /\[part~="control"\][^}]*min-height: 44px/s);
  assert.match(css, /:focus-visible[^}]*outline:[^}]*--nava-color-text/s);
  assert.match(css, /\[part~="json"\][^}]*overflow: auto/s);
});

test("record: a 404 shows the server's problem", async () => {
  const { el } = mount("record", (u) =>
    u.pathname.startsWith("/api/v1/entity-types") ? json(200, entityType) : json(404, { code: "not_found", title: "Not Found", detail: "record not found" }), { "record-id": "9" });
  await settle();
  assert.equal(findPart(el.shadowRoot, "error")!.textContent, "record not found");
});
