import test from "node:test";
import assert from "node:assert/strict";
import { createClient, NavaProblem, RateLimited, SDK_VERSION, VersionConflict } from "../src/index.ts";

const json = (status: number, body: unknown, headers: Record<string, string> = {}) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { "content-type": status >= 400 ? "application/problem+json" : "application/json", ...headers },
  });

const rec = (id: string, version = 1) => ({
  id, number: "INC1", version, schema_version: 1, state: "new", data: {},
  created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z",
});
const problem = (status: number, code: string, extra: object = {}) => ({
  type: `urn:nava:problem:${code}`, title: code, status, code, detail: "d", instance: "urn:nava:request:1", ...extra,
});

function harness(responses: Array<() => Response>) {
  const calls: Request[] = [];
  let tokens = 0;
  const fetch = async (input: RequestInfo | URL, init?: RequestInit) => {
    const req = input instanceof Request ? input : new Request(input, init);
    calls.push(req);
    const next = responses.shift();
    assert.ok(next, "unexpected extra request");
    return next();
  };
  const client = createClient({
    baseUrl: "http://sdk.invalid",
    getToken: async () => `tok${++tokens}`,
    fetch: fetch as typeof globalThis.fetch,
  });
  return { client, calls, tokenCalls: () => tokens };
}

test("list follows cursors until next_cursor is null and sends filters", async () => {
  const h = harness([
    () => json(200, { items: [rec("a"), rec("b")], next_cursor: "c1", total: 3 }),
    () => json(200, { items: [rec("c")], next_cursor: null, total: 3 }),
  ]);
  const ids: string[] = [];
  for await (const r of h.client.records.list("incident", { filter: { state: "new", p: ["1", "2"] }, pageSize: 2 })) ids.push(r.id);
  assert.deepEqual(ids, ["a", "b", "c"]);
  assert.equal(h.calls.length, 2);
  const u1 = new URL(h.calls[0]!.url);
  assert.equal(u1.searchParams.get("filter[state]"), "new");
  assert.equal(u1.searchParams.get("filter[p][in]"), "1,2");
  assert.equal(u1.searchParams.get("limit"), "2");
  assert.equal(new URL(h.calls[1]!.url).searchParams.get("cursor"), "c1");
});

test("list of an empty page ends", async () => {
  const h = harness([() => json(200, { items: [], next_cursor: null, total: 0 })]);
  const out = [];
  for await (const r of h.client.records.list("incident")) out.push(r);
  assert.equal(out.length, 0);
});

test("every request carries the Nava-SDK header and a fresh bearer token", async () => {
  const h = harness([() => json(200, rec("a", 4), { ETag: 'W/"4"' })]);
  const { record, version } = await h.client.records.get("incident", "a");
  assert.equal(record.id, "a");
  assert.equal(version, 4);
  assert.equal(h.calls[0]!.headers.get("Nava-SDK"), `ts/${SDK_VERSION}`);
  assert.equal(h.calls[0]!.headers.get("Authorization"), "Bearer tok1");
});

test("401 calls getToken once more and retries once with the same Idempotency-Key", async () => {
  const h = harness([() => json(401, problem(401, "unauthenticated")), () => json(201, rec("n"))]);
  const r = await h.client.records.create("incident", { a: 1 });
  assert.equal(r.id, "n");
  assert.equal(h.tokenCalls(), 2);
  assert.equal(h.calls.length, 2);
  const k = h.calls[0]!.headers.get("Idempotency-Key");
  assert.match(k!, /^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/);
  assert.equal(h.calls[1]!.headers.get("Idempotency-Key"), k);
  assert.equal(h.calls[1]!.headers.get("Authorization"), "Bearer tok2");
  assert.deepEqual(await h.calls[1]!.json(), { data: { a: 1 } });
});

test("a second 401 throws and does not retry again", async () => {
  const h = harness([() => json(401, problem(401, "unauthenticated")), () => json(401, problem(401, "unauthenticated"))]);
  await assert.rejects(h.client.records.get("incident", "a"), (e: unknown) => e instanceof NavaProblem && e.status === 401);
  assert.equal(h.tokenCalls(), 2);
  assert.equal(h.calls.length, 2);
});

