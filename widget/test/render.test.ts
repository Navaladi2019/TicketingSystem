import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { installDom, findAll } from "./fake-dom.ts";

installDom();
const { renderCreateForm, fieldKind } = await import("../src/render.ts");

const controls = (root: any) => findAll(root, (n) => n.getAttribute("part") === "control");
const byLabel = (root: any, text: string) => {
  const label = findAll(root, (n) => n.tag === "label" && n.textContent === text)[0];
  assert.ok(label, `label ${text}`);
  return findAll(root, (n) => n.getAttribute("id") === label.getAttribute("for"))[0] as any;
};
const render = (properties: Record<string, unknown>, required: string[] = []) => {
  const r = renderCreateForm({ type: "object", required, properties });
  assert.ok(r.ok, r.ok ? "" : r.message);
  return r.form as any;
};

// One schema per D8 kind -> the right control.
const kinds: Array<[string, Record<string, unknown>, string, string | undefined]> = [
  ["plain string", { type: "string", title: "A" }, "input", "text"],
  ["textarea hint", { type: "string", title: "A", "x-nava-widget": "textarea" }, "textarea", undefined],
  ["date", { type: "string", title: "A", format: "date" }, "input", "date"],
  ["date-time", { type: "string", title: "A", format: "date-time" }, "input", "datetime-local"],
  ["email", { type: "string", title: "A", format: "email" }, "input", "email"],
  ["number", { type: "number", title: "A" }, "input", "number"],
  ["integer", { type: "integer", title: "A" }, "input", "number"],
  ["boolean", { type: "boolean", title: "A" }, "input", "checkbox"],
  ["enum", { type: "string", title: "A", enum: ["x", "y"] }, "select", undefined],
  ["oneOf const", { type: "string", title: "A", oneOf: [{ const: "x", title: "X" }, { const: "y", title: "Y" }] }, "select", undefined],
];
for (const [name, schema, tag, type] of kinds) {
  test(`kind: ${name} renders a ${tag}${type ? ` type=${type}` : ""}`, () => {
    const c = byLabel(render({ a: schema }).element, "A");
    assert.equal(c.tag, tag);
    if (type) assert.equal(c.getAttribute("type"), type);
  });
}

test("integer input has step 1; number accepts decimals", () => {
  const f = render({ i: { type: "integer", title: "I" }, n: { type: "number", title: "N" } });
  assert.equal(byLabel(f.element, "I").getAttribute("step"), "1");
  assert.equal(byLabel(f.element, "N").getAttribute("step"), "any");
});

test("oneOf select shows titles and returns the typed const; enum of integers returns numbers", () => {
  const f = render({
    p: { type: "string", title: "P", oneOf: [{ const: "home", title: "Home purchase" }, { const: "car", title: "Vehicle" }] },
    n: { type: "integer", title: "N", enum: [1, 2, 3] },
  });
  const p = byLabel(f.element, "P");
  assert.deepEqual(p.children.map((o: any) => o.textContent), ["", "Home purchase", "Vehicle"]);
  p.value = "1";
  const n = byLabel(f.element, "N");
  n.value = "2";
  assert.deepEqual(f.value(), { p: "car", n: 3 });
});

test("value(): typed, empty fields omitted, booleans always sent, date-time as RFC 3339", () => {
  const f = render({
    s: { type: "string", title: "S" }, e: { type: "string", title: "E" }, n: { type: "number", title: "N" },
    b: { type: "boolean", title: "B" }, d: { type: "string", format: "date-time", title: "D" },
  });
  byLabel(f.element, "S").value = "hello";
  byLabel(f.element, "N").value = "2.5";
  byLabel(f.element, "D").value = "2026-01-02T03:04";
  assert.deepEqual(Object.keys(f.value()).sort(), ["b", "d", "n", "s"]);
  assert.equal(f.value().s, "hello");
  assert.equal(f.value().n, 2.5);
  assert.equal(f.value().b, false);
  assert.match(f.value().d, /^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z$/);
});

test("non-numeric text in a number field is sent as typed: no client validation", () => {
  const f = render({ n: { type: "number", title: "N" } });
  byLabel(f.element, "N").value = "abc";
  assert.equal(f.value().n, "abc");
});

test("defaults are preselected", () => {
  const f = render({ s: { type: "string", title: "S", enum: ["a", "b"], default: "b" }, t: { type: "string", title: "T", default: "x" } });
  assert.deepEqual(f.value(), { s: "b", t: "x" });
});

test("required fields get the HTML required attribute", () => {
  const f = render({ a: { type: "string", title: "A" }, b: { type: "string", title: "B" } }, ["a"]);
  assert.equal(byLabel(f.element, "A").hasAttribute("required"), true);
  assert.equal(byLabel(f.element, "B").hasAttribute("required"), false);
});

test("one nested object level renders a fieldset and nests the value", () => {
  const f = render({ addr: { type: "object", title: "Address", properties: { city: { type: "string", title: "City" } } } });
  const set = findAll(f.element, (n: any) => n.tag === "fieldset");
  assert.equal(set.length, 1);
  byLabel(f.element, "City").value = "Oslo";
  assert.deepEqual(f.value(), { addr: { city: "Oslo" } });
  assert.deepEqual(render({ addr: { type: "object", title: "Address", properties: { city: { type: "string", title: "City" } } } }).value(), {});
});

