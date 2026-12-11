// Builds the S1 sample hosts into e2e/hosts/dist/<framework>.js (one file each, no eval, so they run under `script-src 'self'`).
import { build } from "esbuild";
import { execFileSync } from "node:child_process";
import { readFileSync, rmSync, mkdirSync } from "node:fs";
import { createRequire } from "node:module";
import { fileURLToPath, pathToFileURL } from "node:url";
import { dirname, join } from "node:path";

const here = dirname(fileURLToPath(import.meta.url));
process.chdir(here);
const require = createRequire(import.meta.url);
rmSync("dist", { recursive: true, force: true });
rmSync("build", { recursive: true, force: true });
mkdirSync("dist", { recursive: true });
const common = { absWorkingDir: here, bundle: true, format: "esm", target: "es2022", minify: false, logLevel: "warning", define: { "process.env.NODE_ENV": '"production"' } };

await build({ ...common, entryPoints: { react: "src/react.js" }, outdir: "dist" });
await build({ ...common, entryPoints: { vue: "src/vue.js" }, outdir: "dist", alias: { vue: "vue/dist/vue.runtime.esm-bundler.js" }, define: { ...common.define, __VUE_OPTIONS_API__: "true", __VUE_PROD_DEVTOOLS__: "false", __VUE_PROD_HYDRATION_MISMATCH_DETAILS__: "false" } });

// Svelte 5: compile each .svelte file with the official compiler, then bundle.
const { compile } = require("svelte/compiler");
const sveltePlugin = {
  name: "svelte",
  setup(b) {
    b.onLoad({ filter: /\.svelte$/ }, (args) => ({ contents: compile(readFileSync(args.path, "utf8"), { filename: args.path, generate: "client" }).js.code, loader: "js" }));
  },
};
await build({ ...common, entryPoints: { svelte: "src/svelte.js" }, outdir: "dist", plugins: [sveltePlugin], conditions: ["browser", "svelte"] });

// Angular 19: ahead-of-time with ngc, then bundle.
execFileSync(process.execPath, [join(here, "node_modules", "@angular", "compiler-cli", "bundles", "src", "bin", "ngc.js"), "-p", "tsconfig.angular.json"], { stdio: "inherit" });
// Angular libraries ship partially compiled: the linker (a Babel plugin) finishes them, as the Angular CLI does.
const { transformAsync } = require("@babel/core");
const linker = (await import(pathToFileURL(join(here, "node_modules", "@angular", "compiler-cli", "bundles", "linker", "babel", "index.js")).href)).default;
const linkerPlugin = {
  name: "angular-linker",
  setup(b) {
    b.onLoad({ filter: /node_modules[\\/]@angular[\\/].*\.mjs$/ }, async (args) => {
      const out = await transformAsync(readFileSync(args.path, "utf8"), { filename: args.path, compact: false, sourceMaps: false, configFile: false, babelrc: false, plugins: [linker] });
      return { contents: out.code, loader: "js" };
    });
  },
};
await build({ ...common, plugins: [linkerPlugin], entryPoints: { angular: join("build", "angular", "angular", "main.js") }, outdir: "dist", conditions: ["browser"] });
// Angular SSR: AOT-compile a server entry that calls renderApplication, then bundle it for Node (the linker runs on the libraries too).
execFileSync(process.execPath, [join(here, "node_modules", "@angular", "compiler-cli", "bundles", "src", "bin", "ngc.js"), "-p", "tsconfig.angular-ssr.json"], { stdio: "inherit" });
await build({ ...common, plugins: [linkerPlugin], platform: "node", alias: { "@nava/records-widget/v2": join(here, "..", "..", "dist", "v2.js") }, entryPoints: { "angular-ssr": join("build", "angular-ssr", "server.js") }, outdir: "dist", outExtension: { ".js": ".mjs" }, banner: { js: "import { createRequire as __cr } from \"node:module\"; const require = __cr(import.meta.url);" } });
console.log("hosts built:", ["react", "vue", "svelte", "angular", "angular-ssr"].join(", "));
