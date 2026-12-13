// Installs and builds every S1 host: the four browser hosts and Angular SSR (./build.mjs), and the Next.js and Nuxt SSR hosts (ssr/).
// None of them is a root workspace, so the root `npm ci` never pulls them. `npm run s1:build` (widget/) and `make widget-hosts` run this.
import { execFileSync } from "node:child_process";
import { fileURLToPath } from "node:url";
import { dirname, join } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
const npm = process.platform === "win32" ? "npm.cmd" : "npm";
const run = (cmd, args, cwd, env = {}) => execFileSync(cmd, args, { cwd, stdio: "inherit", shell: process.platform === "win32" && cmd === npm, env: { ...process.env, ...env } });

const install = (dir) => run(npm, ["ci", "--no-audit", "--no-fund", "--ignore-scripts"], dir);
install(here);
run(process.execPath, ["build.mjs"], here);
install(join(here, "ssr", "next"));
run(npm, ["exec", "--", "next", "build"], join(here, "ssr", "next"), { NEXT_TELEMETRY_DISABLED: "1" });
install(join(here, "ssr", "nuxt"));
run(npm, ["exec", "--", "nuxt", "build"], join(here, "ssr", "nuxt"), { NUXT_TELEMETRY_DISABLED: "1" });
