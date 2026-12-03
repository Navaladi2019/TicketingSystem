import { test } from "node:test";
import assert from "node:assert/strict";
import { mkdtempSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { spawnSync } from "node:child_process";

function check(files: Record<string, string>) {
  const dir = mkdtempSync(join(tmpdir(), "chunks-"));
  for (const [n, c] of Object.entries(files)) writeFileSync(join(dir, n), c);
  return spawnSync(process.execPath, ["scripts/check-chunks.mjs", dir], { encoding: "utf8" });
}

test("CI-E13 passes for one chunk without dynamic import", () => {
  assert.equal(check({ "nava-records.1.js": "customElements.define('a',class{});" }).status, 0);
});
test("CI-E13 fails for a second chunk", () => {
  const r = check({ "nava-records.1.js": "1", "chunk-ABC.js": "2" });
  assert.equal(r.status, 1);
  assert.match(r.stderr, /exactly one CDN chunk, found 2/);
});
test("CI-E13 fails for a dynamic import()", () => {
  const r = check({ "nava-records.1.js": "const m = await import(u);" });
  assert.equal(r.status, 1);
  assert.match(r.stderr, /dynamic import\(\)/);
});
test("CI-E13 fails for zero files", () => {
  assert.equal(check({}).status, 1);
});
