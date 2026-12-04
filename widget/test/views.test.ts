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
const labels = (el: any) => findAll(el.shadowRoot, (n) => n.getAttribute("part") === "label").map((n) => n.textContent);
const byLabel = (el: any, text: string) => {
  const l = findAll(el.shadowRoot, (n) => n.getAttribute("part") === "label").find((n) => n.textContent === text)!;
  assert.ok(l, `no label ${text}`);
  const id = l.getAttribute("for");
  return findAll(el.shadowRoot, (n) => n.getAttribute("id") === id)[0]!;
};
const settle = async () => { for (let i = 0; i < 6; i++) await tick(); };
const route = (page: (u: URL) => unknown) => (u: URL) => (u.pathname.startsWith("/api/v1/entity-types") ? json(200, entityType) : json(200, page(u)));
const page1 = { items: [rec("1", { amount: 5, applicant: "Ada" })], next_cursor: "c1", total: 2, total_state: "exact" };
const page2 = { items: [rec("2", { amount: 9 })], next_cursor: null, total: 2, total_state: "exact" };

test("list: filter inputs only for x-nava-filterable fields", async () => {
  const { el } = mount("list", route(() => page1));
  await settle();
  const ls = labels(el);
  assert.ok(ls.includes("amount from") && ls.includes("status") && ls.includes("applicant"));
  assert.ok(!ls.some((l) => /notes|address/.test(l)), `unflagged field got an input: ${ls}`);
});

test("list: filter query matches the ADR-006 grammar (eq, in, range)", async () => {
  const { el, records } = mount("list", route(() => page1));
  await settle();
  byLabel(el, "amount from").value = "10";
  byLabel(el, "amount to").value = "20";
  byLabel(el, "applicant is any of (comma separated)").value = "Ada, Bob";
  byLabel(el, "status").value = "1";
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

test("list: next page sends the cursor and appends; the button disappears on the last page", async () => {
  const { el, records } = mount("list", route((u) => (u.searchParams.get("cursor") === "c1" ? page2 : page1)));
  await settle();
  const next = findPart(el.shadowRoot, "next")!;
  assert.equal(next.hidden, false);
  next.fire("click");
  await settle();
  assert.equal(records().at(-1)!.searchParams.get("cursor"), "c1");
  assert.equal(findAll(el.shadowRoot, (n) => n.getAttribute("part") === "row").length, 2);
  assert.equal(next.hidden, true);
});

test("list: a masked field is shown as returned, an absent one stays absent", async () => {
  const { el } = mount("list", route(() => ({ items: [rec("1", { amount: "***", notes: null })], next_cursor: null, total: 1, total_state: "exact" })));
  await settle();
  const cells = findAll(el.shadowRoot, (n) => n.getAttribute("data-field") !== null);
  assert.deepEqual(cells.map((c) => c.getAttribute("data-field")), ["amount", "notes"]);
  assert.equal(findAll(cells[0]!, (n) => n.getAttribute("part") === "value")[0]!.textContent, "***");
});

test("list: unknown total is never shown as 0", async () => {
  const { el } = mount("list", route(() => ({ items: [rec("1", {})], next_cursor: null, total: null, total_state: "unknown" })));
  await settle();
  assert.equal(findPart(el.shadowRoot, "total")!.textContent, "1+ records");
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
  const fields = findAll(el.shadowRoot, (n) => n.getAttribute("data-field") !== null);
  assert.deepEqual(fields.map((f) => f.getAttribute("data-field")), ["amount", "address", "tags"]);
  const json1 = findAll(fields[1]!, (n) => n.getAttribute("part") === "json")[0]!;
  assert.match(json1.textContent, /"city": "Oslo"/);
  assert.ok(findAll(fields[2]!, (n) => n.getAttribute("part") === "json")[0]);
});

test("record: a 404 shows the server's problem", async () => {
  const { el } = mount("record", (u) =>
    u.pathname.startsWith("/api/v1/entity-types") ? json(200, entityType) : json(404, { code: "not_found", title: "Not Found", detail: "record not found" }), { "record-id": "9" });
  await settle();
  assert.equal(findPart(el.shadowRoot, "error")!.textContent, "record not found");
});
