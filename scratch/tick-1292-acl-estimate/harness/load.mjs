// TICK-1291 harness, reused by TICK-1292: the kit's S21.19 cell loop (8 clients, 40 req/s, 2 s warm-up, S s),
// AND cell and no-filter control, as Alice and admin, R repetitions.
const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT}`;
const AND = 'filter[priority][gte]=2&filter[due_at][lt]=2026-01-01T12:00:00Z';
const S = Number(process.env.S || 15), R = Number(process.env.R || 3);
async function token(u, p) {
  const r = await fetch(`${KC}/realms/nava/protocol/openid-connect/token`, { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: new URLSearchParams({ grant_type: 'password', client_id: 'nava-web', scope: 'openid', username: u, password: p }) });
  return (await r.json()).access_token;
}
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
async function cell(tok, q, clients = 8, rate = 40) {
  const period = clients * 1000 / rate, ms = [], st = {};
  const warm = Date.now() + 2000, end = warm + S * 1000;
  await Promise.all(Array.from({ length: clients }, async () => {
    while (Date.now() < end) {
      const t0 = Date.now();
      const r = await fetch(`${CORE}/api/v1/records/incident${q ? '?' + q : ''}`, { headers: { Authorization: 'Bearer ' + tok } });
      const b = await r.json(); const t1 = Date.now();
      if (t0 >= warm) { ms.push(t1 - t0); const k = r.status + ':' + b.total_state; st[k] = (st[k] || 0) + 1; }
      const w = period - (t1 - t0); if (w > 0) await sleep(w);
    }
  }));
  ms.sort((a, b) => a - b); const p = (x) => ms[Math.max(0, Math.ceil(x * ms.length) - 1)];
  return `n=${ms.length} p50=${p(.5)} p95=${p(.95)} max=${ms.at(-1)} ${JSON.stringify(st)}`;
}
const alice = await token('alice@tenant-a.test', 'dev-only-alice');
const admin = await token('admin@tenant-a.test', 'dev-only-admin-a');
for (let i = 1; i <= R; i++) for (const [who, tok, q] of [['Alice', alice, AND], ['admin', admin, AND], ['admin', admin, ''], ['Alice', alice, '']])
  console.log(`rep ${i} ${who.padEnd(5)} ${(q ? 'AND' : '(none)').padEnd(6)} ${await cell(tok, q)}`);
