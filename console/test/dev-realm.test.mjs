// The drafts dev server (npm run dev:drafts) runs on http://localhost:5173. Keycloak answers its token
// request with "403 Invalid origin" unless that origin is a web origin of nava-web in the dev realm.
// The production template must not carry it.
import assert from "node:assert/strict"
import { readFileSync } from "node:fs"
import test from "node:test"
import { fileURLToPath } from "node:url"

const realm = (path) => JSON.parse(readFileSync(fileURLToPath(new URL(`../../${path}`, import.meta.url)), "utf8"))
const webOrigins = (path) => realm(path).clients.find((c) => c.clientId === "nava-web").webOrigins

test("the dev realm lets the dev server's origin reach the token endpoint", () => {
  assert.ok(webOrigins("deploy/compose/keycloak/import/realm-nava.json").includes("http://localhost:5173"))
})

test("the production realm template does not allow it", () => {
  assert.deepEqual(webOrigins("deploy/keycloak/realm-nava.production.json"), [])
})
