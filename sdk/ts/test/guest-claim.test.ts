import { test } from "node:test";
import assert from "node:assert/strict";
import { createClient } from "../src/index.ts";

test("guestTickets.claim posts the code with an Idempotency-Key", async () => {
  const calls: Request[] = [];
  const claimed = { entity_type: "delivery", id: "33333333-3333-4333-8333-333333333333", number: "CASE-0412" };
  const fetch = async (input: Request | string | URL) => {
    calls.push(input as Request);
    return new Response(JSON.stringify(claimed), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  const api = createClient({ baseUrl: "https://acme.portal.test", cookie: true, fetch: fetch as typeof globalThis.fetch });
  assert.deepEqual(await api.guestTickets.claim("K7MW4QXR9TDH", { idempotencyKey: "k1" }), claimed);
  const call = calls[0]!;
  assert.equal(call.url, "https://acme.portal.test/api/v1/guest-tickets:claim");
  assert.equal(call.method, "POST");
  assert.equal(call.headers.get("Idempotency-Key"), "k1");
  assert.equal(call.headers.get("Authorization"), null);
  assert.deepEqual(await call.json(), { code: "K7MW4QXR9TDH" });
});
