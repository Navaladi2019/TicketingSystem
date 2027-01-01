import { test } from "node:test";
import assert from "node:assert/strict";
import { createPortalClient } from "../src/index.ts";

function portal(status: number, body: unknown) {
  const calls: Request[] = [];
  const fetch = async (input: Request | string | URL) => {
    calls.push(input as Request);
    return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
  };
  return { calls, client: createPortalClient({ baseUrl: "https://acme.portal.test", fetch: fetch as typeof globalThis.fetch }) };
}
const asked = { email: "pat@customer.example", puzzle: "p", solution: "1" };

test("requestCode says which connection a 200 names", async () => {
  assert.deepEqual(await portal(200, { connection: "c1" }).client.requestCode(asked), { connection: "c1" });
});

test("requestCode names none for a 202", async () => {
  assert.equal(await portal(202, {}).client.requestCode(asked), undefined);
});

test("startCompanySignIn posts the connection and the accepted version", async () => {
  const s = portal(200, { location: "https://login.example/a" });
  assert.deepEqual(await s.client.startCompanySignIn({ connection: "c1", consent_version: "2" }), { location: "https://login.example/a" });
  const call = s.calls[0]!;
  assert.equal(new URL(call.url).pathname, "/portal/sso/start");
  assert.equal(call.method, "POST");
  assert.equal(call.credentials, "same-origin");
  assert.deepEqual(await call.json(), { connection: "c1", consent_version: "2" });
});

test("startGuest posts the solved puzzle and gives the code", async () => {
  const s = portal(201, { code: "K7MW4QXR9TDH" });
  assert.deepEqual(await s.client.startGuest({ puzzle: "p", solution: "1", consent_version: "2" }), { code: "K7MW4QXR9TDH" });
  const call = s.calls[0]!;
  assert.equal(new URL(call.url).pathname, "/portal/guest");
  assert.equal(call.method, "POST");
  assert.equal(call.credentials, "same-origin");
  assert.deepEqual(await call.json(), { puzzle: "p", solution: "1", consent_version: "2" });
});

test("lookUpGuest posts the code in the body, never the address", async () => {
  const s = portal(200, { status: "signed_in" });
  assert.deepEqual(await s.client.lookUpGuest({ code: "k7mw 4qxr 9tdh", puzzle: "p", solution: "1" }), { status: "signed_in" });
  const call = s.calls[0]!;
  assert.equal(call.url, "https://acme.portal.test/portal/guest/lookup");
  assert.deepEqual(await call.json(), { code: "k7mw 4qxr 9tdh", puzzle: "p", solution: "1" });
});
