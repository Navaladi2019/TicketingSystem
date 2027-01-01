// S88 acceptance kit (TICK-1971): the account of a program, check 6.
//
//   node kit.mjs add <username> <password>     prints the user's Keycloak id
//   node kit.mjs remove <Keycloak id>
//
// `add` creates a user in tenant A's organization and its group admins. The kit then marks its synced
// row as a program's (s88.sh). No real program account can be registered since ADR-007-A3.
// Dev-only credentials of the local stack.
const KC = `http://127.0.0.1:${process.env.KEYCLOAK_PORT || 18081}`
const A = '00000000-0000-4000-8000-0000000000a1'

async function admin() {
  const r = await fetch(`${KC}/realms/master/protocol/openid-connect/token`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/x-www-form-urlencoded' },
    body: new URLSearchParams({
      grant_type: 'password', client_id: 'admin-cli',
      username: process.env.KEYCLOAK_ADMIN || 'admin', password: process.env.KEYCLOAK_ADMIN_PASSWORD || 'dev-only-admin',
    }),
  })
  if (r.status !== 200) throw new Error(`Keycloak admin sign-in: HTTP ${r.status}`)
  const { access_token: tok } = await r.json()
  return async (want, method, path, body) => {
    const res = await fetch(`${KC}/admin/realms/nava${path}`, {
      method, headers: { Authorization: `Bearer ${tok}`, 'Content-Type': 'application/json' },
      body: body === undefined ? undefined : JSON.stringify(body),
    })
    const text = await res.text()
    if (!want.includes(res.status)) throw new Error(`${method} ${path}: HTTP ${res.status} ${text.slice(0, 200)}`)
    return text ? JSON.parse(text) : null
  }
}

const [mode, ...args] = process.argv.slice(2)
if (mode === 'add' && args.length === 2) {
  const [username, password] = args
  const kc = await admin()
  await kc([201], 'POST', '/users', {
    username, email: username, emailVerified: true, firstName: 'Program', lastName: 'Kit', enabled: true,
    credentials: [{ type: 'password', value: password, temporary: false }],
  })
  const [user] = await kc([200], 'GET', `/users?username=${encodeURIComponent(username)}&exact=true`)
  await kc([201, 204], 'POST', `/organizations/${A}/members`, user.id)
  const group = await kc([200], 'GET', `/group-by-path/t/${A}/admins`)
  await kc([204], 'PUT', `/users/${user.id}/groups/${group.id}`)
  console.log(user.id)
} else if (mode === 'remove' && args.length === 1) {
  await (await admin())([204, 404], 'DELETE', `/users/${args[0]}`)
} else {
  console.error('usage: node kit.mjs add <username> <password> | remove <Keycloak id>')
  process.exit(2)
}