test("create uses the given idempotency key and generates distinct keys otherwise", async () => {
  const h = harness([() => json(201, rec("a")), () => json(201, rec("b")), () => json(201, rec("c"))]);
  await h.client.records.create("incident", {}, { idempotencyKey: "my-key" });
  await h.client.records.create("incident", {});
  await h.client.records.create("incident", {});
  assert.equal(h.calls[0]!.headers.get("Idempotency-Key"), "my-key");
  assert.notEqual(h.calls[1]!.headers.get("Idempotency-Key"), h.calls[2]!.headers.get("Idempotency-Key"));
});

test("update sends If-Match from the version and a merge-patch body", async () => {
  const h = harness([() => json(200, rec("a", 6))]);
  const r = await h.client.records.update("incident", "a", { x: null }, { version: 5 });
  assert.equal(r.version, 6);
  const c = h.calls[0]!;
  assert.equal(c.method, "PATCH");
  assert.equal(c.headers.get("If-Match"), 'W/"5"');
  assert.ok(c.headers.get("Idempotency-Key"));
  assert.match(c.headers.get("Content-Type")!, /application\/merge-patch\+json/);
  assert.deepEqual(await c.json(), { data: { x: null } });
});

test("update sends a state change on its own, or with a data patch", async () => {
  const h = harness([() => json(200, rec("a", 6)), () => json(200, rec("a", 7))]);
  await h.client.records.update("incident", "a", {}, { version: 5, state: "resolved" });
  await h.client.records.update("incident", "a", { x: 1 }, { version: 6, state: "new" });
  assert.deepEqual(await h.calls[0]!.json(), { state: "resolved" });
  assert.deepEqual(await h.calls[1]!.json(), { data: { x: 1 }, state: "new" });
});

test("412 becomes VersionConflict", async () => {
  const h = harness([() => json(412, problem(412, "version_conflict"), { ETag: 'W/"9"' })]);
  await assert.rejects(h.client.records.update("incident", "a", {}, { version: 1 }), (e: unknown) => {
    assert.ok(e instanceof VersionConflict);
    assert.ok(e instanceof NavaProblem);
    assert.equal(e.code, "version_conflict");
    return true;
  });
});

test("422 record_invalid becomes NavaProblem with fields", async () => {
  const errors = [{ pointer: "/data/title", rule: "required" }];
  const h = harness([() => json(422, problem(422, "record_invalid", { errors }))]);
  await assert.rejects(h.client.records.create("incident", {}), (e: unknown) => {
    assert.ok(e instanceof NavaProblem && !(e instanceof VersionConflict));
    assert.equal(e.status, 422);
    assert.equal(e.code, "record_invalid");
    assert.deepEqual(e.fields, errors);
    return true;
  });
});

test("429 becomes RateLimited with retryAfter seconds", async () => {
  const h = harness([() => json(429, problem(429, "rate_limited"), { "Retry-After": "7" })]);
  await assert.rejects(h.client.records.get("incident", "a"), (e: unknown) => {
    assert.ok(e instanceof RateLimited);
    assert.equal(e.retryAfter, 7);
    return true;
  });
});

test("429 without Retry-After leaves retryAfter undefined", async () => {
  const h = harness([() => json(429, problem(429, "rate_limited"))]);
  await assert.rejects(h.client.records.get("incident", "a"), (e: unknown) => e instanceof RateLimited && e.retryAfter === undefined);
});

test("a non-JSON error body still throws NavaProblem", async () => {
  const h = harness([() => new Response("<html>bad gateway</html>", { status: 502 })]);
  await assert.rejects(h.client.records.get("incident", "a"), (e: unknown) => e instanceof NavaProblem && e.status === 502 && e.code === "unknown");
});

// TICK-828 review (PR #665): getToken must run before every request, not once per client.
test("each request asks getToken again; the token is not kept between requests", async () => {
  const h = harness([
    () => json(200, { items: [rec("a")], next_cursor: "c1", total: 2 }),
    () => json(200, { items: [rec("b")], next_cursor: null, total: 2 }),
    () => json(200, rec("a")),
  ]);
  for await (const _ of h.client.records.list("incident")) { /* drain */ }
  await h.client.records.get("incident", "a");
  assert.equal(h.tokenCalls(), 3);
  assert.deepEqual(h.calls.map((c) => c.headers.get("Authorization")), ["Bearer tok1", "Bearer tok2", "Bearer tok3"]);
});

