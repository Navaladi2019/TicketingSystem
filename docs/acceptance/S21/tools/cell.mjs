// TICK-1306: one S21.19 cell in a focused loop, to split its client p95 into
// nava-core's phases without a full kit run. Needs a running, seeded S21
// stack (run-kit.sh steps 1-3) and a CPU slot.
//
//   node cell.mjs [--who alice|admin] [--query <filter>] [--clients 8]
//                 [--rate 40] [--seconds 30] [--label <text>]
//
// Defaults are the red cell: Alice, filter[priority][gte]=2&
// filter[due_at][lt]=2026-01-01T12:00:00Z, 8 clients paced to 40 requests a
// second together (as S21.19), 2 s of warm-up. Prints the client p50/p95/max
// and, from two /metrics scrapes that bracket the measured window, every
// phase of nava_records_list_data_filter_seconds (request, page, count and
// the edge phases serve, auth, write, acquire). serve - request is the time
// nava-core spends outside the list handler; client - serve is the network,
// PgBouncer's accept and the client.
//
// Only the dev-only seed users of docs/acceptance/guide/bruno/environments/local.bru.
import { spawnSync } from 'node:child_process';
import { performance } from 'node:perf_hooks';
import { parseScrapes, quantile } from './kit.mjs';

const arg = (name, def) => {
  const i = process.argv.indexOf('--' + name);
  return i > 0 ? process.argv[i + 1] : def;
};
const who = arg('who', 'alice');
const query = arg('query', 'filter[priority][gte]=2&filter[due_at][lt]=2026-01-01T12:00:00Z');
const clients = Number(arg('clients', 8)), rate = Number(arg('rate', 40)), seconds = Number(arg('seconds', 30));
const label = arg('label', '');
const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT || 18080}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const users = { alice: ['alice@tenant-a.test', 'dev-only-alice'], admin: ['admin@tenant-a.test', 'dev-only-admin-a'] };

async function token([username, password]) {
  const r = await fetch(`${KC}/realms/nava/protocol/openid-connect/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ grant_type: 'password', client_id: 'nava-test', scope: 'openid', username, password }),
  });
  if (r.status !== 200) throw new Error(`sign-in ${username}: HTTP ${r.status}`);
  return (await r.json()).access_token;
}

// scrape is one metrics-scrapes.txt block of nava-core's histogram, read
// inside the container (the admin listener is not published).
function scrape() {
  const r = spawnSync('docker', ['compose', 'exec', '-T', 'nava-core', 'wget', '-qO-', 'http://127.0.0.1:9090/metrics'], { encoding: 'utf8' });
  if (r.status !== 0) throw new Error('scrape: ' + (r.stderr || r.status));
  const ts = new Date().toISOString();
  return r.stdout.split('\n').filter((l) => /^nava_records_list_(no_)?data_filter_seconds_bucket/.test(l)).map((l) => `${ts} ${l}`).join('\n');
}

const tok = await token(users[who]);
const url = `${CORE}/api/v1/records/incident?${query}`;
const period = (clients * 1000) / rate;
const ms = [], statuses = {};
const warm = Date.now() + 2000, end = warm + seconds * 1000;
let before = null;
setTimeout(() => { before = scrape(); }, 2000 - 200);
const client = async () => {
  while (Date.now() < end) {
    const t0 = performance.now(), w0 = Date.now();
    const r = await fetch(url, { headers: { Authorization: 'Bearer ' + tok } });
    await r.arrayBuffer(); // the body, not parsed: no client JSON cost
    const d = performance.now() - t0;
    if (w0 >= warm) {
      ms.push(d);
      statuses[r.status] = (statuses[r.status] || 0) + 1;
    }
    const wait = period - d;
    if (wait > 0) await new Promise((res) => setTimeout(res, wait));
  }
};
await Promise.all(Array.from({ length: clients }, client));
const after = scrape();
ms.sort((a, b) => a - b);
const q = (p) => Math.round(ms[Math.max(0, Math.ceil(p * ms.length) - 1)]);
// A query with no filter is timed into the no-filter histogram (TICK-1310).
const scrapes = parseScrapes((before || '') + '\n' + after, query.includes('filter[') ? 'data_filter' : 'no_data_filter');
const out = [`cell ${label ? label + ' ' : ''}${who} ${query}: ${clients} clients, ${rate}/s, ${seconds} s, n ${ms.length} ${JSON.stringify(statuses)}`,
  `client p50 ${q(0.5)} p95 ${q(0.95)} max ${Math.round(ms[ms.length - 1])} ms`];
if (scrapes.length === 2) {
  for (const phase of ['request', 'page', 'count', 'serve', 'auth', 'write', 'acquire', 'count_acquire', 'count_serial']) {
    const b0 = scrapes[0].buckets[phase] || new Map(), b1 = scrapes[1].buckets[phase];
    if (!b1) { out.push(`server ${phase} n/a`); continue; }
    const d = new Map([...b1.entries()].map(([le, n]) => [le, n - (b0.get(le) || 0)]));
    const n = d.get('+Inf') || 0;
    out.push(`server ${phase} p50 ${quantile(0.5, d)} p95 ${quantile(0.95, d)} ms (n ${n})`);
  }
} else out.push('server phases: n/a (scrape missing)');
console.log(out.join('\n'));
