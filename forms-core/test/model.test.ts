import { test } from "node:test";
import assert from "node:assert/strict";
import { fieldKind, optionsOf, parseRule, ruleVisible, schemaPointer, unsupportedRequired } from "../src/index.ts";

// One schema per D8 kind.
const kinds: Array<[string, Record<string, unknown>, string]> = [
  ["plain string", { type: "string" }, "text"],
  ["textarea hint", { type: "string", "x-nava-widget": "textarea" }, "textarea"],
  ["date", { type: "string", format: "date" }, "date"],
  ["date-time", { type: "string", format: "date-time" }, "date-time"],
  ["email", { type: "string", format: "email" }, "email"],
  ["nullable string", { type: ["string", "null"] }, "text"],
  ["number", { type: "number" }, "number"],
  ["integer", { type: "integer" }, "integer"],
  ["boolean", { type: "boolean" }, "boolean"],
  ["enum", { type: "string", enum: ["x", "y"] }, "select"],
  ["oneOf const", { oneOf: [{ const: "x", title: "X" }] }, "select"],
  ["object", { type: "object", properties: {} }, "object"],
  ["array", { type: "array", items: { type: "string" } }, "unsupported"],
  ["two types", { type: ["string", "integer"] }, "unsupported"],
  ["no type", {}, "unsupported"],
];
for (const [name, schema, kind] of kinds) test(`fieldKind: ${name} is ${kind}`, () => assert.equal(fieldKind(schema), kind));

test("a second nested object level is unsupported", () => {
  assert.equal(fieldKind({ type: "object", properties: {} }, 1), "unsupported");
});

test("optionsOf: enum drops null; oneOf takes titles; integers stay numbers", () => {
  assert.deepEqual(optionsOf({ enum: ["x", null] }), [{ value: "x", label: "x" }]);
  assert.deepEqual(optionsOf({ oneOf: [{ const: 1, title: "One" }, { const: 2 }] }), [{ value: 1, label: "One" }, { value: 2, label: "2" }]);
  assert.equal(optionsOf({ enum: [{}] }), undefined);
  assert.equal(optionsOf({ type: "string" }), undefined);
});

test("parseRule reads SHOW/HIDE with const or enum, and refuses anything else", () => {
  assert.deepEqual(parseRule({ "x-nava-rule": { effect: "SHOW", when: { field: "s", const: "a" } } }), { effect: "SHOW", when: { field: "s", const: "a" } });
  assert.deepEqual(parseRule({ "x-nava-rule": { effect: "HIDE", when: { field: "s", enum: ["a", 1] } } }), { effect: "HIDE", when: { field: "s", enum: ["a", 1] } });
  for (const bad of [{ effect: "SHOW" }, { effect: "MOVE", when: { field: "s", const: 1 } }, { effect: "SHOW", when: { const: 1 } }, { effect: "SHOW", when: { field: "s" } }, "junk"]) {
    assert.equal(parseRule({ "x-nava-rule": bad }), undefined);
  }
  assert.equal(parseRule({}), undefined);
});

test("ruleVisible: SHOW and HIDE against const and enum", () => {
  assert.equal(ruleVisible({ effect: "SHOW", when: { field: "s", const: "a" } }, "a"), true);
  assert.equal(ruleVisible({ effect: "SHOW", when: { field: "s", const: "a" } }, "b"), false);
  assert.equal(ruleVisible({ effect: "HIDE", when: { field: "s", enum: ["a", "b"] } }, "b"), false);
  assert.equal(ruleVisible({ effect: "HIDE", when: { field: "s", enum: ["a", "b"] } }, undefined), true);
  assert.equal(ruleVisible({ effect: "SHOW", when: { field: "s", const: false } }, false), true);
});

test("unsupportedRequired names required fields the form cannot show, nested ones by pointer", () => {
  assert.deepEqual(unsupportedRequired({ required: ["tags", "ghost", "n"], properties: { tags: { type: "array" }, n: { type: "string" } } }, 0, ""), ["/tags", "/ghost"]);
  assert.deepEqual(unsupportedRequired({ required: ["a"], properties: { a: { type: "object", required: ["b"], properties: { b: { type: "object", properties: {} } } } } }, 0, ""), ["/a/b"]);
  assert.deepEqual(unsupportedRequired({ properties: { x: { type: "array" } } }, 0, ""), []);
});

test("schemaPointer maps /data, #/ and bare pointers to schema pointers", () => {
  assert.equal(schemaPointer("/data"), "");
  assert.equal(schemaPointer("/data/addr/city"), "/addr/city");
  assert.equal(schemaPointer("#/addr/city"), "/addr/city");
  assert.equal(schemaPointer("/amount"), "/amount");
});

