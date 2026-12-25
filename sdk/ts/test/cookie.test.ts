import { test } from "node:test";
import assert from "node:assert/strict";
import { createClient, createPortalClient, NavaProblem, RateLimited } from "../src/index.ts";

const json = (body: unknown, status = 200, headers: Record<string, string> = {}) =>
  new Response(body === null ? null : JSON.stringify(body), { status, headers: { "Content-Type": "application/json", ...headers } });

function stub(answer: () => Response) {
  const calls: Request[] = [];
  const fetch = async (input: Request | string | URL, init?: RequestInit) => {
    calls.push(input instanceof Request ? input : new Request(input, init));
    return answer();
  };
  return { calls, fetch: fetch as typeof globalThis.fetch };
}

test("cookie mode sends same-origin credentials and never an Authorization header", async () => {
  const s = stub(() => json({ user_id: "u" }));
  await createClient({ baseUrl: "https://acme.portal.test", cookie: true, fetch: s.fetch }).me.get();
  assert.equal(s.calls[0]!.credentials, "same-origin");
  assert.equal(s.calls[0]!.headers.get("Authorization"), null);
  assert.match(s.calls[0]!.headers.get("Nava-SDK") ?? "", /^ts\//);
});

test("cookie mode does not retry a 401: there is no token to refresh", async () => {
  const s = stub(() => json({ code: "invalid_token" }, 401));
  const client = createClient({ baseUrl: "https://acme.portal.test", cookie: true, fetch: s.fetch });
  await assert.rejects(client.me.get(), (e: unknown) => e instanceof NavaProblem && e.status === 401);
  assert.equal(s.calls.length, 1);
});

test("the portal client calls the sign-in operations on its own address", async () => {
  const s = stub(() => json({ status: "pending" }));
  const portal = createPortalClient({ baseUrl: "https://acme.portal.test", fetch: s.fetch });
  await portal.config();
  await portal.puzzle();
  await portal.requestCode({ email: "a@b.test", puzzle: "p", solution: "1" });
  assert.deepEqual(await portal.verifyCode({ email: "a@b.test", code: "X" }), { status: "pending" });
  assert.deepEqual(
    s.calls.map((c) => `${c.method} ${new URL(c.url).pathname}`),
    ["GET /portal/config", "GET /portal/puzzle", "POST /portal/code", "POST /portal/code/verify"],
  );
  for (const c of s.calls) {
    assert.equal(c.credentials, "same-origin");
    assert.equal(c.headers.get("Authorization"), null);
  }
  assert.equal(s.calls[2]!.headers.get("Content-Type"), "application/json");
  assert.deepEqual(await s.calls[2]!.json(), { email: "a@b.test", puzzle: "p", solution: "1" });
});

test("portal logout takes the empty 204", async () => {
  const s = stub(() => json(null, 204));
  await createPortalClient({ baseUrl: "https://acme.portal.test", fetch: s.fetch }).logout();
  assert.equal(s.calls[0]!.method, "POST");
});

test("a refused portal call is a NavaProblem", async () => {
  const s = stub(() => json({ code: "rate_limited" }, 429, { "Retry-After": "3" }));
  const portal = createPortalClient({ baseUrl: "https://acme.portal.test", fetch: s.fetch });
  await assert.rejects(portal.config(), (e: unknown) => e instanceof RateLimited && e.retryAfter === 3);
});
