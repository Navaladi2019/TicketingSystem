// The published package must not name a private package: not in a built .d.ts, not in its runtime dependencies.
// Runs after `npm run build` (needs dist/). An outside npm user can then install and type-check the widget.
import { test } from "node:test";
import assert from "node:assert/strict";
import { existsSync, readFileSync, readdirSync } from "node:fs";
import { join } from "node:path";

const root = new URL("../..", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1");
const pkg = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"));

/** Every private workspace package, found from the workspaces list of the root package.json. */
function privateNames(): string[] {
  const { workspaces } = JSON.parse(readFileSync(join(root, "package.json"), "utf8")) as { workspaces: string[] };
  const out: string[] = [];
  for (const w of workspaces) {
    const f = join(root, w, "package.json");
    if (!existsSync(f)) continue;
    const p = JSON.parse(readFileSync(f, "utf8")) as { name: string; private?: boolean };
    if (p.private) out.push(p.name);
  }
  return out;
}

function dtsFiles(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) => (e.isDirectory() ? (e.name === "cdn" ? [] : dtsFiles(join(dir, e.name))) : e.name.endsWith(".d.ts") ? [join(dir, e.name)] : []));
}

test("there is at least one private workspace package to guard against", () => {
  assert.ok(privateNames().includes("@nava/forms-core"));
});

test("no built .d.ts names a private package", () => {
  const dist = new URL("../dist", import.meta.url).pathname.replace(/^\/([A-Za-z]:)/, "$1");
  const files = dtsFiles(dist);
  assert.ok(files.length > 0, "dist has no .d.ts: run the build first");
  for (const f of files) {
    const text = readFileSync(f, "utf8");
    for (const name of privateNames()) assert.ok(!text.includes(name), `${f} names the private package ${name}`);
  }
});

test("no runtime dependency of the package is private or a file: path", () => {
  const priv = privateNames();
  for (const field of ["dependencies", "peerDependencies", "optionalDependencies"] as const) {
    for (const [name, spec] of Object.entries((pkg[field] ?? {}) as Record<string, string>)) {
      assert.ok(!priv.includes(name), `${field} names the private package ${name}`);
      assert.ok(!spec.startsWith("file:") && !spec.startsWith("link:"), `${field}.${name} is a local path (${spec})`);
    }
  }
});