// TICK-828 review (PR #665): the Nava-SDK header must carry the package version, so a version bump cannot leave it stale.
test("SDK_VERSION equals the version in package.json", async () => {
  const { readFile } = await import("node:fs/promises");
  const pkg = JSON.parse(await readFile(new URL("../package.json", import.meta.url), "utf8")) as { version: string };
  assert.equal(SDK_VERSION, pkg.version);
});

test("listPage returns one page with its cursor; range filters use [gte]/[lt]", async () => {
  const h = harness([() => json(200, { items: [rec("a")], next_cursor: "c9", total: 5, total_state: "exact" })]);
  const page = await h.client.records.listPage("loan", { pageSize: 1, cursor: "c8", filter: { amount: { gte: 10, lt: 20 } } });
  assert.equal(page.next_cursor, "c9");
  const url = new URL(h.calls[0]!.url);
  assert.equal(url.searchParams.get("cursor"), "c8");
  assert.equal(url.searchParams.get("filter[amount][gte]"), "10");
  assert.equal(url.searchParams.get("filter[amount][lt]"), "20");
});

test("entityTypes.get reads the current version with its schema", async () => {
  const h = harness([() => json(200, { key: "loan", schema: { type: "object" }, version: 2 })]);
  const t = await h.client.entityTypes.get("loan");
  assert.equal(new URL(h.calls[0]!.url).pathname, "/api/v1/entity-types/loan");
  assert.deepEqual(t.schema, { type: "object" });
});

test("list works detached from records, and a null filter value is skipped", async () => {
  const h = harness([() => json(200, { items: [rec("a")], next_cursor: null, total: 1 })]);
  const { list } = h.client.records;
  const seen: string[] = [];
  for await (const r of list("loan", { filter: { a: null as never, b: "x" } })) seen.push(r.id);
  assert.deepEqual(seen, ["a"]);
  const url = new URL(h.calls[0]!.url);
  assert.equal(url.searchParams.has("filter[a]"), false);
  assert.equal(url.searchParams.get("filter[b]"), "x");
});

test("me, principals and tenant time zone use the console read endpoints", async () => {
  const h = harness([
    () => json(200, { user_id: "u", tenant_id: "t", groups: [], display_name: null, idp_alias: "", group_paths: [] }),
    () => json(200, { items: [{ id: "a", kind: "user", display_name: null }] }),
    () => json(200, { time_zone: "Europe/Berlin" }),
  ]);
  assert.equal((await h.client.me.get()).tenant_id, "t");
  assert.deepEqual(await h.client.principals.list(["a", "b"]), [{ id: "a", kind: "user", display_name: null }]);
  assert.deepEqual(await h.client.principals.list([]), []);
  assert.equal((await h.client.tenantSettings.getTimeZone()).time_zone, "Europe/Berlin");
  assert.deepEqual(h.calls.map((c) => new URL(c.url).pathname), ["/api/v1/me", "/api/v1/principals", "/api/v1/tenant/settings/time-zone"]);
  assert.equal(new URL(h.calls[1]!.url).searchParams.get("id"), "a,b");
  await assert.rejects(h.client.principals.list(Array.from({ length: 101 }, (_, i) => String(i))), RangeError);
});

