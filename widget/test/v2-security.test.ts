// Adversarial tests for the v2 elements (TICK-1408, Security & Multi-Tenancy Reviewer).
import { test } from "node:test";
import assert from "node:assert/strict";
import { installDom, findAll } from "./fake-dom.ts";

installDom();
const { NavaMyRequests, NavaRaise, hrefFor } = await import("../src/v2/index.ts");
const settle = async () => { for (let i = 0; i < 12; i++) await new Promise((r) => setTimeout(r, 0)); };
type Any = any;

function watchErrors(Ctor: Any, getToken: () => Promise<string>): { el: Any; errors: Any[] } {
  const el = new Ctor();
  el.setAttribute("base-url", "https://api.test");
  el.setAttribute("entity", "ticket");
  const errors: Any[] = [];
  el.addEventListener("nava-error", (e: Any) => errors.push(e.detail));
  el.getToken = getToken;
  return { el, errors };
}
const textOf = (n: Any): string => (n.textContent ?? "") + (n.children ?? []).map(textOf).join("");
const dump = (d: Any) => JSON.stringify([d.message, d.detail, d.title, d.code, d.fields, String(d.cause ?? "")]);

for (const Ctor of [NavaMyRequests, NavaRaise]) {
  // A host whose getToken returns a whole token response (pretty JSON) makes Headers.set throw; undici and Firefox quote the value in the message.
  test(`${Ctor.name}: a malformed token never reaches a nava-error detail or the page`, async () => {
    const { el, errors } = watchErrors(Ctor, async () => '{\n  "access_token": "SECRET-AT",\n  "refresh_token": "SECRET-RT"\n}');
    el.connect();
    await settle();
    assert.equal(errors.length, 1);
    assert.ok(!dump(errors[0]).includes("SECRET"), `nava-error detail holds the token: ${dump(errors[0])}`);
    assert.ok(!textOf(el.shadowRoot).includes("SECRET"), "the token is rendered on the page");
  });
  test(`${Ctor.name}: a getToken rejection's message never reaches a nava-error detail or the page`, async () => {
    const { el, errors } = watchErrors(Ctor, async () => { throw new Error("refresh failed for SECRET-RT"); });
    el.connect();
    await settle();
    assert.equal(errors.length, 1);
    assert.ok(!dump(errors[0]).includes("SECRET"), `nava-error detail holds the host's message: ${dump(errors[0])}`);
    assert.ok(!textOf(el.shadowRoot).includes("SECRET"));
  });
}

// The URL parser strips leading C0 controls and every tab, CR and LF, and reads "\" as "/": a check on the raw string must see through both.
for (const t of ["java\tscript:alert(1)", "java\nscript:alert(1)", "\u0001javascript:alert(1)", "/\\evil.test/{record_id}", "\\\\evil.test/{record_id}", "/\t/evil.test/{record_id}", "\u0001//evil.test/{record_id}"]) {
  test(`href-template ${JSON.stringify(t)} is refused`, () => {
    const href = hrefFor(t, "1");
    const u = href === undefined ? undefined : new URL(href, "https://host.test/");
    assert.ok(u === undefined || u.origin === "https://host.test", `rendered href resolves to ${u?.href}`);
  });
}

const reply = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status, headers: { "Content-Type": status >= 400 ? "application/problem+json" : "application/json" } });

// The SDK retries a 401 by calling getToken again. After a user switch that must not be the next user's function: the server would
// accept Alice's form as Bob's own record, in Bob's tenant.
test("user switch: a submit still in flight is never re-sent with the next user's token", async () => {
  const posts: string[] = [];
  let refuse!: () => void;
  const refused = new Promise<void>((r) => (refuse = r));
  (globalThis as Any).fetch = async (req: Request) => {
    if (req.method !== "POST") return reply({ key: "ticket", schema: { type: "object", properties: { title: { type: "string", title: "Title" } } } });
    posts.push(req.headers.get("Authorization")!);
    if (posts.length > 1) return reply({ id: "r", number: "T-1", data: {} }, 201);
    await refused;
    return reply({ code: "unauthenticated", title: "x", status: 401 }, 401);
  };
  const { el } = watchErrors(NavaRaise, async () => "alice");
  el.connect();
  await settle();
  findAll(el.shadowRoot, (n) => n.tag === "input")[0]!.value = "alice's private text";
  findAll(el.shadowRoot, (n) => n.tag === "form")[0]!.fire("submit");
  await settle();
  el.getToken = undefined; // the documented user switch
  el.getToken = async () => "bob";
  await settle();
  refuse(); // Alice's expired token is refused only now
  await settle();
  assert.deepEqual(posts, ["Bearer alice"]);
});

test("after a 401 the host's getToken is told which token was refused (SDK contract)", async () => {
  const seen: Any[] = [];
  (globalThis as Any).fetch = async () => reply({ code: "unauthenticated", title: "x", status: 401 }, 401);
  const { el } = watchErrors(NavaMyRequests, (async (ctx?: Any) => { seen.push(ctx); return "t"; }) as Any);
  el.connect();
  await settle();
  assert.deepEqual(seen, [undefined, { rejected: "t" }]);
});
