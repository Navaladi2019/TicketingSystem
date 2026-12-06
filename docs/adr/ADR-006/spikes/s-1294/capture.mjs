// Design spike S-1294 (TICK-1295): one list request per cell through
// nava-core, one after another, while run.sh has PostgreSQL logging every
// statement. docs/adr/ADR-006/spikes/s-1294/replay capture then keeps each request's page and count
// SQL with their parameters, so the spike replays what the server runs.
//
//   node capture.mjs <cell>...     cells: admin_p1 alice_p1 admin_p3 alice_p3
//
// Ports as in docs/acceptance/S21/tools/kit.mjs; only the dev-only seed users
// of docs/acceptance/guide/bruno/environments/local.bru.
const CORE = `http://127.0.0.1:${process.env.NAVA_CORE_PORT || 18080}`;
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const USERS = {
  admin: ['admin@tenant-a.test', 'dev-only-admin-a'],
  alice: ['alice@tenant-a.test', 'dev-only-alice'],
};
const FILTERS = { p1: 'filter[priority]=1', p3: 'filter[priority]=3' };

async function token([username, password]) {
  const r = await fetch(`${KC}/realms/nava/protocol/openid-connect/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({ grant_type: 'password', client_id: 'nava-web', scope: 'openid', username, password }),
  });
  if (r.status !== 200) throw new Error(`sign-in ${username}: HTTP ${r.status}`);
  return (await r.json()).access_token;
}

const cells = process.argv.slice(2);
if (cells.length === 0) throw new Error('usage: node capture.mjs <cell>...');
const tokens = {};
for (const who of new Set(cells.map((c) => c.split('_')[0]))) tokens[who] = await token(USERS[who]);
for (const cell of cells) {
  const [who, f] = cell.split('_');
  if (!USERS[who] || !FILTERS[f]) throw new Error(`unknown cell ${cell}`);
  const r = await fetch(`${CORE}/api/v1/records/incident?${FILTERS[f]}`, { headers: { Authorization: 'Bearer ' + tokens[who] } });
  const body = await r.json();
  // The count runs only when the page is full (A2-4's shortcut): every cell must be.
  if (r.status !== 200 || !Array.isArray(body.items) || body.items.length < 50) {
    throw new Error(`${cell}: HTTP ${r.status}, ${body.items?.length} rows (a full page of 50 is needed for the count to run)`);
  }
  console.log(`${cell}: HTTP 200, ${body.items.length} rows, total ${body.total} (${body.total_state})`);
  await new Promise((res) => setTimeout(res, 300));
}