test("me.getTimeZone reads the zone and its ETag; setTimeZone sends If-Match and one Idempotency-Key, null clears", async () => {
  const h = harness([
    () => new Response(JSON.stringify({ time_zone: null }), { status: 200, headers: { "Content-Type": "application/json", ETag: '"e0"' } }),
    () => new Response(JSON.stringify({ time_zone: "Europe/Berlin" }), { status: 200, headers: { "Content-Type": "application/json", ETag: '"e1"' } }),
    () => new Response(JSON.stringify({ time_zone: null }), { status: 200, headers: { "Content-Type": "application/json", ETag: '"e0"' } }),
  ]);
  assert.deepEqual(await h.client.me.getTimeZone(), { time_zone: null, etag: '"e0"' });
  assert.deepEqual(await h.client.me.setTimeZone("Europe/Berlin", { etag: '"e0"', idempotencyKey: "k1" }), { time_zone: "Europe/Berlin", etag: '"e1"' });
  await h.client.me.setTimeZone(null, { etag: '"e1"' });
  assert.equal(h.calls[1]!.method, "PUT");
  assert.equal(new URL(h.calls[1]!.url).pathname, "/api/v1/me/time-zone");
  assert.equal(h.calls[1]!.headers.get("If-Match"), '"e0"');
  assert.equal(h.calls[1]!.headers.get("Idempotency-Key"), "k1");
  assert.match(h.calls[2]!.headers.get("Idempotency-Key") ?? "", /^[0-9a-f-]{36}$/);
});

test("setTimeZone turns a 412 and a 422 into a NavaProblem", async () => {
  const problem = (status: number, code: string) => () =>
    new Response(JSON.stringify({ type: "urn:nava:problem:" + code, title: "t", status, code, detail: "d", instance: "i" }), { status, headers: { "Content-Type": "application/problem+json" } });
  const h = harness([problem(412, "version_conflict"), problem(422, "invalid_time_zone")]);
  await assert.rejects(h.client.me.setTimeZone("UTC", { etag: '"x"' }), (e: { status: number }) => e.status === 412);
  await assert.rejects(h.client.me.setTimeZone("Mars/Olympus", { etag: '"x"' }), (e: { status: number }) => e.status === 422);
});

test("the retry after a 401 tells getToken which token was refused", async () => {
  const seen: Array<{ rejected: string } | undefined> = [];
  const responses = [() => json(401, problem(401, "unauthorized")), () => json(200, rec("a"))];
  const client = createClient({
    baseUrl: "http://sdk.invalid",
    getToken: async (ctx) => {
      seen.push(ctx);
      return ctx ? "fresh" : "stale";
    },
    fetch: (async () => responses.shift()!()) as typeof globalThis.fetch,
  });
  await client.records.get("incident", "a");
  assert.deepEqual(seen, [undefined, { rejected: "stale" }]);
});

test("records.history and audit.listPage read one page each, with cursor and filters", async () => {
  const h = harness([
    () => json(200, { items: [{ at: "2026-01-01T00:00:00Z", source: "api", action: "create", changed: [], after: { a: 1 } }], next_cursor: "n1" }),
    () => json(200, { items: [], next_page_token: "p2" }),
  ]);
  const hist = await h.client.records.history("incident", "r1", { cursor: "c0", limit: 5 });
  assert.equal(hist.next_cursor, "n1");
  assert.equal(hist.items[0]!.after["a"], 1);
  const u1 = new URL(h.calls[0]!.url);
  assert.equal(u1.pathname, "/api/v1/records/incident/r1/history");
  assert.equal(u1.searchParams.get("cursor"), "c0");
  assert.equal(u1.searchParams.get("limit"), "5");
  const page = await h.client.audit.listPage({ subject_type: "record", subject_id: "r1" });
  assert.equal(page.next_page_token, "p2");
  const u2 = new URL(h.calls[1]!.url);
  assert.equal(u2.pathname, "/api/v1/audit/entries");
  assert.equal(u2.searchParams.get("subject_id"), "r1");
});

