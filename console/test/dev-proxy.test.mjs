// TICK-1453: the dev server proxies to nava-core on 127.0.0.1. Where Node resolves `localhost` to ::1 first,
// the compose stack (IPv4 only) refused the connection and /console/config.json answered 502.
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"
import { fileURLToPath } from "node:url"

const config = readFileSync(fileURLToPath(new URL("../vite.config.ts", import.meta.url)), "utf8")

test("the dev proxy default is 127.0.0.1:18080, for both entries", () => {
  assert.match(config, /NAVA_DEV_TARGET \?\? "http:\/\/127\.0\.0\.1:18080"/)
  assert.match(config, /"\/api": DEV_TARGET, "\/console\/config\.json": DEV_TARGET/)
  assert.doesNotMatch(config, /localhost:18080/)
})
