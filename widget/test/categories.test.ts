// A type with categories (ADR-015 D11, S60): the widget draws `form_schema` (not `schema`), shows a category's fields
// on choosing it, never sends a hidden one, shows the server's 422, and the record view takes labels from `form_schema`.
import { test } from "node:test";
import assert from "node:assert/strict";
import { installDom, findPart, findAll } from "./fake-dom.ts";

installDom();
const { NavaRecords } = await import("../src/index.ts");

const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 8; i++) await tick(); };
const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });
const rec = (data: Record<string, unknown>) => ({ id: "r1", number: "IT-1", version: 1, schema_version: 1, state: "new", data, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z" });
const when = (v: string) => ({ "x-nava-rule": { effect: "SHOW", when: { field: "category", const: v } } });

const type = {
  key: "incident_by_category",
  version: 1,
  // The base schema has no category fields and different titles: a widget reading `schema` would draw the wrong form.
  schema: { type: "object", properties: { title: { type: "string", title: "Base title" } } },
  form_schema: {
    type: "object",
    required: ["title", "category"],
    properties: {
      title: { type: "string", title: "Title" },
      category: { type: "string", title: "Category", enum: ["hardware", "software"] },
      device_model: { type: "string", title: "Device model", ...when("hardware") },
      app_name: { type: "string", title: "Application", ...when("software") },
    },
  },
  categories: { format: 1, field: "category", items: { hardware: { required: ["device_model"] }, software: {} } },
};

function mount(view: string, post: (req: Request) => Response, extra: Record<string, string> = {}) {
  const posts: Request[] = [];
  (globalThis as any).fetch = async (req: Request) => {
    if (req.method === "GET") {
      if (req.url.endsWith("/capabilities")) return json(200, { writable: ["title", "category", "device_model", "app_name"], readable: ["title", "category", "device_model", "app_name"] });
      if (req.url.includes("/api/v1/entity-types")) return json(200, type);
      return json(200, rec({ title: "T", device_model: "X1" }));
    }
    posts.push(req.clone());
    return post(req);
  };
  const el: any = new NavaRecords();
  for (const [k, v] of Object.entries({ "base-url": "https://api.test", entity: "incident_by_category", view, ...extra })) el.setAttribute(k, v);
  el.getToken = async () => "t";
  el.connect();
  return { el, posts };
}
const label = (el: any, text: string) => findAll(el.shadowRoot, (n) => n.tag === "label" && n.textContent === text)[0];
/** A field is shown when its label exists and no hidden ancestor holds it (a rule hides the field's wrapper). */
const shown = (el: any, text: string) => {
  const l = label(el, text);
  return l !== undefined && !findAll(el.shadowRoot, (n) => n.hidden === true).some((h) => findAll(h, (n) => n === l).length > 0);
};
const control = (el: any, text: string) => {
  const l = label(el, text);
  assert.ok(l, `label ${text}`);
  return findAll(el.shadowRoot, (n) => n.getAttribute("id") === l.getAttribute("for"))[0] as any;
};
const choose = (el: any, value: string) => {
  const c = control(el, "Category");
  c.value = String(["hardware", "software"].indexOf(value)); // option index
  c.fire("change");
};
const submit = (el: any) => findPart(el.shadowRoot, "form")!.fire("submit");
const created = rec({});

test("categories: the form is drawn from form_schema; a category's field appears on choosing it", async () => {
  const { el } = mount("create", () => json(201, created));
  await settle();
  assert.ok(label(el, "Title"), "form_schema title, not the base schema's");
  assert.equal(label(el, "Base title"), undefined);
  assert.ok(!shown(el, "Device model"));
  choose(el, "hardware");
  assert.ok(shown(el, "Device model"));
  assert.ok(!shown(el, "Application"));
  choose(el, "software");
  assert.ok(shown(el, "Application"));
  assert.ok(!shown(el, "Device model"));
});

test("categories: a field hidden by changing category is not sent", async () => {
  const { el, posts } = mount("create", () => json(201, created));
  await settle();
  control(el, "Title").value = "Broken";
  choose(el, "hardware");
  control(el, "Device model").value = "X1";
  choose(el, "software");
  submit(el);
  await settle();
  assert.equal(posts.length, 1);
  assert.deepEqual((await posts[0]!.json()).data, { title: "Broken", category: "software" });
});

test("categories: a Hardware ticket is created with its device model", async () => {
  const { el, posts } = mount("create", () => json(201, created));
  await settle();
  control(el, "Title").value = "Laptop";
  choose(el, "hardware");
  control(el, "Device model").value = "X1";
  submit(el);
  await settle();
  assert.deepEqual((await posts[0]!.json()).data, { title: "Laptop", category: "hardware", device_model: "X1" });
  assert.equal(posts[0]!.url, "https://api.test/api/v1/records/incident_by_category");
});

// ADR-010-E5 E5-1 for a category field: hidden when the form opens, its default is still left to the server until changed.
for (const [what, typed, extra] of [["untouched", undefined, {}], ["changed", "X2", { device_model: "X2" }]] as const) {
  test(`categories: a category field with a default, ${what}, is sent only when changed`, async (t) => {
    const props = type.form_schema.properties;
    const plain = props.device_model;
    props.device_model = { ...plain, default: "Standard" } as typeof plain;
    t.after(() => void (props.device_model = plain));
    const { el, posts } = mount("create", () => json(201, created));
    await settle();
    control(el, "Title").value = "Laptop";
    choose(el, "hardware");
    assert.equal(control(el, "Device model").value, "Standard");
    if (typed) control(el, "Device model").value = typed;
    submit(el);
    await settle();
    assert.deepEqual((await posts[0]!.json()).data, { title: "Laptop", category: "hardware", ...extra });
  });
}

test("categories: the server's 422 on a category field shows on that field", async () => {
  const { el } = mount("create", () =>
    json(422, { status: 422, code: "record_invalid", title: "invalid", detail: "device_model is required", errors: [{ pointer: "/data/device_model", rule: "required for hardware" }] }),
  );
  await settle();
  control(el, "Title").value = "Laptop";
  choose(el, "hardware");
  submit(el);
  await settle();
  const c = control(el, "Device model");
  assert.equal(c.getAttribute("aria-invalid"), "true");
  const msg = findAll(el.shadowRoot, (n) => n.getAttribute("id") === c.getAttribute("aria-describedby"))[0];
  assert.ok(msg, "the error message element exists");
  assert.equal(msg.textContent, "required for hardware");
});

test("categories: the record view takes labels from form_schema", async () => {
  const { el } = mount("record", () => json(200, {}), { "record-id": "r1" });
  await settle();
  const labels = findAll(el.shadowRoot, (n) => n.tag === "dt").map((n) => n.textContent);
  assert.ok(labels.includes("Device model"), `labels: ${labels.join(",")}`);
  assert.ok(labels.includes("Title"));
  assert.ok(!labels.includes("Base title"));
});