test("entityTypes.list and capabilities, comments.list and add (one Idempotency-Key, public by default)", async () => {
  const comment = { id: "c1", record_id: "r1", visibility: "public", body: "hi", author_id: "u1", created_at: "2026-01-01T00:00:00Z" };
  const h = harness([
    () => json(200, { items: [{ key: "incident", name: "Incident", number_prefix: "INC", numbering_mode: "gaps", current_version: 1, updated_at: "2026-01-01T00:00:00Z" }] }),
    () => json(200, { ops: ["read", "create"], readable: ["title"], writable: ["title"] }),
    () => json(200, { items: [comment] }),
    () => json(201, comment),
  ]);
  assert.equal((await h.client.entityTypes.list({ limit: 5 })).items[0]?.key, "incident");
  assert.deepEqual((await h.client.entityTypes.capabilities("incident")).ops, ["read", "create"]);
  assert.equal((await h.client.records.comments.list("incident", "r1")).items.length, 1);
  await h.client.records.comments.add("incident", "r1", "hi", { idempotencyKey: "k1" });
  const [list, caps, comments, add] = h.calls;
  assert.match(list!.url, /\/api\/v1\/entity-types\?limit=5/);
  assert.match(caps!.url, /\/entity-types\/incident\/capabilities$/);
  assert.match(comments!.url, /\/records\/incident\/r1\/comments$/);
  assert.equal(add!.headers.get("Idempotency-Key"), "k1");
  assert.deepEqual(await add!.json(), { visibility: "public", body: "hi" });
});

test("transitions.list sends Accept-Language; take sends If-Match, the given Idempotency-Key and {to} only", async () => {
  const h = harness([
    () => json(200, [{ to: "in_progress", label: "Reopen" }]),
    () => json(200, { record_id: "a", state: "in_progress", version: 4 }),
  ]);
  const list = await h.client.records.transitions.list("incident", "a", { acceptLanguage: "fr-CA,en;q=0.9" });
  assert.deepEqual(list, [{ to: "in_progress", label: "Reopen" }]);
  assert.equal(h.calls[0]!.method, "GET");
  assert.equal(h.calls[0]!.headers.get("Accept-Language"), "fr-CA,en;q=0.9");
  const done = await h.client.records.transitions.take("incident", "a", "in_progress", { version: 3, idempotencyKey: "k1" });
  assert.equal(done.state, "in_progress");
  const c = h.calls[1]!;
  assert.equal(c.headers.get("If-Match"), 'W/"3"');
  assert.equal(c.headers.get("Idempotency-Key"), "k1");
  assert.deepEqual(await c.json(), { to: "in_progress" });
});

test("transitions.take: a 403 is a NavaProblem", async () => {
  const h = harness([() => json(403, problem(403, "forbidden"))]);
  await assert.rejects(h.client.records.transitions.take("incident", "a", "x", { version: 1 }), (e: unknown) => e instanceof NavaProblem && e.status === 403);
});

test("listPage sends sort, and a field_not_ready problem carries index_progress", async () => {
  const h = harness([
    () => json(200, { items: [], next_cursor: null, total: 0, total_state: "exact" }),
    () => json(422, problem(422, "field_not_ready", { index_progress: 42 })),
  ]);
  await h.client.records.listPage("loan", { sort: "-state" });
  assert.equal(new URL(h.calls[0]!.url).searchParams.get("sort"), "-state");
  await assert.rejects(h.client.records.listPage("loan", { filter: { amount: 1 } }), (e: unknown) => {
    assert.ok(e instanceof NavaProblem);
    assert.equal(e.code, "field_not_ready");
    assert.equal(e.indexProgress, 42);
    return true;
  });
});

test("entityTypes.create posts the body with its Idempotency-Key", async () => {
  const h = harness([() => json(201, { key: "k1", version: 1 })]);
  await h.client.entityTypes.create({ key: "k1", name: "K", number_prefix: "KK", definition: { schema: {} } }, { idempotencyKey: "idem-1" });
  const r = h.calls[0]!;
  assert.equal(r.method, "POST");
  assert.equal(new URL(r.url).pathname, "/api/v1/entity-types");
  assert.equal(r.headers.get("Idempotency-Key"), "idem-1");
  assert.deepEqual(await r.json(), { key: "k1", name: "K", number_prefix: "KK", definition: { schema: {} } });
});

