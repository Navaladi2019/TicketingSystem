// Spike S1, server-rendering half (ADR-007-A2, story acceptance 5): Next.js, Nuxt and Angular SSR each import the built v2 module
// during a real server render and the HTML holds the elements. Needs `node setup.mjs` first; a missing build FAILS here, it never skips.
import { test } from "node:test";
import assert from "node:assert/strict";
import { spawn, spawnSync } from "node:child_process";
import { existsSync } from "node:fs";
import { createServer } from "node:net";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
const TAGS = ['<nava-my-requests base-url="https://api.test" entity="ticket"', '<nava-raise base-url="https://api.test" entity="ticket"'];

function freePort() {
  return new Promise((resolve, reject) => {
    const s = createServer();
    s.listen(0, "127.0.0.1", () => { const { port } = s.address(); s.close(() => resolve(port)); });
    s.on("error", reject);
  });
}
function mustExist(p) { assert.ok(existsSync(p), `${p} is missing: run \`node e2e/hosts/setup.mjs\` (a missing build is a failure, not a skip)`); }

/** Starts a server, waits for a 200 on `/`, returns its HTML, and stops exactly the child it started. */
async function serve(cmd, args, opts, port, heading) {
  const child = spawn(cmd, args, { ...opts, env: { ...process.env, PORT: String(port), HOST: "127.0.0.1", NITRO_PORT: String(port), NITRO_HOST: "127.0.0.1", NEXT_TELEMETRY_DISABLED: "1" }, stdio: ["ignore", "pipe", "pipe"], shell: false });
  let log = "";
  child.stdout.on("data", (d) => (log += d));
  child.stderr.on("data", (d) => (log += d));
  try {
    for (let i = 0; i < 60; i++) {
      if (child.exitCode !== null) break;
      try {
        const r = await fetch(`http://127.0.0.1:${port}/`);
        if (r.status === 200) {
          const html = await r.text();
          assert.ok(html.includes(heading), `the page did not render (${heading} missing)\n${log}`);
          return { html, log };
        }
        assert.fail(`GET / answered ${r.status}\n${log}`);
      } catch (e) {
        if (e.code === "ERR_ASSERTION") throw e;
        await new Promise((r) => setTimeout(r, 500));
      }
    }
    assert.fail(`server did not answer 200\n${log}`);
  } finally {
    child.kill();
  }
}

const noError = (log) => assert.doesNotMatch(log, /ReferenceError|TypeError|HTMLElement is not defined|customElements is not defined|document is not defined|Unhandled|Error:/i, "the server logged an error");

test("Angular SSR: renderApplication with the v2 module imported renders both elements", () => {
  const entry = join(here, "dist", "angular-ssr.mjs");
  mustExist(entry);
  const r = spawnSync(process.execPath, [entry], { encoding: "utf8" });
  assert.equal(r.status, 0, r.stderr);
  assert.ok(r.stdout.includes("Angular SSR host"));
  for (const t of TAGS) assert.ok(r.stdout.includes(t), `missing ${t}`);
  noError(r.stderr);
});

test("Next.js SSR: a server render of a client component that imports the v2 module", async () => {
  const dir = join(here, "ssr", "next");
  mustExist(join(dir, ".next", "BUILD_ID"));
  const bin = join(dir, "node_modules", "next", "dist", "bin", "next");
  mustExist(bin);
  const port = await freePort();
  const { html, log } = await serve(process.execPath, [bin, "start", "-p", String(port), "-H", "127.0.0.1"], { cwd: dir }, port, "Next SSR host");
  for (const t of TAGS) assert.ok(html.includes(t), `missing ${t}`);
  noError(log);
});

test("Nuxt SSR: a server render of a component that imports the v2 module", async () => {
  const dir = join(here, "ssr", "nuxt");
  const entry = join(dir, ".output", "server", "index.mjs");
  mustExist(entry);
  const port = await freePort();
  const { html, log } = await serve(process.execPath, [entry], { cwd: dir }, port, "Nuxt SSR host");
  for (const t of TAGS) assert.ok(html.includes(t), `missing ${t}`);
  noError(log);
});
