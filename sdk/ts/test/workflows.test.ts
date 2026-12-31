// The workflow operations send and return the draft as text, so long numbers stay as written (TICK-1903).
import assert from "node:assert/strict";
import { test } from "node:test";

import { createClient, NavaProblem, VersionConflict } from "../src/index.ts";

const BIG = '{"body":{"steps":[{"value":9007199254740993}]},"base_version":0}';

function client(answer: () => Response) {
  const sent: Array<{ method: string; url: string; headers: Headers; body: string }> = [];
  const api = createClient({
    baseUrl: "http://nava.test",
    getToken: async () => "t",
    fetch: (async (req: Request) => {
      sent.push({ method: req.method, url: req.url, headers: req.headers, body: await req.clone().text() });
      return answer();
    }) as typeof globalThis.fetch,
  });
  return { api, sent };
}

test("a draft is read and saved as the bytes on the wire", async () => {
  const { api, sent } = client(() => new Response(BIG, { status: 200, headers: { ETag: '"e2"', "Content-Type": "application/json" } }));
  assert.deepEqual(await api.workflows.draft("a_b"), { text: BIG, etag: '"e2"' });
  assert.deepEqual(await api.workflows.saveDraft("a_b", BIG, { etag: '"e2"' }), { etag: '"e2"' });
  assert.equal(sent[1]!.body, BIG);
  assert.equal(sent[1]!.headers.get("If-Match"), '"e2"');
  assert.equal(sent[1]!.headers.get("If-None-Match"), null);
  assert.ok(sent[1]!.headers.get("Idempotency-Key"));
  assert.match(sent[1]!.headers.get("Content-Type") ?? "", /application\/json/);
});

test("a first save creates, and a publish sends the ETag and the key", async () => {
  const { api, sent } = client(() => new Response('{"version":3}', { status: 201, headers: { ETag: '"e1"' } }));
  await api.workflows.saveDraft("a_b", BIG, { etag: null });
  assert.equal(sent[0]!.headers.get("If-None-Match"), "*");
  assert.deepEqual(await api.workflows.publishDraft("a_b", { etag: '"e1"', includeAlreadyDue: true, idempotencyKey: "k" }), { version: 3 });
  assert.equal(sent[1]!.headers.get("Idempotency-Key"), "k");
  assert.equal(sent[1]!.body, '{"include_already_due":true}');
  assert.ok(sent[1]!.url.endsWith("/api/v1/workflow-definitions/a_b/draft:publish") || sent[1]!.url.endsWith("draft%3Apublish"), sent[1]!.url);
});

test("a refusal says who changed the draft, or which version is current", async () => {
  const problem = (status: number, extra: object) => () => new Response(JSON.stringify({ code: "x", ...extra }), { status });
  await assert.rejects(client(problem(412, { updated_by: { id: "u", display_name: "Omar" }, updated_at: "2026-01-01T00:00:00Z" })).api.workflows.saveDraft("a_b", BIG, { etag: "e" }), (e) =>
    e instanceof VersionConflict && e.changed?.updated_by?.display_name === "Omar",
  );
  await assert.rejects(client(problem(409, { current_version: 7, published_by: null })).api.workflows.publishDraft("a_b", { etag: "e", includeAlreadyDue: false }), (e) =>
    e instanceof NavaProblem && e.changed?.current_version === 7 && e.changed.published_by === null,
  );
});