test("entityTypes.publish sends If-Match W/version and the same key on a retry, a new key after an edit", async () => {
  const h = harness([() => json(502, problem(502, "bad_gateway")), () => json(200, { version: 4 }), () => json(200, { version: 5 })]);
  await assert.rejects(h.client.entityTypes.publish("inc", { definition: { a: 1 } }, { version: 3, idempotencyKey: "k-a" }));
  await h.client.entityTypes.publish("inc", { definition: { a: 1 } }, { version: 3, idempotencyKey: "k-a" });
  await h.client.entityTypes.publish("inc", { definition: { a: 2 } }, { version: 4, idempotencyKey: "k-b" });
  assert.equal(h.calls[0]!.headers.get("Idempotency-Key"), h.calls[1]!.headers.get("Idempotency-Key"));
  assert.notEqual(h.calls[1]!.headers.get("Idempotency-Key"), h.calls[2]!.headers.get("Idempotency-Key"));
  assert.equal(h.calls[1]!.headers.get("If-Match"), 'W/"3"');
  assert.equal(new URL(h.calls[1]!.url).pathname, "/api/v1/entity-types/inc/versions");
  assert.deepEqual(await h.calls[1]!.json(), { definition: { a: 1 } });
});

test("entityTypes.version and backfillFailures use their paths and query", async () => {
  const h = harness([() => json(200, { version: 2 }), () => json(200, { items: [] })]);
  await h.client.entityTypes.version("inc", 2);
  await h.client.entityTypes.backfillFailures("inc", { cursor: "c", limit: 10 });
  assert.equal(new URL(h.calls[0]!.url).pathname, "/api/v1/entity-types/inc/versions/2");
  const u = new URL(h.calls[1]!.url);
  assert.equal(u.pathname, "/api/v1/entity-types/inc/backfill/failures");
  assert.equal(u.searchParams.get("cursor"), "c");
  assert.equal(u.searchParams.get("limit"), "10");
});

test("access.get, put and explain", async () => {
  const h = harness([() => json(200, { version: 1 }), () => json(200, { version: 2 }), () => json(200, { decision: "allow" })]);
  await h.client.access.get("inc");
  await h.client.access.put("inc", { rules: { format: 2 }, masks: [] }, { version: 0, idempotencyKey: "i1" });
  await h.client.access.explain({ entity: "inc", record: "r1", user: "u1" });
  assert.equal(new URL(h.calls[0]!.url).pathname, "/api/v1/entity-types/inc/access");
  const put = h.calls[1]!;
  assert.equal(put.method, "PUT");
  assert.equal(put.headers.get("If-Match"), 'W/"0"');
  assert.equal(put.headers.get("Idempotency-Key"), "i1");
  assert.deepEqual(await put.json(), { rules: { format: 2 }, masks: [] });
  const u = new URL(h.calls[2]!.url);
  assert.equal(u.pathname, "/api/v1/access/explain");
  assert.equal(u.searchParams.get("entity"), "inc");
  assert.equal(u.searchParams.get("record"), "r1");
  assert.equal(u.searchParams.get("user"), "u1");
});

test("access.put 412 is a VersionConflict", async () => {
  const h = harness([() => json(412, problem(412, "version_conflict"))]);
  await assert.rejects(h.client.access.put("inc", { rules: {}, masks: [] }, { version: 1 }), VersionConflict);
});

test("audit.export streams into a Blob with the token in a header, never the URL, and reports progress", async () => {
  const enc = new TextEncoder();
  const h = harness([
    () =>
      new Response(new ReadableStream({ start(c) { c.enqueue(enc.encode("abc")); c.enqueue(enc.encode("de")); c.close(); } }), {
        status: 200,
        headers: { "content-type": "application/x-ndjson" },
      }),
  ]);
  const seen: number[] = [];
  const out = await h.client.audit.export({ from: "2026-12-01T00:00:00Z", to: "2026-12-08T00:00:00Z", format: "jsonl" }, { onProgress: (n) => seen.push(n) });
  assert.equal(await out.blob.text(), "abcde");
  assert.equal(out.contentType, "application/x-ndjson");
  assert.deepEqual(seen, [3, 5]);
  const req = h.calls[0]!;
  const u = new URL(req.url);
  assert.equal(u.pathname, "/api/v1/audit/entries:export");
  assert.equal(u.searchParams.get("format"), "jsonl");
  assert.equal(req.headers.get("Authorization"), "Bearer tok1");
  assert.ok(!req.url.includes("tok1"), "no token in the URL");
});

test("audit.export 409 is a NavaProblem the screen reads as already running", async () => {
  const h = harness([() => json(409, problem(409, "export_in_progress"))]);
  await assert.rejects(h.client.audit.export(), (e: unknown) => e instanceof NavaProblem && e.status === 409 && e.code === "export_in_progress");
});

