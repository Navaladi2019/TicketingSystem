// S21 acceptance (TICK-749): the API steps run-kit.sh needs before the seed.
//
//   node kit.mjs setup <evidence-dir>
//     As admin@tenant-a, on a fresh stack (incident at version 1):
//       1. publishes the next incident version with one new optional property,
//          `due_at` (string, format date-time), not flagged, and with every
//          seed-template flag removed (`priority` since TICK-752): Compatible;
//       2. publishes tenant A's incident ACL with its rules unchanged and one
//          mask: `description` is read and written by the admins group only,
//          so it is a masked field for Alice (criterion 3).
//       3. as bob@tenant-b, creates tenant B's 50 incidents (priority 1)
//          through the API.
//     seed.sql then writes the 400k incidents at that version. Writes
//     <evidence-dir>/setup.json (requests and answers, no credentials).
//
//   node kit.mjs report <evidence-dir>
//     After the Bruno folder and evidence.mjs: the scripted half of the
//     ADR-006-A2 checks (A2-8 (7)), the same rules the .bru tests apply, so a
//     run by hand and run-kit.sh agree. Re-checks the total contract (A2-1) on
//     every list body the evidence recorded (S21.12 to S21.18), that short
//     results answer exact (A2-4), and from S21.19's results: every cell's
//     p95, total_state counts and share of unknown, with the no-filter
//     controls. The >= 40% ACL cell (Alice, filter[priority]=3) must answer
//     only 200s with every total_state capped or unknown; its p95 is
//     recorded, not asserted (the 350 ms target moved to S21c, TICK-1159,
//     owner-approved 2026-11-26). Writes
//     <evidence-dir>/p95.txt and exits 1 when a check fails.
//     ADR-006-A4 A4-5: next to each cell's client p95 it writes one line,
//     "server <phase> p50/p95 (ms, bucket-interpolated): ..." for page, count,
//     request and the edge phases serve, auth, write and acquire (TICK-1306),
//     from the delta of nava_records_list_data_filter_seconds_bucket
//     between the scrapes of <evidence-dir>/metrics-scrapes.txt that bracket the
//     cell (run-kit.sh scrapes nava-core's /metrics every second while the Bruno
//     folder runs, the way it samples visibility.txt). A missing scrape prints
//     "server phases: n/a"; it never fails the report or changes its validity.
//
// Ports come from the same variables as the compose file and api-test.sh.
// Only the dev-only seed users of docs/acceptance/guide/bruno/environments/local.bru.
import { existsSync, readFileSync, writeFileSync } from 'node:fs';
import { join } from 'node:path';
import { pathToFileURL } from 'node:url';
import { randomUUID } from 'node:crypto';

const [mode, dir] = process.argv.slice(2);
const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT || 18080}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;

