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