test("an empty filter sends filter[<prop>][empty]=true", async () => {
  const h = harness([() => json(200, { items: [], total: 0 })]);
  await h.client.records.listPage("incident", { filter: { assignment_group: { empty: true }, state: ["new"] } });
  const u = new URL(h.calls[0]!.url);
  assert.equal(u.searchParams.get("filter[assignment_group][empty]"), "true");
  assert.equal(u.searchParams.get("filter[state][in]"), "new");
});

test("groups.list reads GET /groups and returns items and truncated", async () => {
  const h = harness([() => json(200, { items: [{ id: "g1", path: "/a" }], truncated: true }), () => json(403, problem(403, "forbidden"))]);
  assert.deepEqual(await h.client.groups.list(), { items: [{ id: "g1", path: "/a" }], truncated: true });
  assert.equal(new URL(h.calls[0]!.url).pathname, "/api/v1/groups");
  await assert.rejects(h.client.groups.list(), (e) => e instanceof NavaProblem && e.status === 403);
});

test("tenant theme: GET gives the ETag, PUT sends it as If-Match with an Idempotency-Key", async () => {
  const h = harness([
    () => json(200, { light: {} }, { ETag: '"a"' }),
    () => json(200, { light: { "radius-md": "8px" } }, { ETag: '"b"' }),
  ]);
  assert.deepEqual(await h.client.tenantSettings.getTheme(), { light: {}, etag: '"a"' });
  const out = await h.client.tenantSettings.setTheme({ light: { "radius-md": "8px" } }, { etag: '"a"', idempotencyKey: "k1" });
  assert.deepEqual(out, { light: { "radius-md": "8px" }, etag: '"b"' });
  assert.equal(new URL(h.calls[1]!.url).pathname, "/api/v1/tenant/settings/theme");
  assert.equal(h.calls[1]!.headers.get("If-Match"), '"a"');
  assert.equal(h.calls[1]!.headers.get("Idempotency-Key"), "k1");
  assert.deepEqual(await h.calls[1]!.json(), { light: { "radius-md": "8px" } });
});

test("a 409 second_approval_required carries its reasons", async () => {
  const reasons = [{ code: "subject_added", pointer: "/rules/policies/0", op: "read" }];
  const h = harness([() => json(409, problem(409, "second_approval_required", { reasons }))]);
  await assert.rejects(h.client.access.put("incident", { rules: {}, masks: [] }, { version: 1 }), (e: unknown) => {
    assert.ok(e instanceof NavaProblem);
    assert.equal(e.code, "second_approval_required");
    assert.deepEqual(e.reasons, reasons);
    return true;
  });
});

test("the setting request is a POST of kind setting and value false, never a PUT", async () => {
  const h = harness([() => json(201, { id: "r1", kind: "setting" })]);
  await h.client.accessChangeRequests.fileSetting({ idempotencyKey: "k1" });
  const req = h.calls[0]!;
  assert.equal(req.method, "POST");
  assert.equal(new URL(req.url).pathname, "/api/v1/access-change-requests");
  assert.equal(req.headers.get("Idempotency-Key"), "k1");
  assert.deepEqual(await req.json(), { kind: "setting", setting_value: false });
});

test("evaluate sends If-Match with the version read; the list passes state and cursor; groups pass q", async () => {
  const h = harness([
    () => json(200, { problems: [], classification: null, impact: null }),
    () => json(200, { items: [], next_cursor: "n2" }),
    () => json(200, { items: [], truncated: false }),
  ]);
  await h.client.access.evaluate("incident", { document: { format: 2 } }, { version: 3 });
  assert.equal(h.calls[0]!.headers.get("If-Match"), 'W/"3"');
  assert.equal(new URL(h.calls[0]!.url).pathname, "/api/v1/entity-types/incident/access:evaluate");
  const page = await h.client.accessChangeRequests.list({ state: "pending", cursor: "n1" });
  assert.equal(page.next_cursor, "n2");
  const u = new URL(h.calls[1]!.url);
  assert.equal(u.searchParams.get("state"), "pending");
  assert.equal(u.searchParams.get("cursor"), "n1");
  await h.client.groups.list({ q: "contr" });
  assert.equal(new URL(h.calls[2]!.url).searchParams.get("q"), "contr");
});