async function token(username, password) {
  const r = await fetch(`${KC}/realms/nava/protocol/openid-connect/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ grant_type: 'password', client_id: 'nava-test', scope: 'openid', username, password }),
  });
  if (r.status !== 200) throw new Error(`sign-in ${username}: HTTP ${r.status}`);
  return (await r.json()).access_token;
}

const log = [];
async function call(tok, method, path, body, headers = {}) {
  const h = { Authorization: 'Bearer ' + tok, ...headers };
  if (body !== undefined) h['Content-Type'] = 'application/json';
  if (method !== 'GET') h['Idempotency-Key'] = 's21-setup-' + randomUUID();
  const r = await fetch(CORE + path, { method, headers: h, body: body === undefined ? undefined : JSON.stringify(body) });
  const text = await r.text();
  let json = null;
  try { json = JSON.parse(text); } catch { /* not JSON */ }
  const { Authorization, ...shown } = h;
  log.push({ request: { method, path, headers: shown, body: body ?? null }, response: { status: r.status, etag: r.headers.get('etag'), body: json ?? text } });
  return { status: r.status, json, etag: r.headers.get('etag') };
}

function must(cond, msg) {
  if (!cond) {
    writeFileSync(join(dir, 'setup.json'), JSON.stringify(log, null, 2) + '\n');
    throw new Error('s21 setup: ' + msg);
  }
}

async function setup() {
  const tok = await token('admin@tenant-a.test', 'dev-only-admin-a');
  const cur = await call(tok, 'GET', '/api/v1/entity-types/incident');
  must(cur.status === 200, `read incident: HTTP ${cur.status}`);
  const schema = cur.json.schema;
  must(!schema.properties.due_at, 'incident already has due_at: the kit needs a fresh stack');
  schema.properties.due_at = { type: 'string', format: 'date-time', title: 'Due at' };
  // Since S22 (TICK-752) the seed template flags `priority`. seed.sql writes
  // with session_replication_role = replica, which skips the field-index
  // trigger, so a field flagged before the seed would miss 400k side rows.
  // This publish drops every flag (an S22 removal, over 0 records), and
  // run-kit.sh waits until the removal has deleted the registry rows. S21.4
  // then still sees no flag, and S21.8 flags priority and due_at as before.
  const unflagged = [];
  for (const [k, p] of Object.entries(schema.properties)) {
    if (p['x-nava-filterable']) { delete p['x-nava-filterable']; unflagged.push(k); }
  }
  const pub = await call(tok, 'POST', '/api/v1/entity-types/incident/versions',
    { definition: { schema, fixed_columns: cur.json.fixed_columns, states: cur.json.states } });
  must(pub.status === 201 && pub.json.compat === 'compatible', `publish due_at${unflagged.length ? ' and unflag ' + unflagged.join(',') : ''}: HTTP ${pub.status}`);

  const me = await call(tok, 'GET', '/api/v1/me');
  const admins = me.json.group_paths.find((g) => g.path === '/admins');
  must(admins, 'admin@tenant-a is not in /admins (run tools/seed.sh)');
  const pol = await call(tok, 'GET', '/api/v1/entity-types/incident/access');
  must(pol.status === 200, `read access policy: HTTP ${pol.status}`);
  const mask = { field: 'description', read: { groups: [admins.id] }, write: { groups: [admins.id] } };
  const put = await call(tok, 'PUT', '/api/v1/entity-types/incident/access',
    { rules: pol.json.rules, masks: [mask] }, { 'If-Match': pol.etag });
  must(put.status === 200, `publish mask: HTTP ${put.status}`);
  // Tenant B: 50 incidents, all priority 1, through the API (its priority is
  // flagged by the seed template since TICK-752, so they must be indexed).
  const bob = await token('bob@tenant-b.test', 'dev-only-bob');
  for (let n = 1; n <= 50; n++) {
    const r = await call(bob, 'POST', '/api/v1/records/incident', { data: { short_description: `S21 tenant B ${n}`, priority: 1 } });
    must(r.status === 201, `tenant B incident ${n}: HTTP ${r.status}`);
  }
  writeFileSync(join(dir, 'setup.json'), JSON.stringify(log, null, 2) + '\n');
  console.log(`s21 setup: incident version ${pub.json.version} has due_at; ACL version ${put.json.version} masks description (admins only)`);
}

// The total contract of a list body (ADR-006-A2 A2-1), as lib/s21.js T.contract.
export function contract(b) {
  if (!b || typeof b !== 'object') return 'no body';
  const s = b.total_state;
  if (!['exact', 'capped', 'unknown'].includes(s)) return `total_state ${JSON.stringify(s)}`;
  if (!('total' in b)) return 'no total';
  if (s === 'unknown' && b.total !== null) return `unknown with total ${JSON.stringify(b.total)}`;
  if (s === 'exact' && !(Number.isInteger(b.total) && b.total >= 0 && b.total <= 1000)) return `exact with total ${JSON.stringify(b.total)}`;
  if (s === 'capped' && b.total !== 1000) return `capped with total ${JSON.stringify(b.total)}`;
  if ((b.total_capped === true) !== (s === 'capped')) return `total_capped ${JSON.stringify(b.total_capped)} with ${s}`;
  return null;
}

// The cells of S21.19, read back from its test names (lib/s21.js T.cell via
// collection.py): "<who> <filter> (<band>): only 200s, <n> requests, p50 <a>
// p95 <b> max <c> ms, from <iso>" and "<who> <filter>: every 200 meets the
// total contract; total_state {...}, unknown <x>%".
export function cells(tests) {
  const out = new Map();
  for (const t of tests) {
    let m = /^(\S+) (\S+) \((.*)\): only 200s, (\d+) requests, p50 (\S+) p95 (\S+) max (\S+) ms, from (\S+)$/.exec(t.test);
    if (m) {
      const c = out.get(m[1] + ' ' + m[2]) || {};
      out.set(m[1] + ' ' + m[2], Object.assign(c, { who: m[1], filter: m[2], band: m[3], n: +m[4], p50: +m[5], p95: +m[6], max: +m[7], started_at: m[8], ok200: t.status === 'pass' }));
      continue;
    }
    m = /^(\S+) (\S+): every 200 meets the total contract; total_state (\{.*\}), unknown (\S+)%$/.exec(t.test);
    if (m) {
      const c = out.get(m[1] + ' ' + m[2]) || {};
      out.set(m[1] + ' ' + m[2], Object.assign(c, { states: JSON.parse(m[3]), unknown_share: m[4] === 'null' ? null : +m[4], contract: t.status === 'pass' }));
    }
  }
  return [...out.values()];
}

// The mid-run host check (TICK-1099): run-kit.sh appends
// "<iso>|<test containers>|<toolchain processes>|<other CPU %>|<top three>" to
// host-during.txt about every 10 s while the Bruno folder runs. The window is
// S21.19's cells, from 30 s before the first starts to the end of the last
// (each runs `seconds`). The run is flagged if a sample in the window shows a
// test container or a Go toolchain process; if other stacks' CPU (summed
// container CPU %, 100 = one core, outside this project) has a median above
// OTHER_CPU_MEDIAN or any sample above OTHER_CPU_MAX; if a sample has no CPU
// figure; if no sample falls in the 30 s before the first cell; or if the
// file is missing.
// The thresholds: idle, the other stacks on the reference host (nava-s24, an
// acceptance stack nobody used, plus multica) summed 21-25% with one 60% spike
// in five 2 s samples; right after run 8 (void under the old rule), with nava-s24 in use, the
// same containers summed about 50-60%. A median over 50% is a stack in use;
// one sample over 150% (1.5 cores) is a burst no median hides.
export const OTHER_CPU_MEDIAN = 50;
export const OTHER_CPU_MAX = 150;
// This stack's own Postgres CPU over the window (ADR-006-A6 A6-7, C6): the
// sixth host-during.txt field, 100 = one core. Recorded, never judged: the
// cells cause it. Older files have no such field and print nothing.
function ownPostgres(samples) {
  const v = samples.map((f) => (f[5] || '').trim()).filter((x) => /^\d+(\.\d+)?$/.test(x)).map(Number).sort((a, b) => a - b);
  if (!v.length) return '';
  const median = v.length % 2 ? v[(v.length - 1) / 2] : (v[v.length / 2 - 1] + v[v.length / 2]) / 2;
  return `; this stack's Postgres CPU median ${median}%, max ${v[v.length - 1]}% (${v.length} samples)`;
}

export function hostDuring(text, cs, seconds) {
  const starts = cs.map((c) => Date.parse(c.started_at)).filter((t) => !Number.isNaN(t));
  if (!starts.length) return { text: 'no S21.19 cell times', flag: null };
  if (text === null) return { text: 'not sampled', flag: 'no host-during.txt' };
  const first = Math.min(...starts);
  const from = first - 30000;
  const to = Math.max(...starts) + seconds * 1000;
  const samples = text.split('\n').slice(1).map((l) => l.split('|'))
    .filter((f) => f.length >= 3 && Date.parse(f[0]) >= from && Date.parse(f[0]) <= to);
  const busy = samples.filter((f) => f[1].trim() || f[2].trim());
  const before = samples.filter((f) => Date.parse(f[0]) < first);
  const span = samples.length ? `${samples.length} samples ${samples[0][0]} to ${samples[samples.length - 1][0]}` : 'no samples';
  if (busy.length) {
    const b = busy[0];
    return { text: `busy (${busy.length} of ${span}; first at ${b[0]}: ${(b[1].trim() + ' ' + b[2].trim()).trim()})`, flag: `host busy during S21.19 at ${b[0]} (host-during.txt)` };
  }
  if (!before.length) return { text: `no sample in the 30 s before S21.19 (${span})`, flag: 'no host check right before S21.19 (host-during.txt)' };
  const cpu = samples.map((f) => (f.length >= 4 && /^\d+(\.\d+)?$/.test(f[3].trim()) ? Number(f[3]) : null));
  const missing = samples.filter((f, i) => cpu[i] === null);
  if (missing.length) return { text: `other stacks' CPU not sampled at ${missing[0][0]} (${span})`, flag: `other stacks' CPU not sampled during S21.19 (host-during.txt)` };
  const sorted = [...cpu].sort((a, b) => a - b);
  const median = sorted.length % 2 ? sorted[(sorted.length - 1) / 2] : (sorted[sorted.length / 2 - 1] + sorted[sorted.length / 2]) / 2;
  const maxAt = cpu.indexOf(sorted[sorted.length - 1]);
  const max = cpu[maxAt];
  const top = (samples[maxAt][4] || '').trim();
  const load = `other stacks' CPU median ${median}%, max ${max}% at ${samples[maxAt][0]}${top ? ` (${top})` : ''}${ownPostgres(samples)}`;
  if (median > OTHER_CPU_MEDIAN) return { text: `busy (${load}; ${span})`, flag: `other stacks' CPU median ${median}% > ${OTHER_CPU_MEDIAN}% during S21.19 (host-during.txt)` };
  if (max > OTHER_CPU_MAX) return { text: `busy (${load}; ${span})`, flag: `other stacks' CPU ${max}% > ${OTHER_CPU_MAX}% at ${samples[maxAt][0]} during S21.19 (host-during.txt)` };
  return { text: `quiet (${load}; ${span})`, flag: null };
}

// ADR-006-A4 A4-5. metrics-scrapes.txt holds one line per bucket series per
// scrape: "<iso time> nava_records_list_data_filter_seconds_bucket{...,le="0.05",
// phase="page",...} <value>". Returns [{t, buckets: {phase: Map(le -> count)}}],
// the series summed over row_acl and every other label. metric picks the
// histogram: data_filter, or no_data_filter for the no-filter controls
// (TICK-1310, the same phases).
export function parseScrapes(text, metric = 'data_filter') {
  if (!/^[a-z_]+$/.test(metric)) throw new Error('parseScrapes: bad metric ' + metric);
  const re = new RegExp(`^(\\S+) nava_records_list_${metric}_seconds_bucket\\{(.*)\\} (\\S+)$`);
  const by = new Map();
  for (const line of text.split('\n')) {
    const m = re.exec(line.trim());
    if (!m) continue;
    const le = /(?:^|,)le="([^"]+)"/.exec(m[2]);
    const phase = /(?:^|,)phase="([^"]+)"/.exec(m[2]);
    if (!le || !phase) continue;
    const sc = by.get(m[1]) || { t: Date.parse(m[1]), buckets: {} };
    const b = sc.buckets[phase[1]] || (sc.buckets[phase[1]] = new Map());
    b.set(le[1], (b.get(le[1]) || 0) + Number(m[3]));
    by.set(m[1], sc);
  }
  return [...by.values()].filter((s) => Number.isFinite(s.t)).sort((a, b) => a.t - b.t);
}

