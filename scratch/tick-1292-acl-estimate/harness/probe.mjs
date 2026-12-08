// TICK-1291 harness, reused by TICK-1292: N sequential AND-cell requests as Alice and as admin; client ms.
const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT}`;
const Q = process.env.Q || 'filter[priority][gte]=2&filter[due_at][lt]=2026-01-01T12:00:00Z';
const N = Number(process.argv[2] || 50);
async function token(u, p) {
  const r = await fetch(`${KC}/realms/nava/protocol/openid-connect/token`, { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: new URLSearchParams({ grant_type: 'password', client_id: 'nava-web', scope: 'openid', username: u, password: p }) });
  return (await r.json()).access_token;
}
const pct = (a, p) => { const s = [...a].sort((x, y) => x - y); return s[Math.min(s.length - 1, Math.ceil(p * s.length) - 1)]; };
for (const [who, u, p] of [['Alice', 'alice@tenant-a.test', 'dev-only-alice'], ['admin', 'admin@tenant-a.test', 'dev-only-admin-a']]) {
  const tok = await token(u, p); const ms = []; let last;
  for (let i = 0; i < N; i++) {
    const t = performance.now();
    const r = await fetch(`${CORE}/api/v1/records/incident?${Q}`, { headers: { Authorization: 'Bearer ' + tok } });
    last = await r.json(); ms.push(performance.now() - t);
    if (r.status !== 200) { console.log(who, 'HTTP', r.status, JSON.stringify(last)); break; }
  }
  console.log(`${who} n=${ms.length} p50=${pct(ms, .5).toFixed(0)} p95=${pct(ms, .95).toFixed(0)} max=${Math.max(...ms).toFixed(0)} ms items=${last.items?.length} total=${last.total} state=${last.total_state}`);
}