const runBody = { id: "r1", state: "stopped", steps: [] };

test("workflow runs: one page of a record's runs, with the cursor", async () => {
  const h = harness([() => json(200, { items: [], next_cursor: "n" })]);
  const page = await h.client.records.runs("incident", "a b", { cursor: "c1" });
  assert.equal(page.next_cursor, "n");
  assert.equal(h.calls[0]!.method, "GET");
  const url = new URL(h.calls[0]!.url);
  assert.equal(url.pathname, "/api/v1/records/incident/a%20b/runs");
  assert.equal(url.searchParams.get("cursor"), "c1");
});

test("workflow runs: get reads one run; a 404 is a NavaProblem", async () => {
  const h = harness([() => json(200, runBody), () => json(404, problem(404, "not_found"))]);
  assert.equal((await h.client.workflowRuns.get("r1")).id, "r1");
  assert.equal(new URL(h.calls[0]!.url).pathname, "/api/v1/workflow-runs/r1");
  await assert.rejects(h.client.workflowRuns.get("r2"), (e) => e instanceof NavaProblem && e.status === 404);
});

test("workflow runs: stop posts to :stop with the caller's key, and no body", async () => {
  const h = harness([() => json(200, runBody), () => json(409, problem(409, "run_closed"))]);
  await h.client.workflowRuns.stop("r1", { idempotencyKey: "k-1" });
  assert.equal(h.calls[0]!.method, "POST");
  assert.equal(new URL(h.calls[0]!.url).pathname, "/api/v1/workflow-runs/r1:stop");
  assert.equal(h.calls[0]!.headers.get("Idempotency-Key"), "k-1");
  assert.equal(await h.calls[0]!.text(), "");
  await assert.rejects(h.client.workflowRuns.stop("r1"), (e) => e instanceof NavaProblem && e.code === "run_closed");
  assert.ok(h.calls[1]!.headers.get("Idempotency-Key"));
});

test("workflow runs: retry posts to :retry with the caller's key, and no body", async () => {
  const h = harness([() => json(200, runBody), () => json(409, problem(409, "already_retried"))]);
  await h.client.workflowRuns.retry("r1", { idempotencyKey: "k-1" });
  assert.equal(h.calls[0]!.method, "POST");
  assert.equal(new URL(h.calls[0]!.url).pathname, "/api/v1/workflow-runs/r1:retry");
  assert.equal(h.calls[0]!.headers.get("Idempotency-Key"), "k-1");
  assert.equal(await h.calls[0]!.text(), "");
  await assert.rejects(h.client.workflowRuns.retry("r1"), (e) => e instanceof NavaProblem && e.code === "already_retried");
  assert.ok(h.calls[1]!.headers.get("Idempotency-Key"));
});

test("workflows: board asks for the numbers and boardRuns for the cards of one entry", async () => {
  const count = { count: 2, not_all_counted: false };
  const h = harness([
    () => json(200, { workflow: { key: "triage", name: null, current_version: 1 }, failed: count, steps: [], hidden: null }),
    () => json(200, { items: [], next_cursor: "c2" }),
    () => json(400, problem(400, "validation_failed")),
  ]);
  assert.deepEqual((await h.client.workflows.board("triage")).failed, count);
  assert.equal(new URL(h.calls[0]!.url).pathname, "/api/v1/workflow-definitions/triage/board");
  assert.equal(new URL(h.calls[0]!.url).search, "");
  assert.equal((await h.client.workflows.boardRuns("triage", "failed", { version: 2, cursor: "c1", limit: 20 })).next_cursor, "c2");
  assert.deepEqual(Object.fromEntries(new URL(h.calls[1]!.url).searchParams), { runs: "failed", version: "2", cursor: "c1", limit: "20" });
  await assert.rejects(h.client.workflows.boardRuns("triage", "waiting"), (e) => e instanceof NavaProblem && e.code === "validation_failed");
});
