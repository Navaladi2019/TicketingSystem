// The development operator's one-time code (ADR-016 D12). Dev only: the secret
// is the one in deploy/compose/keycloak/import/realm-nava-operators.json, and
// the production realm file holds no user. Used as a module by the kits, or
// run as `node scripts/acceptance/operator-totp.mjs` to print the current code.
import { createHmac } from 'node:crypto';
import { fileURLToPath } from 'node:url';

export const OPERATOR_REALM = 'nava-operators';
export const OPERATOR_TOTP_SECRET = process.env.NAVA_DEV_OPERATOR_TOTP_SECRET || 'NavaDevOperatorTotp1';

// RFC 6238, HMAC-SHA1, 6 digits, 30 s. The secret is used as its raw bytes, as
// Keycloak stores it.
export function totp(secret = OPERATOR_TOTP_SECRET, at = Date.now()) {
  const msg = Buffer.alloc(8);
  msg.writeBigUInt64BE(BigInt(Math.floor(at / 30000)));
  const h = createHmac('sha1', Buffer.from(secret, 'utf8')).update(msg).digest();
  const o = h[h.length - 1] & 0x0f;
  const n = ((h[o] & 0x7f) << 24) | (h[o + 1] << 16) | (h[o + 2] << 8) | h[o + 3];
  return String(n % 1000000).padStart(6, '0');
}

// The operator sign-in form for nava-operator-cli at the operators' realm.
export function operatorForm(username = 'operator@nava.test', password = 'dev-only-operator') {
  return { grant_type: 'password', client_id: 'nava-operator-cli', scope: 'openid', username, password, totp: totp() };
}

if (process.argv[1] === fileURLToPath(import.meta.url)) process.stdout.write(totp());
