// ADR-010-A7 rule A7-9: both widget create forms show only the fields `/capabilities` lists as writable.
import { test } from "node:test";
import assert from "node:assert/strict";
import { installDom, findPart, findAll } from "./fake-dom.ts";

installDom();
const { NavaRecords } = await import("../src/index.ts");
const { NavaRaise } = await import("../src/v2/index.ts");

type Any = any;
const settle = async () => { for (let i = 0; i < 16; i++) await new Promise((r) => setTimeout(r, 0)); };
const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });
const SCHEMA = {
  type: "object",
  required: ["short_description", "state"],
  properties: {
    short_description: { type: "string", title: "Short description" },
    description: { type: "string", title: "Description" },
    state: { type: "string", title: "State", enum: ["new", "closed"], default: "new" },
    priority: { type: "integer", title: "Priority", enum: [1, 2, 3], default: 3 },
    assignment_group: { type: "string", format: "uuid", title: "Assignment group" },
  },
};
const ALL = ["Short description", "Description", "State", "Priority", "Assignment group"];
const REQUESTER = ["description", "short_description"];
const created = { id: "r1", number: "INC-1", version: 1, schema_version: 1, state: "new", data: {}, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z" };

interface World { capabilities: () => Response; schema?: unknown; post?: () => Response }
const FORMS = {
  "nava-raise": { make: () => new NavaRaise() as Any, attrs: {}, label: "label" },
  "nava-records create": { make: () => new NavaRecords() as Any, attrs: { view: "create" }, label: "label" },
};

async function mount(form: (typeof FORMS)[keyof typeof FORMS], world: World) {
  const posts: Any[] = [];
  (globalThis as Any).fetch = async (req: Request) => {
    if (req.method === "POST") {
      posts.push(await req.clone().json());
      return world.post?.() ?? json(created, 201);
    }
    if (new URL(req.url).pathname === "/api/v1/entity-types/incident/capabilities") return world.capabilities();
    return json({ key: "incident", name: "Incident", version: 1, schema: world.schema ?? SCHEMA });
  };
  const el = form.make();
  for (const [k, v] of Object.entries({ "base-url": "https://api.test", entity: "incident", ...form.attrs })) el.setAttribute(k, v);
  el.getToken = async () => "t";
  el.connect();
  await settle();
  const labels = () => findAll(el.shadowRoot, (n) => n.tag === "label").map((n) => n.textContent);
  const input = () => findAll(el.shadowRoot, (n) => n.tag === "input")[0]!;
  const submit = async () => { findAll(el.shadowRoot, (n) => n.tag === "form")[0]!.fire("submit"); await settle(); };
  return { el, posts, labels, input, submit };
}
const caps = (writable?: string[]) => () => json({ ops: ["create", "read"], readable: [], ...(writable ? { writable } : {}) });

for (const [name, form] of Object.entries(FORMS)) {
  test(`${name}: renders only writable fields, and never sends the default of another`, async () => {
    const { labels, input, submit, posts } = await mount(form, { capabilities: caps(REQUESTER) });
    assert.deepEqual(labels(), ["Short description", "Description"]);
    input().value = "Printer on fire";
    await submit();
    assert.deepEqual(posts, [{ data: { short_description: "Printer on fire" } }]);
  });

  test(`${name}: renders every field when all are writable, or when writable is absent`, async () => {
    for (const writable of [["short_description", "description", "state", "priority", "assignment_group"], undefined]) {
      assert.deepEqual((await mount(form, { capabilities: caps(writable) })).labels(), ALL);
    }
  });

  test(`${name}: a /capabilities failure shows every field and logs once`, async (t) => {
    const warn = t.mock.method(console, "warn", () => {});
    const { labels } = await mount(form, { capabilities: () => json({ code: "unavailable", title: "x", detail: "SECRET-DETAIL", status: 503 }, 503) });
    assert.deepEqual(labels(), ALL);
    assert.equal(warn.mock.callCount(), 1);
    assert.ok(!JSON.stringify(warn.mock.calls[0]!.arguments).includes("SECRET"));
  });

  test(`${name}: a 422 field_not_writable still puts the error on its field`, async () => {
    const { el, input, submit } = await mount(form, {
      capabilities: caps(REQUESTER),
      post: () => json({ code: "field_not_writable", title: "Not writable", status: 422, errors: [{ pointer: "/data/short_description", rule: "not writable" }] }, 422),
    });
    input().value = "x";
    await submit();
    assert.equal(findAll(el.shadowRoot, (n) => n.textContent === "You cannot set this field on this request.").length, 1);
    assert.equal(input().getAttribute("aria-invalid"), "true");
  });

  // As the console's hasUnsupportedRequired: a required field the form cannot draw refuses the whole form.
  test(`${name}: a required field of an unsupported kind still refuses the form`, async () => {
    const schema = { type: "object", required: ["tags"], properties: { title: { type: "string" }, tags: { type: "array", items: { type: "string" } } } };
    const { el, labels } = await mount(form, { schema, capabilities: caps(["title"]) });
    assert.deepEqual(labels(), []);
    assert.ok(findAll(el.shadowRoot, (n) => /cannot be shown/.test(n.textContent)).length > 0);
    assert.equal(findPart(el.shadowRoot, "form"), undefined);
  });

  test(`${name}: writable [] draws no form and no submit, shows why and sends nothing`, async () => {
    const { el, labels, posts } = await mount(form, { capabilities: caps([]) });
    assert.deepEqual(labels(), []);
    assert.ok(findAll(el.shadowRoot, (n) => n.textContent === "This form cannot be shown: no fields are writable for your role.").length > 0 || findAll(el.shadowRoot, (n) => n.textContent.includes("no fields are writable for your role")).length > 0);
    assert.equal(findPart(el.shadowRoot, "form"), undefined);
    assert.equal(findAll(el.shadowRoot, (n) => n.tag === "form").length, 0);
    assert.equal(findAll(el.shadowRoot, (n) => n.tag === "button").length, 0);
    assert.deepEqual(posts, []);
  });

  // Stitch `Widget / Raise / Requester`: a required field's label carries a visible "(required)" in the muted text colour.
  test(`${name}: a required field's label shows "(required)", an optional one does not`, async () => {
    const { el } = await mount(form, { capabilities: caps(REQUESTER) });
    const labels = findAll(el.shadowRoot, (n) => n.tag === "label");
    const marks = labels.map((l) => l.children.filter((c: Any) => c.getAttribute("part") === "hint").map((c: Any) => c.textContent));
    assert.deepEqual(marks, [[" (required)"], []]);
  });
}
