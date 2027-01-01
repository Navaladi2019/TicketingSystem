import { test } from "node:test";
import assert from "node:assert/strict";
import { createClient } from "../src/index.ts";

test("guestTickets.reissueCode posts to the ticket with the given Idempotency-Key and no body", async () => {
  const calls: Request[] = [];
  const fetch = async (input: Request | string | URL) => {
    calls.push(input as Request);
    return new Response(JSON.stringify({ code: "R3VN8CKP6WJA" }), { status: 201, headers: { "Content-Type": "application/json" } });
  };
  const api = createClient({ baseUrl: "https://acme.test", getToken: async () => "t", fetch: fetch as typeof globalThis.fetch });
  assert.deepEqual(await api.guestTickets.reissueCode("incident", "33333333-3333-4333-8333-333333333333", { idempotencyKey: "k1" }), { code: "R3VN8CKP6WJA" });
  const call = calls[0]!;
  assert.equal(call.url, "https://acme.test/api/v1/records/incident/33333333-3333-4333-8333-333333333333/guest-code");
  assert.equal(call.method, "POST");
  assert.equal(call.headers.get("Idempotency-Key"), "k1");
  assert.equal(await call.text(), "");
});
