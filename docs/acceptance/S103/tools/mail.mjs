// Reads the mail catcher for the S103 kit (scripts/acceptance/s103.sh).
//   node mail.mjs now <url>
//       prints the catcher's clock: emails carry its time, not this machine's.
//   node mail.mjs wait <url> <FIRING|RESOLVED> <alert> <since> <seconds>
//       waits until both people got that email, sent after <since>. Prints one
//       line per person and exits 1 when one is missing or its text is not
//       complete.
//   node mail.mjs fired <url> <since>
//       prints the alerts emailed as firing after <since>, sorted.
//   node mail.mjs mentions <url> <text>...
//       prints how many emails hold any of the texts.
const PEOPLE = ['alerts-1@nava.test', 'alerts-2@nava.test'];
const RUNBOOK = 'docs/operator/temporal-outage.md';

const [mode, url, ...args] = process.argv.slice(2);

async function get() {
  const res = await fetch(`${url}/messages`);
  if (!res.ok) throw new Error(`mail catcher: ${res.status}`);
  return { now: new Date(res.headers.get('date')), mails: await res.json() };
}

// The body is multipart, its parts quoted-printable; every text looked for is ASCII.
const text = (mail) =>
  mail.body
    .replace(/=\r?\n/g, '')
    .replace(/=([0-9A-F]{2})/g, (_, hex) => String.fromCharCode(parseInt(hex, 16)));

// Alertmanager's subject: "[FIRING:1] <alertname> <environment> <pod> (critical)".
const parse = (mail) => /^\[(FIRING|RESOLVED)[^\]]*\] (\S+)/.exec(mail.subject)?.slice(1) ?? [];
const after = (mail, since) => new Date(mail.at) >= new Date(since);

if (mode === 'now') {
  console.log((await get()).now.toISOString());
} else if (mode === 'fired') {
  const { mails } = await get();
  const names = mails.filter((m) => after(m, args[0]) && parse(m)[0] === 'FIRING').map((m) => parse(m)[1]);
  console.log([...new Set(names)].sort().join(' '));
} else if (mode === 'mentions') {
  const { mails } = await get();
  console.log(mails.filter((m) => args.some((a) => text(m).includes(a) || m.subject.includes(a))).length);
} else if (mode === 'wait') {
  const [state, alert, since, seconds] = args;
  const found = new Map();
  for (;;) {
    const { now, mails } = await get();
    // Newest first, so the first email of the period ends up in the map.
    for (const m of mails) {
      const [s, a] = parse(m);
      if (s === state && a === alert && after(m, since) && PEOPLE.includes(m.to)) found.set(m.to, m);
    }
    if (found.size === PEOPLE.length || now - new Date(since) > seconds * 1000) break;
    await new Promise((r) => setTimeout(r, 5000));
  }
  let ok = true;
  for (const person of PEOPLE) {
    const m = found.get(person);
    if (!m) {
      ok = false;
      console.log(`${person}: no ${state} email within ${seconds} s`);
      continue;
    }
    const took = Math.round((new Date(m.at) - new Date(since)) / 1000);
    const missing = [/environment\s*=\s*dev\b/, /pod\s*=\s*pod1\b/, new RegExp(RUNBOOK.replaceAll('.', '\\.'))].filter(
      (want) => !want.test(text(m)),
    );
    if (missing.length || took > seconds) ok = false;
    console.log(`${person}: "${m.subject}" after ${took} s${missing.length ? `, without ${missing.join(' ')}` : ''}`);
  }
  process.exitCode = ok ? 0 : 1;
} else {
  console.error('usage: mail.mjs now|wait|fired|mentions <url> ...');
  process.exitCode = 2;
}
