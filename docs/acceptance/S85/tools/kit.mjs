// S85 kit (TICK-1668): lets admin@kit-a.test sign in with a password. The fixture
// (scripts/acceptance/embedding-tenants.sh) makes that admin with a company sign-in
// only, and the kit needs their token once, to switch the host app on.
//
//   node kit.mjs password <username> <password>
import process from 'node:process';

const [mode, username, password] = process.argv.slice(2);
if (mode !== 'password' || !password) {
  console.error('usage: node kit.mjs password <username> <password>');
  process.exit(2);
}
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`;
const ok = async (what, r) => {
  if (!r.ok) throw new Error(`${what}: HTTP ${r.status}`);
  return r;
};
const { access_token: token } = await (await ok('operator sign-in', await fetch(`${KC}/realms/master/protocol/openid-connect/token`, {
  method: 'POST',
  body: new URLSearchParams({
    grant_type: 'password', client_id: 'admin-cli',
    username: process.env.KEYCLOAK_ADMIN || 'admin', password: process.env.KEYCLOAK_ADMIN_PASSWORD || 'dev-only-admin',
  }),
}))).json();
const headers = { Authorization: `Bearer ${token}`, 'Content-Type': 'application/json' };
const users = await (await ok('find the user', await fetch(`${KC}/admin/realms/nava/users?exact=true&username=${encodeURIComponent(username)}`, { headers }))).json();
if (users.length !== 1) throw new Error(`${users.length} users are named ${username}`);
await ok('set the password', await fetch(`${KC}/admin/realms/nava/users/${users[0].id}/reset-password`, {
  method: 'PUT', headers, body: JSON.stringify({ type: 'password', value: password, temporary: false }),
}));
