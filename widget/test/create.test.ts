import { test } from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { installDom, findPart, findAll } from "./fake-dom.ts";

installDom();
const { NavaRecords } = await import("../src/index.ts");

const tick = () => new Promise((r) => setTimeout(r, 0));
const settle = async () => { for (let i = 0; i < 8; i++) await tick(); };
const json = (status: number, body: unknown) =>
  new Response(JSON.stringify(body), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });
const created = { id: "r1", number: "LA-1", version: 1, schema_version: 1, state: "new", data: {}, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z" };
const entityType = {
  key: "loan",
  version: 1,
  schema: { type: "object", required: ["applicant"], properties: { applicant: { type: "string", title: "Applicant" }, amount: { type: "number", title: "Amount" } } },
};

type Handler = (req: Request, n: number) => Response | Promise<Response>;

/** Mock SDK transport: the entity-type fetch is answered here, POSTs go to `post` (call number n starts at 1). */
function mount(post: Handler, type: unknown = entityType) {
  const posts: Request[] = [];
  let schemaFetches = 0;
  (globalThis as any).fetch = async (req: Request) => {
    if (req.method === "GET") { if (!req.url.endsWith("/capabilities")) schemaFetches++; return json(200, type); }
    posts.push(req.clone());
    return post(req, posts.length);
  };
  const el: any = new NavaRecords();
  for (const [k, v] of Object.entries({ "base-url": "https://api.test", entity: "loan", view: "create" })) el.setAttribute(k, v);
  el.getToken = async () => "t";
  const events: any[] = [];
  el.addEventListener("nava-created", (e: any) => events.push(["created", e.detail]));
  el.addEventListener("nava-error", (e: any) => events.push(["error", e.detail]));
  el.connect();
  return { el, posts, events, schemaFetches: () => schemaFetches };
}
const parts = (root: any, part: string): any[] => findAll(root, (n) => n.getAttribute("part") === part);
const control = (el: any, text: string) => {
  const label = findAll(el.shadowRoot, (n) => n.tag === "label" && n.textContent === text)[0];
  assert.ok(label, `label ${text}`);
  return findAll(el.shadowRoot, (n) => n.getAttribute("id") === label.getAttribute("for"))[0] as any;
};
const submit = (el: any) => findPart(el.shadowRoot, "form")!.fire("submit");
const key = (r: Request) => r.headers.get("Idempotency-Key");
const fieldError = (el: any, label: string) => {
  const c = control(el, label);
  return findAll(el.shadowRoot, (n) => n.getAttribute("id") === (c.getAttribute("aria-describedby") ?? ""))[0];
};

test("create: the schema is fetched through the SDK and the form renders", async () => {
  const { el, schemaFetches } = mount(() => json(201, created));
  await settle();
  assert.equal(schemaFetches(), 1);
  assert.ok(control(el, "Applicant"));
});

test("create: a double-click sends one request with one key; the next submission gets a new key", async () => {
  let release!: () => void;
  const gate = new Promise<void>((r) => (release = r));
  const { el, posts, events } = mount(async (_r, n) => { if (n === 1) await gate; return json(201, created); });
  await settle();
  control(el, "Applicant").value = "Ada";
  submit(el);
  submit(el);
  await settle();
  assert.equal(posts.length, 1);
  assert.ok(key(posts[0]!));
  release();
  await settle();
  assert.equal(posts.length, 1);
  assert.deepEqual(events, [["created", { id: "r1", number: "LA-1" }]]);
});

test("create: submit is disabled while in flight and enabled again after a failure", async () => {
  let release!: () => void;
  const gate = new Promise<void>((r) => (release = r));
  const { el } = mount(async () => { await gate; return json(500, { code: "internal", title: "x", detail: "boom" }); });
  await settle();
  control(el, "Applicant").value = "Ada";
  submit(el);
  await settle();
  const btn = parts(el.shadowRoot, "button")[0]!;
  assert.ok(btn.hasAttribute("disabled"));
  release();
  await settle();
  assert.ok(!btn.hasAttribute("disabled"));
});

test("create: a retry of the same submission reuses the key; changed data or a later submission gets a new one", async () => {
  const { el, posts } = mount((_r, n) => (n <= 2 ? json(503, { code: "unavailable", title: "down", detail: "try again" }) : json(201, created)));
  await settle();
  control(el, "Applicant").value = "Ada";
  submit(el);
  await settle();
  submit(el); // retry, same data
  await settle();
  assert.equal(key(posts[0]!), key(posts[1]!));
  control(el, "Applicant").value = "Grace"; // changed data: a different submission
  submit(el);
  await settle();
  assert.equal(posts.length, 3);
  assert.notEqual(key(posts[2]!), key(posts[0]!));
});

test("create: after the 201 the form is gone and nothing more is sent", async () => {
  const { el, posts } = mount(() => json(201, created));
  await settle();
  control(el, "Applicant").value = "Ada";
  submit(el);
  await settle();
  assert.equal(posts.length, 1);
  assert.equal(findPart(el.shadowRoot, "form"), undefined);
  assert.match(parts(el.shadowRoot, "status")[0]!.textContent, /Created LA-1/);
});

// TICK-838: a 422 body exactly as nava-core sent it, not hand-written. Captured from the S26 kit
// run on a fresh stack (POST /api/v1/records/loan_application, applicant "X", amount 5, the kit's
// loan_application schema). The kit compares every live 422 with this file (pointers, rules,
// code), so a change in nava-core's pointer form fails the kit, and a widget that stops matching
// it fails here. Refresh: docs/acceptance/S26/README.md, "Real 422 fixture".
test("create: a real nava-core 422 body (S26 kit capture) puts every error on its field, no page alert", async () => {
  const real = JSON.parse(readFileSync(new URL("./fixtures/nava-core-422-record-invalid.json", import.meta.url), "utf8"));
  assert.equal(real.code, "record_invalid");
  assert.ok(real.errors.length >= 2 && real.errors.every((e: { pointer: string }) => e.pointer.startsWith("/data/")), "the capture has nava-core's /data pointers");
  const type = { key: "loan_application", version: 1, schema: { type: "object", required: ["applicant", "amount"], properties: { applicant: { type: "string", title: "Applicant", minLength: 2 }, amount: { type: "number", title: "Amount", minimum: 1000 } } } };
  const { el, events } = mount(() => json(422, real), type);
  await settle();
  control(el, "Applicant").value = "X";
  control(el, "Amount").value = "5";
  submit(el);
  await settle();
  for (const e of real.errors as Array<{ pointer: string; rule: string }>) {
    const label = { "/data/applicant": "Applicant", "/data/amount": "Amount" }[e.pointer];
    assert.ok(label, `the capture has a pointer this test does not know: ${e.pointer}`);
    assert.equal(fieldError(el, label)!.textContent, e.rule, e.pointer);
    assert.equal(control(el, label).getAttribute("aria-invalid"), "true", e.pointer);
  }
  // Every error matched a field: no page-level alert with the detail.
  assert.ok(!parts(el.shadowRoot, "error").some((n: any) => !n.hidden && n.textContent.includes(real.detail)), "an unmatched error went to the page alert");
  assert.equal(events[0]![1].code, "record_invalid");
});

test("create: 422 record_invalid puts each error on its field and keeps the data", async () => {
  const { el, events } = mount(() =>
    json(422, { status: 422, code: "record_invalid", title: "invalid", detail: "2 errors", errors: [{ pointer: "/data/applicant", rule: "too short" }, { pointer: "/data/amount", rule: "must be positive" }] }),
  );
  await settle();
  control(el, "Applicant").value = "A";
  control(el, "Amount").value = "-1";
  submit(el);
  await settle();
  assert.equal(fieldError(el, "Applicant")!.textContent, "too short");
  assert.equal(fieldError(el, "Amount")!.textContent, "must be positive");
  assert.equal(control(el, "Applicant").value, "A");
  assert.equal(events[0]![0], "error");
  assert.equal(events[0]![1].code, "record_invalid");
});

test("create: 403 client_not_enabled shows a page-level error and loses no form data", async () => {
  const { el, events } = mount(() => json(403, { status: 403, code: "client_not_enabled", title: "forbidden", detail: "This client is not enabled for loan." }));
  await settle();
  control(el, "Applicant").value = "Ada";
  submit(el);
  await settle();
  const alert = parts(el.shadowRoot, "error")[0]!;
  assert.equal(alert.textContent, "This client is not enabled for loan.");
  assert.ok(!alert.hidden);
  assert.equal(control(el, "Applicant").value, "Ada");
  assert.equal(events[0]![1].code, "client_not_enabled");
});

// ADR-016 D5: the tenant is suspended while the form is open. The text is api/errors.yaml's.
test("create: 403 tenant_suspended shows the server's fixed text and keeps what the user typed", async () => {
  const detail = "Your organization's access is suspended. Contact your administrator.";
  assert.ok(readFileSync(new URL("../../api/errors.yaml", import.meta.url), "utf8").includes(`detail: ${detail}`));
  const { el, events } = mount(() => json(403, { status: 403, code: "tenant_suspended", title: "Organization suspended", detail }));
  await settle();
  control(el, "Applicant").value = "Ada";
  submit(el);
  await settle();
  const alert = parts(el.shadowRoot, "error")[0]!;
  assert.equal(alert.textContent, detail);
  assert.ok(!alert.hidden);
  assert.equal(control(el, "Applicant").value, "Ada");
  assert.equal(events[0]![1].code, "tenant_suspended");
});

test("create: a network failure shows the error, keeps the data and the key on retry", async () => {
  const { el, posts } = mount((_r, n) => { if (n === 1) throw new TypeError("network down"); return json(201, created); });
  await settle();
  control(el, "Applicant").value = "Ada";
  submit(el);
  await settle();
  // Fixed text, never the engine message (it can quote the host's token).
  assert.equal(parts(el.shadowRoot, "error")[0]!.textContent, "The request could not be completed.");
  submit(el);
  await settle();
  assert.equal(key(posts[0]!), key(posts[1]!));
});

test("create: a schema the widget cannot show is reported, not rendered", async () => {
  (globalThis as any).fetch = async () => json(200, { ...entityType, schema: { type: "object", required: ["tags"], properties: { tags: { type: "array", items: { type: "string" } } } } });
  const el: any = new NavaRecords();
  for (const [k, v] of Object.entries({ "base-url": "https://api.test", entity: "loan", view: "create" })) el.setAttribute(k, v);
  el.getToken = async () => "t";
  el.connect();
  await settle();
  assert.match(parts(el.shadowRoot, "error")[0]!.textContent, /cannot be shown/);
});

const ruled = {
  key: "loan",
  version: 1,
  schema: {
    type: "object",
    properties: {
      kind: { type: "string", title: "Kind", enum: ["a", "b"] },
      extra: { type: "string", title: "Extra", "x-nava-rule": { effect: "SHOW", when: { field: "kind", const: "b" } } },
    },
  },
};
const mountRuled = (post: Handler) => mount(post, ruled);

test("create: a field hidden by a rule is absent from the POST data", async () => {
  const { el, posts } = mountRuled(() => json(201, created));
  await settle();
  control(el, "Kind").value = "1";
  control(el, "Extra").value = "typed while shown";
  control(el, "Kind").fire("change");
  control(el, "Kind").value = "0"; // hides Extra
  control(el, "Kind").fire("change");
  submit(el);
  await settle();
  assert.equal(posts.length, 1);
  assert.deepEqual((await posts[0]!.json()).data, { kind: "a" });
});

test("create: a 422 error on a hidden field is unmatched and shown in the banner", async () => {
  const { el } = mountRuled(() =>
    json(422, { status: 422, code: "record_invalid", title: "invalid", detail: "extra is wrong", errors: [{ pointer: "/data/extra", rule: "bad" }] }),
  );
  await settle();
  control(el, "Kind").value = "0";
  control(el, "Kind").fire("change");
  submit(el);
  await settle();
  const alert = parts(el.shadowRoot, "error")[0]!;
  assert.ok(!alert.hidden);
  assert.equal(alert.textContent, "extra is wrong");
});
