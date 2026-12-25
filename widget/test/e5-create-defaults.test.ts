// ADR-010-E5 (TICK-1561): create forms send only what the user set, and show a 422 field_not_writable on its field.
import { test } from "node:test";
import assert from "node:assert/strict";
import { installDom, findPart, findAll } from "./fake-dom.ts";

installDom();
const { renderCreateForm } = await import("../src/render.ts");
const { NavaRecords } = await import("../src/index.ts");
const { NavaRaise } = await import("../src/v2/index.ts");

const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 12; i++) await tick(); };
type Any = any;
const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });
const created = { id: "r1", number: "T-1", version: 1, schema_version: 1, state: "new", data: {}, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z" };
const SCHEMA = {
  type: "object",
  required: ["short_description", "state"],
  properties: {
    short_description: { type: "string", title: "Short description" },
    state: { type: "string", title: "State", enum: ["new", "open"], default: "new" },
    priority: { type: "integer", title: "Priority", default: 3 },
    done: { type: "boolean", title: "Done" },
  },
};
const label = (root: Any, text: string) => {
  const l = findAll(root, (n: Any) => n.tag === "label" && n.textContent === text)[0];
  assert.ok(l, `label ${text}`);
  return findAll(root, (n: Any) => n.getAttribute("id") === l.getAttribute("for"))[0] as Any;
};

test("rendered form: untouched defaults are not in value(); changed sends; changed and back does not", () => {
  const r = renderCreateForm(SCHEMA) as Any;
  assert.ok(r.ok);
  const root = r.form.element;
  label(root, "Short description").value = "hi";
  assert.deepEqual(r.form.value(), { short_description: "hi", done: false });
  const prio = label(root, "Priority");
  prio.value = "2";
  assert.equal(r.form.value().priority, 2);
  prio.value = "3";
  assert.equal("priority" in r.form.value(), false);
  const state = label(root, "State");
  state.value = "1";
  assert.equal(r.form.value().state, "open");
  state.value = "0";
  assert.equal("state" in r.form.value(), false);
});

test("rendered form: a boolean with no default still sends false", () => {
  const r = renderCreateForm({ type: "object", required: ["ok"], properties: { ok: { type: "boolean", title: "Ok" } } }) as Any;
  assert.deepEqual(r.form.value(), { ok: false });
});

test("setErrors with field_not_writable: optional vs required-with-default copy, never the rule", () => {
  const r = renderCreateForm(SCHEMA) as Any;
  const left = r.form.setErrors([{ pointer: "/data/priority", rule: "mask" }, { pointer: "/data/state", rule: "mask" }, { pointer: "/data/nope", rule: "mask" }], "field_not_writable");
  assert.deepEqual(left, [{ pointer: "/data/nope", rule: "mask" }]);
  const errs = findAll(r.form.element, (n: Any) => n.getAttribute("part") === "field-error" && !n.hidden).map((e: Any) => e.textContent).sort();
  assert.deepEqual(errs, ["You cannot change this field on a new request. Reset it to its default value.", "You cannot set this field on this request."]);
  const r2 = renderCreateForm({ type: "object", properties: { note: { type: "string", title: "Note" } } }) as Any;
  r2.form.setErrors([{ pointer: "/data/note", rule: "mask" }], "field_not_writable");
  assert.equal(findAll(r2.form.element, (n: Any) => n.getAttribute("part") === "field-error")[0]!.textContent, "You cannot set this field on this request.");
});

const BANNER = "You cannot set one or more fields on this request.";
const refused = (errors?: unknown) => ({ status: 422, code: "field_not_writable", title: "Field not writable", detail: "internal mask detail", ...(errors ? { errors } : {}) });
const bodyOf = async (req: Request) => (await req.json()).data;

function mountV1(post: (b: Any) => Response | Promise<Response>) {
  const posts: Any[] = [];
  (globalThis as Any).fetch = async (req: Request) => {
    if (req.method === "GET") return json(200, req.url.endsWith("/capabilities") ? { writable: ["short_description", "state", "priority", "done"] } : { key: "ticket", version: 1, schema: SCHEMA });
    const b = await bodyOf(req.clone());
    posts.push(b);
    return post(b);
  };
  const el: Any = new NavaRecords();
  for (const [k, v] of Object.entries({ "base-url": "https://api.test", entity: "ticket", view: "create" })) el.setAttribute(k, v);
  el.getToken = async () => "t";
  el.connect();
  return { el, posts, banner: () => findAll(el.shadowRoot, (n: Any) => n.getAttribute("part") === "error")[0], submit: () => findPart(el.shadowRoot, "form")!.fire("submit") };
}
function mountV2(post: (b: Any) => Response | Promise<Response>) {
  const posts: Any[] = [];
  (globalThis as Any).fetch = async (req: Request) => {
    const u = new URL(req.url);
    if (req.method === "GET") return json(200, u.pathname.endsWith("/capabilities") ? { writable: ["short_description", "state", "priority", "done"] } : { key: "ticket", name: "Ticket", number_prefix: "T", numbering_mode: "gaps", version: 1, current: true, schema: SCHEMA, schema_sha256: "x", fixed_columns: {}, states: {}, compat: "initial", layout: null, created_at: "2026-01-01T00:00:00Z" });
    const b = await bodyOf(req.clone());
    posts.push(b);
    return post(b);
  };
  const el: Any = new NavaRaise();
  el.setAttribute("base-url", "https://api.test");
  el.setAttribute("entity", "ticket");
  el.getToken = async () => "t";
  el.connect();
  return { el, posts, banner: () => findAll(el.shadowRoot, (n: Any) => n.getAttribute("part") === "error-summary")[0], submit: () => findAll(el.shadowRoot, (n: Any) => n.tag === "form")[0]!.fire("submit") };
}

for (const [name, mount] of [["view=create", mountV1], ["nava-raise", mountV2]] as const) {
  test(`${name}: untouched sends no state or priority; changed sends; changed and back does not`, async () => {
    const m = mount(() => json(201, created));
    await settle();
    label(m.el.shadowRoot, "Short description").value = "hi";
    m.submit();
    await settle();
    assert.deepEqual(m.posts[0], { short_description: "hi", done: false });
    const m2 = mount(() => json(201, created));
    await settle();
    label(m2.el.shadowRoot, "Short description").value = "hi";
    label(m2.el.shadowRoot, "Priority").value = "2";
    m2.submit();
    await settle();
    assert.equal(m2.posts[0]!.priority, 2);
    const m3 = mount(() => json(201, created));
    await settle();
    label(m3.el.shadowRoot, "Short description").value = "hi";
    label(m3.el.shadowRoot, "Priority").value = "2";
    label(m3.el.shadowRoot, "Priority").value = "3";
    m3.submit();
    await settle();
    assert.equal("priority" in m3.posts[0]!, false);
  });

  test(`${name}: 422 field_not_writable shows the E5-3d line on the field, never "mask"`, async () => {
    const m = mount(() => json(422, refused([{ pointer: "/data/priority", rule: "mask" }])));
    await settle();
    label(m.el.shadowRoot, "Short description").value = "hi";
    m.submit();
    await settle();
    const errs: Any[] = findAll(m.el.shadowRoot, (n: Any) => n.getAttribute("part") === "field-error" && !n.hidden);
    assert.equal(errs.length, 1);
    assert.equal(errs[0]!.textContent, "You cannot set this field on this request.");
    assert.ok(!errs[0]!.textContent.includes("mask"));
    assert.ok(m.banner()!.hidden);
  });

  test(`${name}: 422 field_not_writable with an unmatched pointer or no errors shows the banner`, async () => {
    for (const errors of [[{ pointer: "/data/ghost", rule: "mask" }], undefined]) {
      const m = mount(() => json(422, refused(errors)));
      await settle();
      label(m.el.shadowRoot, "Short description").value = "hi";
      m.submit();
      await settle();
      assert.equal(m.banner()!.hidden, false);
      assert.equal(m.banner()!.textContent, BANNER);
    }
  });
}