// ADR-006-A6 A6-7. metrics-scrapes.txt also holds
// "<iso time> nava_records_list_count_path_total{path="leg"} <value>" per
// path per scrape. Returns [{t, paths: {leg, fallback, cancelled}}] in time
// order.
export function parseCountPaths(text) {
  const re = /^(\S+) nava_records_list_count_path_total\{(.*)\} (\S+)$/;
  const by = new Map();
  for (const line of text.split('\n')) {
    const m = re.exec(line.trim());
    if (!m) continue;
    const path = /(?:^|,)path="([^"]+)"/.exec(m[2]);
    if (!path) continue;
    const sc = by.get(m[1]) || { t: Date.parse(m[1]), paths: {} };
    sc.paths[path[1]] = (sc.paths[path[1]] || 0) + Number(m[3]);
    by.set(m[1], sc);
  }
  return [...by.values()].filter((s) => Number.isFinite(s.t)).sort((a, b) => a.t - b.t);
}

// countPathLine is the A6-7 line for a cell that ran from startMs to endMs:
// how many lists' counts ran on the leg, fell back to after the page, or were
// cancelled by a short first page, and the cancelled share R-A6-2 reads.
// Recorded only, never a check.
export function countPathLine(scrapes, startMs, endMs) {
  const before = [...scrapes].reverse().find((s) => s.t <= startMs);
  const after = scrapes.find((s) => s.t >= endMs);
  if (!before || !after) return 'count_path: n/a (no /metrics scrape brackets the cell, or no count pool)';
  const d = (p) => (after.paths[p] || 0) - (before.paths[p] || 0);
  const leg = d('leg'), fallback = d('fallback'), cancelled = d('cancelled');
  const n = leg + fallback + cancelled;
  const share = n ? ((100 * cancelled) / n).toFixed(1) : '0.0';
  return `count_path leg ${leg}, fallback ${fallback}, cancelled ${cancelled} of ${n} (cancelled share ${share}%)`;
}

