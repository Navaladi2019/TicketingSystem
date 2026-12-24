// S70 acceptance kit (TICK-1538): helpers. A support address is <slug>.portal.localhost; the kit calls the
// proxy on 127.0.0.1 and names the address in Host, so no machine needs to resolve *.localhost. Cookies are
// kept by hand, one jar per person, so run with --disable-cookies.
const crypto = require('crypto');

module.exports = ({ test, expect, bru, req, res }) => {
  const K = {
    v: (name) => bru.getVar(name) || bru.getEnvVar(name),
    url: (s) => bru.interpolate(s),
    host: (t) => `${K.v('slug_' + t)}.${K.v('portal_domain')}`,
    origin: (t) => `http://${K.host(t)}:${K.v('portal_port')}`,
    key: (name) => `s70-${name}-${Date.now()}`,
    body() {
      const b = res.getBody();
      return typeof b === 'string' ? b : JSON.stringify(b);
    },
    // The request goes to tenant t's support address as person who, with that person's cookies.
    visit(t, who) {
      req.setHeader('Host', `${K.host(t)}:${K.v('portal_port')}`);
      req.setHeader('Origin', K.origin(t));
      const jar = bru.getVar('jar_' + who) || {};
      const cookie = Object.entries(jar).map(([n, v]) => `${n}=${v}`).join('; ');
      if (cookie) req.setHeader('Cookie', cookie);
    },
    // Keeps the cookies of the answer in who's jar.
    keep(who) {
      const jar = { ...(bru.getVar('jar_' + who) || {}) };
      for (const line of [].concat(res.getHeader('set-cookie') || [])) {
        const [pair] = line.split(';');
        const i = pair.indexOf('=');
        jar[pair.slice(0, i)] = pair.slice(i + 1);
      }
      bru.setVar('jar_' + who, jar);
    },
    async send(opts) {
      try {
        return await bru.sendRequest(opts);
      } catch (e) {
        if (e && e.response) return e.response;
        throw e;
      }
    },
    // A password-grant form. The operator's realm also asks for the one-time code (RFC 6238, SHA-1, 30 s) of
    // operator_totp_secret, used as its raw bytes, as Keycloak stores it.
    passwordForm(userVar, passwordVar, client, operator) {
      const form = { grant_type: 'password', client_id: client, scope: 'openid', username: K.v(userVar), password: K.v(passwordVar) };
      if (operator) {
        const counter = Buffer.alloc(8);
        counter.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)));
        const h = crypto.createHmac('sha1', K.v('operator_totp_secret')).update(counter).digest();
        form.totp = String((h.readUInt32BE(h[h.length - 1] & 15) & 0x7fffffff) % 1000000).padStart(6, '0');
      }
      return new URLSearchParams(form).toString();
    },
    // The bot puzzle, solved as the page solves it.
    async puzzle(t) {
      const r = await K.send({ url: K.url('{{portal_url}}/portal/puzzle'), method: 'GET', headers: { Host: `${K.host(t)}:${K.v('portal_port')}` } });
      if (r.status !== 200) throw new Error('puzzle: HTTP ' + r.status);
      const { puzzle, bits } = r.data;
      for (let n = 0; ; n++) {
        const solution = n.toString(36);
        const sum = crypto.createHash('sha256').update(`${puzzle}:${solution}`).digest();
        let zero = 0;
        for (const byte of sum) {
          zero += byte === 0 ? 8 : Math.clz32(byte) - 24;
          if (byte !== 0) break;
        }
        if (zero >= bits) return { puzzle, solution };
      }
    },
    async inbox(address) {
      const r = await K.send({ url: K.url('{{mail_url}}/messages'), method: 'GET' });
      return r.data.filter((m) => m.to.includes(address));
    },
    async mails(address) {
      return (await K.inbox(address)).length;
    },
    // The code in the first mail to address after the `before` it had; the catcher lists the newest first.
    async code(address, before) {
      for (let i = 0; i < 30; i++) {
        const mails = await K.inbox(address);
        if (mails.length > before) return /:\r?\n\r?\n(\S+)\r?\n/.exec(mails[0].body)[1];
        await new Promise((r) => setTimeout(r, 500));
      }
      throw new Error('no mail to ' + address);
    },
    // Outside access on, for incident: what Pat may read and write.
    settings() {
      return {
        enabled: true,
        methods: { email: true, oidc: false, guest: false },
        registration: 'invite_only',
        types: { incident: { read: ['short_description', 'description', 'state', 'requester'], write: ['short_description', 'description'] } },
        support: { name: 'Support', contact: 'help@tenant.example' },
      };
    },
    // No answer to an outside user names a member of staff or carries priority, which every incident has and
    // settings() does not open.
    noStaff() {
      test('no hidden field in the answer', () => expect(K.body()).to.not.include('"priority"'));
      test('no staff name or id in the answer', () => {
        const text = K.body();
        for (const needle of [bru.getVar('staff_id'), bru.getVar('staff_label'), 'admin@tenant-a.test']) {
          if (needle && needle !== 'Support') expect(text).to.not.include(needle);
        }
      });
    },
  };
  return K;
};
