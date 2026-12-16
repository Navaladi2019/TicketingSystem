// A rule whose source field is in the schema but not drawn (the caller may read it, not write it) is evaluated as if
// that field were empty, as the console does (TICK-1456): otherwise every category's fields would show at once.
import { test } from "node:test";
import assert from "node:assert/strict";
import { installDom, findAll } from "./fake-dom.ts";

installDom();
const { renderCreateForm } = await import("../src/render.ts");

const when = (field: string, effect = "SHOW") => ({ "x-nava-rule": { effect, when: { field, const: "hardware" } } });
const text = (title: string, extra: Record<string, unknown> = {}) => ({ type: "string", title, ...extra });

function draw(properties: Record<string, unknown>, writable: string[], required: string[] = []) {
  const result = renderCreateForm({ type: "object", required, properties }, {}, writable);
  assert.ok(result.ok);
  const nodes = (match: (n: any) => boolean) => findAll(result.form.element as any, match);
  const label = (title: string) => nodes((n) => n.tag === "label" && (n.textContent === title || n.textContent === `${title} (required)`))[0];
  const control = (title: string) => nodes((n) => n.getAttribute("id") === label(title)!.getAttribute("for"))[0] as any;
  const shown = (title: string) => label(title) !== undefined && !nodes((n) => n.hidden === true).some((h) => findAll(h, (n) => n === label(title)).length > 0);
  return { form: result.form, control, shown };
}

// `source` is the field the rules read; with and without categories the widget draws it the same way.
for (const [what, source] of [["a type with categories", "category"], ["a type without categories", "kind"]] as const) {
  test(`${what}: a source the caller may not write keeps its SHOW fields hidden, unsent and not required`, () => {
    const properties = {
      title: text("Title"),
      [source]: text("Source", { enum: ["hardware", "software"] }),
      device_model: text("Device model", when(source)),
      note: text("Note", when(source, "HIDE")),
    };
    const { form, control, shown } = draw(properties, ["title", "device_model", "note"], ["device_model"]);
    assert.ok(!shown("Device model"), "a SHOW field stays hidden");
    assert.ok(shown("Note"), "a HIDE field stays shown: an empty source does not match");
    assert.equal(control("Device model").getAttribute("required") ?? null, null, "it does not block the save");
    control("Title").value = "Laptop";
    control("Device model").value = "X1";
    assert.deepEqual(form.value(), { title: "Laptop" });
    assert.equal(form.setErrors([{ pointer: "/data/device_model", rule: "required" }]).length, 1, "a hidden field takes no error");
  });
}

test("a rule naming a field that is not in the schema leaves its field shown", () => {
  const { form, control, shown } = draw({ title: text("Title"), device_model: text("Device model", when("nowhere")) }, ["title", "device_model"]);
  assert.ok(shown("Device model"));
  control("Device model").value = "X1";
  assert.deepEqual(form.value(), { device_model: "X1" });
});