// combinedShareLine is ADR-006-E8 E8-3's trigger for a cell that ran from
// startMs to endMs: count_serial (fallbacks) plus count_acquire
// observations above le="0.025" (leg acquires over 25 ms), as a share of the
// cell's counts. E8-2's leg-path budget holds while it stays at or below 1%.
// Recorded only, never a check.
export function combinedShareLine(scrapes, startMs, endMs) {
  const before = [...scrapes].reverse().find((s) => s.t <= startMs);
  const after = scrapes.find((s) => s.t >= endMs);
  if (!before || !after) return 'E8-3 combined share: n/a (no /metrics scrape brackets the cell)';
  const at = (sc, phase, le) => (sc.buckets[phase] && sc.buckets[phase].get(le)) || 0;
  const d = (phase, le) => at(after, phase, le) - at(before, phase, le);
  const counts = d('count', '+Inf'), serial = d('count_serial', '+Inf');
  const late = d('count_acquire', '+Inf') - d('count_acquire', '0.025');
  const share = counts ? ((100 * (serial + late)) / counts).toFixed(2) : '0.00';
  return `E8-3 combined share ${share}% (count_serial ${serial} + count_acquire > 25 ms ${late} of ${counts} counts; trigger > 1%)`;
}

// quantile is histogram_quantile over cumulative bucket counts: linear within
// the bucket the rank falls in; a rank in the +Inf bucket gives the last
// finite edge. Seconds in, milliseconds out; null with no observations.
export function quantile(q, cum) {
  const edges = [...cum.entries()].map(([le, n]) => [le === '+Inf' ? Infinity : Number(le), n]).sort((a, b) => a[0] - b[0]);
  const total = edges.length ? edges[edges.length - 1][1] : 0;
  if (!total) return null;
  const rank = q * total;
  let lo = 0, prev = 0;
  for (const [le, n] of edges) {
    if (n >= rank) {
      if (le === Infinity) return Math.round(lo * 1000);
      return Math.round((lo + (le - lo) * ((rank - prev) / Math.max(1, n - prev))) * 1000);
    }
    lo = le; prev = n;
  }
  return null;
}

