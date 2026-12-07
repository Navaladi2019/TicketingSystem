// TICK-1291 harness, reused by TICK-1292: S21.8 (flag priority and due_at) and wait for both backfills.
const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT}`;
import { randomUUID } from 'node:crypto';
async function token(u, p) {
  const r = await fetch(`${KC}/realms/nava/protocol/openid-connect/token`, { method: 'POST', headers: { 'Content-Type': 'application/x-www-form-urlencoded' }, body: new URLSearchParams({ grant_type: 'password', client_id: 'nava-web', scope: 'openid', username: u, password: p }) });
  if (r.status !== 200) throw new Error('token ' + r.status); return (await r.json()).access_token;
}
let tok = await token('admin@tenant-a.test', 'dev-only-admin-a');
const cur = await (await fetch(CORE + '/api/v1/entity-types/incident', { headers: { Authorization: 'Bearer ' + tok } })).json();
cur.schema.properties.priority['x-nava-filterable'] = true;
cur.schema.properties.due_at['x-nava-filterable'] = true;
const pub = await fetch(CORE + '/api/v1/entity-types/incident/versions', { method: 'POST', headers: { Authorization: 'Bearer ' + tok, 'Content-Type': 'application/json', 'Idempotency-Key': 't1291-' + randomUUID() }, body: JSON.stringify({ definition: { schema: cur.schema, fixed_columns: cur.fixed_columns, states: cur.states } }) });
console.log('flag publish', pub.status); if (pub.status !== 201) process.exit(1);
const t0 = Date.now();
for (;;) {
  if (Date.now() - t0 > 40 * 60e3) { console.error('backfill timeout'); process.exit(1); }
  tok = await token('admin@tenant-a.test', 'dev-only-admin-a');
  const st = [];
  for (const q of ['filter[priority]=1', 'filter[due_at][lt]=2026-01-01T12:00:00Z']) {
    const r = await fetch(CORE + '/api/v1/records/incident?limit=1&' + q, { headers: { Authorization: 'Bearer ' + tok } });
    const b = await r.json().catch(() => ({}));
    st.push(r.status === 200 ? 200 : `${r.status}:${b.index_progress}`);
  }
  console.log(new Date().toISOString(), st.join(' '));
  if (st.every((s) => s === 200)) break;
  await new Promise((r) => setTimeout(r, 15000));
}
console.log('backfill done in', Math.round((Date.now() - t0) / 1000), 's');
