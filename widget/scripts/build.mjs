// Two builds (ADR-007 D7): the npm package (ESM, deps external) and one CDN file with everything inlined.
import { build } from "esbuild";
import { createRequire } from "node:module";
import { readFileSync, rmSync, mkdirSync } from "node:fs";
import { execFileSync } from "node:child_process";

const { version } = JSON.parse(readFileSync(new URL("../package.json", import.meta.url), "utf8"));
rmSync("dist", { recursive: true, force: true });
mkdirSync("dist/cdn", { recursive: true });

// npm package: types from tsc, JS from esbuild with the SDK left external and forms-core (private, source-only) bundled in.
execFileSync(process.execPath, [createRequire(import.meta.url).resolve("typescript/bin/tsc"), "-p", "tsconfig.build.json", "--emitDeclarationOnly"], { stdio: "inherit" });
await build({ entryPoints: ["src/index.ts"], outfile: "dist/index.js", bundle: true, format: "esm", target: "es2022", external: ["@nava/sdk"], sourcemap: true });

// CDN: one file, no splitting, no dynamic import() (CI-E13: SRI covers only the top-level script).
await build({
  entryPoints: ["src/index.ts"],
  outdir: "dist/cdn",
  entryNames: `nava-records.${version}`,
  bundle: true,
  splitting: false,
  format: "esm",
  target: "es2022",
  minify: true,
  metafile: false,
});