// phaseLine is the A4-5 line for a cell that ran from startMs to endMs, or
// 'server phases: n/a' when no scrape brackets it.
export function phaseLine(scrapes, startMs, endMs) {
  const before = [...scrapes].reverse().find((s) => s.t <= startMs);
  const after = scrapes.find((s) => s.t >= endMs);
  if (!before || !after) return 'server phases: n/a (no /metrics scrape brackets the cell)';
  const parts = [];
  // serve, auth, write and acquire are nava-core's edge phases (TICK-1306):
  // serve - request is the time outside the list handler. count_acquire is
  // the count's own acquire and BEGIN when it ran beside the page, and
  // count_serial's n the lists whose count fell back to after the page
  // (TICK-1099 C6); acquire sums both pools' waits.
  const delta = (phase) => {
    const b0 = before.buckets[phase] || new Map(), b1 = after.buckets[phase];
    return b1 ? new Map([...b1.entries()].map(([le, n]) => [le, n - (b0.get(le) || 0)])) : null;
  };
  for (const phase of ['page', 'count', 'request', 'serve', 'auth', 'write', 'acquire', 'count_acquire']) {
    const d = delta(phase);
    if (!d) { parts.push(`${phase} n/a`); continue; }
    const p50 = quantile(0.5, d), p95 = quantile(0.95, d);
    parts.push(p50 === null ? `${phase} n/a (no observations)` : `${phase} ${p50}/${p95}`);
  }
  const serial = delta('count_serial');
  const counts = delta('count');
  parts.push(`count_serial n ${serial ? serial.get('+Inf') || 0 : 0} of ${counts ? counts.get('+Inf') || 0 : 0} counts`);
  return `server ${parts.join(', ')} (ms, bucket-interpolated: 25 ms buckets from 50 to 200 ms since TICK-1306, coarser elsewhere, read as a range)`;
}