import { categoryChoices, categoryFieldKeys, categoryLocked, createBody, editBody, errorTarget, formSchemaOf, parseCategories, requiredNames, visibleKeys } from "../src/index.ts";

const rule = (v: string) => ({ "x-nava-rule": { effect: "SHOW", when: { field: "category", enum: [v] } } });
const formSchema = {
  required: ["title"],
  properties: {
    title: { type: "string" },
    category: { type: "string", enum: ["hardware", "software", "legacy"], "x-nava-immutable": true },
    device_model: { type: "string", title: "Device model", ...rule("hardware") },
    app_name: { type: "string", ...rule("software") },
    bad: { type: "string", "x-nava-rule": { effect: "SHOW" } },
  },
};
const cats = parseCategories({ format: 1, field: "category", items: { hardware: { required: ["device_model"] }, software: {}, legacy: { retired: true } } });

test("categories: parse, malformed, formSchemaOf", () => {
  assert.equal(parseCategories(undefined), undefined);
  assert.equal(parseCategories({ field: 1 }), undefined);
  assert.deepEqual(cats?.items.hardware, { required: ["device_model"], retired: false });
  assert.deepEqual(formSchemaOf({ schema: { a: 1 } }), { a: 1 });
  assert.deepEqual(formSchemaOf({ schema: { a: 1 }, form_schema: { b: 2 } }), { b: 2 });
  assert.deepEqual(formSchemaOf(undefined), {});
});

test("categories: show, hide, malformed rule stays shown, category fields last", () => {
  const ck = categoryFieldKeys(formSchema, cats);
  assert.deepEqual([...ck].sort(), ["app_name", "device_model"]);
  assert.deepEqual(visibleKeys(formSchema, { category: "hardware" }, ck), ["title", "category", "bad", "device_model"]);
  assert.deepEqual(visibleKeys(formSchema, { category: "software" }, ck), ["title", "category", "bad", "app_name"]);
  assert.deepEqual(visibleKeys(formSchema, { category: "nope" }, ck), ["title", "category", "bad"]);
  assert.deepEqual(visibleKeys(formSchema, {}, ck), ["title", "category", "bad"]);
});

test("categories: required per category", () => {
  assert.deepEqual(requiredNames(formSchema, cats, "hardware"), ["title", "device_model"]);
  assert.deepEqual(requiredNames(formSchema, cats, "software"), ["title"]);
  assert.deepEqual(requiredNames(formSchema, cats, "unknown"), ["title"]);
  assert.deepEqual(requiredNames(formSchema, undefined, "hardware"), ["title"]);
});

test("categories: retired is not offered unless saved; lock only with immutable and a saved value", () => {
  const opts = ["hardware", "software", "legacy"].map((v) => ({ value: v, label: v }));
  assert.deepEqual(categoryChoices(opts, cats).map((o) => o.value), ["hardware", "software"]);
  assert.deepEqual(categoryChoices(opts, cats, "legacy").map((o) => o.value), ["hardware", "software", "legacy"]);
  assert.equal(categoryLocked(formSchema, cats, "legacy"), true); // immutable + saved => locked (retired alone never locks)
  assert.equal(categoryLocked(formSchema, cats, undefined), false);
  assert.equal(categoryLocked(formSchema, cats, ""), false);
  const open = { properties: { category: { type: "string" } } };
  assert.equal(categoryLocked(open, cats, "legacy"), false);
  assert.equal(categoryLocked(formSchema, undefined, "x"), false);
});

test("categories: what is sent", () => {
  const values = { title: "t", device_model: "X1", app_name: "", note: "n" };
  assert.deepEqual(createBody(["title", "device_model", "app_name"], ["title", "device_model"], values), { title: "t", device_model: "X1" });
  assert.deepEqual(editBody(["title", "device_model"], undefined, new Set(["device_model"]), values), { device_model: "X1" });
  assert.deepEqual(editBody(["title", "app_name"], undefined, new Set(["app_name"]), values), { app_name: null });
  assert.deepEqual(editBody(["title", "device_model"], undefined, new Set(), values), {});
  assert.deepEqual(editBody(["device_model"], ["title"], new Set(["device_model"]), values), {});
});

test("categories: 422 pointer on a drawn field or in the summary", () => {
  const drawn = new Set(["device_model"]);
  assert.deepEqual(errorTarget("/data/device_model", drawn), { kind: "field", key: "device_model" });
  assert.deepEqual(errorTarget("/data/app_name", drawn), { kind: "summary" });
  assert.deepEqual(errorTarget("/data", drawn), { kind: "summary" });
});
