import { test } from "node:test";
import assert from "node:assert/strict";
import { parseLayout, layoutView, portalView, hiddenByRules } from "../src/index.ts";

const schema = {
  type: "object",
  properties: {
    name: { type: "string" },
    kind: { type: "string", enum: ["a", "b"] },
    dob: { type: "string", format: "date" },
    street: { type: "string" },
    notes: { type: "string" },
    address: { type: "object", properties: { city: { type: "string" } } },
  },
};
const all = () => true;
const layout = {
  format: 1,
  pinned: ["name"],
  sections: [
    { key: "who", title: "Who", fields: ["dob", "kind"] },
    { key: "where", title: "Where", fields: ["street", "address"] },
  ],
  portal: { fields: ["name", "dob", "kind", "street"], steps: ["who", "where"] },
};

test("null layout: one flat section in schema order, nothing pinned", () => {
  const v = layoutView(schema, null, all);
  assert.deepEqual(v.pinned, []);
  assert.deepEqual(v.sections.map((s) => [s.key, s.title, s.fields]), [["", "", ["name", "kind", "dob", "street", "notes", "address"]]]);
});

test("pinned, sections and a trailing Other", () => {
  const v = layoutView(schema, parseLayout(layout), all);
  assert.deepEqual(v.pinned, ["name"]);
  assert.deepEqual(v.sections.map((s) => s.key), ["who", "where", "other"]);
  assert.deepEqual(v.sections[0]!.fields, ["dob", "kind"]);
  assert.deepEqual(v.sections[2]!.fields, ["notes"]);
});

test("a masked field is dropped and an all-masked section disappears", () => {
  const v = layoutView(schema, parseLayout(layout), (k) => !["street", "address", "notes"].includes(k));
  assert.deepEqual(v.sections.map((s) => s.key), ["who"]);
  const w = layoutView(schema, parseLayout(layout), (k) => k !== "name");
  assert.deepEqual(w.pinned, []);
});

test("unknown property, duplicates and unknown members in the layout are ignored", () => {
  const l = parseLayout({ ...layout, future: 1, pinned: ["name", "ghost"], sections: [{ key: "who", title: "Who", fields: ["dob", "dob", "ghost"], extra: true }] });
  const v = layoutView(schema, l, all);
  assert.deepEqual(v.pinned, ["name"]);
  assert.deepEqual(v.sections[0]!.fields, ["dob"]);
});

test("a section whose fields a rule hides disappears, and returns when one is shown", () => {
  const s = { type: "object", properties: { cat: { type: "string", enum: ["x", "y"] }, fx: { type: "string", "x-nava-rule": { effect: "SHOW", when: { field: "cat", const: "x" } } } } };
  const l = parseLayout({ format: 1, pinned: [], sections: [{ key: "c", title: "C", fields: ["fx"] }, { key: "d", title: "D", fields: ["cat"] }] });
  const hidden = hiddenByRules(s, { cat: "y" });
  assert.deepEqual([...hidden], ["fx"]);
  assert.deepEqual(layoutView(s, l, (k) => !hidden.has(k)).sections.map((x) => x.key), ["d"]);
  const shown = hiddenByRules(s, { cat: "x" });
  assert.deepEqual(layoutView(s, l, (k) => !shown.has(k)).sections.map((x) => x.key), ["c", "d"]);
});

test("category fields a layout does not place go in Other, after the placed ones", () => {
  const s = { type: "object", properties: { a: { type: "string" }, cf: { type: "string" } } };
  const v = layoutView(s, parseLayout({ format: 1, pinned: [], sections: [{ key: "s", title: "S", fields: ["a"] }] }), all);
  assert.deepEqual(v.sections.map((x) => [x.key, x.fields]), [["s", ["a"]], ["other", ["cf"]]]);
});

test("portal steps: pinned portal fields join the first step, off-portal fields are left out", () => {
  const p = portalView(schema, parseLayout(layout), all)!;
  assert.deepEqual(p.map((s) => [s.key, s.fields]), [["who", ["name", "dob", "kind"]], ["where", ["street"]]]);
});

test("portal: a step with no visible field is dropped; no portal member means no portal view", () => {
  const p = portalView(schema, parseLayout(layout), (k) => k !== "street")!;
  assert.deepEqual(p.map((s) => s.key), ["who"]);
  assert.equal(portalView(schema, parseLayout({ format: 1, pinned: [], sections: [] }), all), null);
  assert.equal(portalView(schema, null, all), null);
});

test("portal without steps is one page: pinned then section order", () => {
  const p = portalView(schema, parseLayout({ ...layout, portal: { fields: ["street", "name", "dob"] } }), all)!;
  assert.equal(p.length, 1);
  assert.deepEqual(p[0]!.fields, ["name", "dob", "street"]);
});