function report() {
  const read = (n) => {
    const f = join(dir, n + '.json');
    return existsSync(f) ? JSON.parse(readFileSync(f, 'utf8')) : null;
  };
  const fail = [];
  const lines = [];
  // Every list body the evidence keeps, with the total each must show when
  // the result is shorter than the page (A2-4: no count, exact).
  const short = { 'S21-12': 10, 'S21-17': 0, 'S21-18': null };
  for (const n of ['S21-12', 'S21-13', 'S21-14', 'S21-15', 'S21-16', 'S21-17', 'S21-18']) {
    const e = read(n);
    if (!e) { fail.push(`${n}: no evidence`); continue; }
    const b = e.response && e.response.body;
    const bad = contract(b);
    if (bad) fail.push(`${n}: ${bad}`);
    const shortPage = Array.isArray(b && b.items) && !b.next_cursor;
    if (n in short || shortPage) {
      if (b.total_state !== 'exact') fail.push(`${n}: a short result answered ${b.total_state}, not exact`);
      if (short[n] !== null && short[n] !== undefined && b.total !== short[n]) fail.push(`${n}: total ${b.total}, want ${short[n]}`);
    }
    lines.push(`${n}: ${b && b.items ? b.items.length : '-'} items, total ${JSON.stringify(b && b.total)}, total_state ${b && b.total_state}${shortPage ? ' (short result)' : ''}`);
  }
  const sf = join(dir, 'metrics-scrapes.txt');
  const scrapeText = existsSync(sf) ? readFileSync(sf, 'utf8') : '';
  const scrapes = parseScrapes(scrapeText);
  // The no-filter controls are timed into their own histogram (TICK-1310).
  const noFilterScrapes = parseScrapes(scrapeText, 'no_data_filter');
  const countPaths = parseCountPaths(scrapeText);
  const cellSeconds = Number(process.env.S21_P95_SECONDS || 15);
  const p = read('S21-19');
  const cs = p ? cells(p.tests || []) : [];
  if (!cs.length) fail.push('S21-19: no cells in the evidence');
  lines.push('', 'S21.19 cells (client latency, 8 clients, ms):');
  lines.push('who    filter                                                          p50   p95   max     n  total_state                          unknown');
  for (const c of cs) {
    lines.push(`${c.who.padEnd(6)} ${c.filter.padEnd(63)} ${String(c.p50).padStart(4)}  ${String(c.p95).padStart(4)}  ${String(c.max).padStart(4)}  ${String(c.n).padStart(4)}  ${JSON.stringify(c.states || {}).padEnd(36)} ${c.unknown_share}%`);
    if (c.contract === false) fail.push(`S21.19 ${c.who} ${c.filter}: a 200 broke the total contract`);
    // A4-5: recorded only, never a check.
    const start = Date.parse(c.started_at);
    lines.push(`       ${phaseLine(c.filter === '(none)' ? noFilterScrapes : scrapes, start, start + cellSeconds * 1000)}`);
    // A6-7 and E8-3: a list with a data filter is the only kind with a side count.
    if (c.filter !== '(none)') {
      lines.push(`       ${countPathLine(countPaths, start, start + cellSeconds * 1000)}`);
      lines.push(`       ${combinedShareLine(scrapes, start, start + cellSeconds * 1000)}`);
    }
  }
  const acl = cs.find((c) => c.who === 'Alice' && c.filter === 'filter[priority]=3');
  const ctl = cs.find((c) => c.who === 'admin' && c.filter === '(none)');
  if (!acl) fail.push('S21.19: no >= 40% ACL cell');
  else {
    if (!acl.ok200) fail.push('>= 40% ACL cell: not only 200s');
    const other = Object.keys(acl.states || {}).filter((s) => s !== 'capped' && s !== 'unknown');
    if (other.length) fail.push(`>= 40% ACL cell: total_state ${other.join(', ')} (want capped or unknown)`);
    lines.push('', `>= 40% ACL cell (Alice filter[priority]=3): p95 ${acl.p95} ms (recorded, not asserted: S21c TICK-1159), unknown ${acl.unknown_share}% of ${acl.n}, total_state ${JSON.stringify(acl.states)}, from ${acl.started_at}`);
    // rfv_num's all-visible share at the cell: the last visibility.txt sample
    // taken before the cell started (run-kit.sh samples every 10 s).
    const vf = join(dir, 'visibility.txt');
    const at = Date.parse(acl.started_at);
    const vs = existsSync(vf) ? readFileSync(vf, 'utf8').split('\n').map((l) => l.split('|'))
      .filter((f) => f[1] === 'rfv_num' && Date.parse(f[0]) <= at) : [];
    const v = vs[vs.length - 1];
    if (v) lines.push(`rfv_num at ${v[0]}: relpages ${v[2]}, relallvisible ${v[3]} (${(100 * Number(v[3]) / Math.max(1, Number(v[2]))).toFixed(1)}% all-visible), last autovacuum ${v[5] || 'never'}, last autoanalyze ${v[6] || 'never'}`);
    else lines.push('rfv_num all-visible share at the cell: no visibility.txt sample (a hand run records it in verify.sql only)');
  }
  if (ctl) lines.push(`no-filter control (admin): p50 ${ctl.p50} p95 ${ctl.p95} ms (P3-36's idle host: 73 ms; 1.1x is 80 ms)`);
  const alc = cs.find((c) => c.who === 'Alice' && c.filter === '(none)');
  if (alc) lines.push(`no-filter control (Alice): p50 ${alc.p50} p95 ${alc.p95} ms`);
  // Run conditions: a quiet host at start, a quiet host from just before S21.19
  // to its end (TICK-1099), and both no-filter controls, admin's and Alice's,
  // <= 80 ms p95. Record, don't void (owner's rule, 2026-12-07): a condition
  // that fails is reported as a flagged line next to the numbers, and the run
  // counts on its cells. Until then a failed condition voided the run (runs
  // 1-10 and A4-1/A4-2 were judged that way and stay recorded as judged).
  const hf = join(dir, 'host-check.txt');
  const host = existsSync(hf) ? (/^host_at_start: (\S+)/m.exec(readFileSync(hf, 'utf8')) || [])[1] : undefined;
  const flags = [];
  if (host !== 'quiet') flags.push(host ? `host ${host} at start (host-check.txt)` : 'no host-check.txt');
  const df = join(dir, 'host-during.txt');
  const mid = hostDuring(existsSync(df) ? readFileSync(df, 'utf8') : null, cs, Number(process.env.S21_P95_SECONDS || 15));
  lines.push(`host during S21.19: ${mid.text}`);
  if (mid.flag) flags.push(mid.flag);
  if (!ctl) flags.push('admin no-filter control not measured');
  else if (!(ctl.p95 <= 80)) flags.push(`admin no-filter control p95 ${ctl.p95} ms > 80 ms`);
  if (!alc) flags.push('Alice no-filter control not measured');
  else if (!(alc.p95 <= 80)) flags.push(`Alice no-filter control p95 ${alc.p95} ms > 80 ms`);
  lines.push('', flags.length
    ? `run conditions: FLAGGED (${flags.join('; ')}); the run counts on its cells`
    : 'run conditions: clean (quiet host at start and during S21.19, both controls <= 80 ms)');
  lines.push('', fail.length ? 'kit report: FAIL\n  ' + fail.join('\n  ') : 'kit report: PASS');
  const text = lines.join('\n') + '\n';
  writeFileSync(join(dir, 'p95.txt'), text);
  process.stdout.write(text);
  if (fail.length) process.exit(1);
}

// Run only as a script: cell.mjs imports the helpers above (TICK-1306).
if (process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href) {
  if (mode === 'setup') await setup();
  else if (mode === 'report') report();
  else { console.error('usage: node kit.mjs setup|report <evidence-dir>'); process.exit(2); }
}