test("a second nested level is unsupported", () => {
  assert.equal(fieldKind({ type: "object", properties: {} }, 1), "unsupported");
  const r = renderCreateForm({ type: "object", required: ["a"], properties: { a: { type: "object", required: ["b"], properties: { b: { type: "object", properties: { c: { type: "string" } } } } } } });
  assert.equal(r.ok, false);
  assert.deepEqual(!r.ok && r.fields, ["/a/b"]);
});

// Refusal.
test("a required array field refuses create with a clear message naming the field", () => {
  const r = renderCreateForm({ type: "object", required: ["tags"], properties: { tags: { type: "array", items: { type: "string" } }, name: { type: "string" } } });
  assert.equal(r.ok, false);
  assert.ok(!r.ok);
  assert.match(r.message, /cannot be shown/);
  assert.match(r.message, /\/tags/);
  assert.deepEqual(r.fields, ["/tags"]);
});

test("an optional array field is simply not shown; the rest renders", () => {
  const f = render({ tags: { type: "array", items: { type: "string" } }, name: { type: "string", title: "Name" } });
  assert.equal(controls(f.element).length, 1);
});

test("a schema that is not an object, or a required property with no schema, refuses", () => {
  assert.equal(renderCreateForm({ type: "string" }).ok, false);
  assert.equal(renderCreateForm({ type: "object", required: ["ghost"], properties: {} }).ok, false);
  assert.equal(renderCreateForm({ type: "object", required: ["x"], properties: { x: { type: ["string", "integer"] } } }).ok, false);
});

// Rules.
const ruled = (rule: unknown) => render({
  state: { type: "string", title: "State", enum: ["approved", "rejected"] },
  why: { type: "string", title: "Why", "x-nava-rule": rule },
}, []);

test("SHOW rule toggles visibility with the controlling field, and a hidden field is not sent", () => {
  const f = ruled({ effect: "SHOW", when: { field: "state", const: "rejected" } });
  const why = () => byLabel(f.element, "Why");
  const wrapperOf = () => findAll(f.element, (n: any) => n.getAttribute("part") === "field").find((w: any) => w.children.includes(why()))!;
  const state = byLabel(f.element, "State");
  assert.equal(wrapperOf().hidden, true);
  state.value = "1"; state.fire("change");
  assert.equal(wrapperOf().hidden, false);
  why().value = "income"; why().fire("input");
  assert.deepEqual(f.value(), { state: "rejected", why: "income" });
  state.value = "0"; state.fire("change");
  assert.equal(wrapperOf().hidden, true);
  assert.deepEqual(f.value(), { state: "approved" });
});

test("HIDE rule with enum condition", () => {
  const f = ruled({ effect: "HIDE", when: { field: "state", enum: ["approved", "rejected"] } });
  const state = byLabel(f.element, "State");
  const w = () => findAll(f.element, (n: any) => n.getAttribute("part") === "field").find((x: any) => x.children.includes(byLabel(f.element, "Why")))!;
  assert.equal(w().hidden, false);
  state.value = "0"; state.fire("change");
  assert.equal(w().hidden, true);
});

test("a hidden required field drops its required attribute", () => {
  const r = renderCreateForm({ type: "object", required: ["why"], properties: {
    state: { type: "string", title: "State", enum: ["a", "b"] },
    why: { type: "string", title: "Why", "x-nava-rule": { effect: "SHOW", when: { field: "state", const: "b" } } },
  } });
  assert.ok(r.ok);
  const why = byLabel((r as any).form.element, "Why");
  assert.equal(why.hasAttribute("required"), false);
  const state = byLabel((r as any).form.element, "State");
  state.value = "1"; state.fire("change");
  assert.equal(why.hasAttribute("required"), true);
});

test("a rule it cannot read, or naming a missing field, leaves the field shown", () => {
  for (const rule of [{ effect: "SHOW" }, { effect: "SHOW", when: { field: "nope", const: 1 } }, "junk"]) {
    const f = ruled(rule);
    const w = findAll(f.element, (n: any) => n.getAttribute("part") === "field").find((x: any) => x.children.includes(byLabel(f.element, "Why")))!;
    assert.equal(w.hidden, false);
  }
});

// Server errors.
test("server field errors show against their fields; unknown pointers are returned", () => {
  const f = render({ amount: { type: "integer", title: "Amount" }, addr: { type: "object", title: "Addr", properties: { city: { type: "string", title: "City" } } } });
  const left = f.setErrors([{ pointer: "/amount", rule: "minimum" }, { pointer: "#/addr/city", rule: "maxLength" }, { pointer: "/ghost" }]);
  assert.deepEqual(left, [{ pointer: "/ghost" }]);
  const errs = findAll(f.element, (n: any) => n.getAttribute("part") === "field-error" && !n.hidden);
  assert.deepEqual(errs.map((e: any) => e.textContent).sort(), ["maxLength", "minimum"]);
  assert.equal(byLabel(f.element, "Amount").getAttribute("aria-invalid"), "true");
  f.setErrors(undefined);
  assert.equal(findAll(f.element, (n: any) => n.getAttribute("part") === "field-error" && !n.hidden).length, 0);
  assert.equal(byLabel(f.element, "Amount").hasAttribute("aria-invalid"), false);
});

// Seed schemas (TICK-789).
for (const key of ["loan_application", "visa_application", "incident"]) {
  test(`${key} seed schema renders in create without refusal`, () => {
    const seed = JSON.parse(readFileSync(new URL(`../../docs/handbook/examples/${key}.json`, import.meta.url), "utf8"));
    const r = renderCreateForm(seed.definition.schema);
    assert.ok(r.ok, r.ok ? "" : r.message);
    assert.ok(controls((r as any).form.element).length >= 4);
  });
}
