// CI-E13: the CDN build is exactly one file and contains no dynamic import().
import { readdirSync, readFileSync } from "node:fs";

const dir = process.argv[2] ?? "dist/cdn";
const files = readdirSync(dir).filter((f) => !f.endsWith(".map"));
const problems = [];
if (files.length !== 1) problems.push(`expected exactly one CDN chunk, found ${files.length}: ${files.join(", ")}`);
for (const f of files) {
  // Matches a call `import(` that is not part of a longer identifier, e.g. not `reimport(`.
  if (/(^|[^\w$.])import\s*\(/.test(readFileSync(`${dir}/${f}`, "utf8"))) problems.push(`${f} contains a dynamic import()`);
}
if (problems.length) {
  console.error("CI-E13 failed:\n - " + problems.join("\n - "));
  process.exit(1);
}
console.log(`CI-E13 ok: ${files[0]}`);
