# Widget browser tests (TICK-836)

PLAN-008 P8-31, P8-33. ADR-007 D1 (amended by ADR-007-A1), D7, D8, D9, I7; RFC-017 CI-E8, CI-E9, CI-E13; D-8-14.

## Scope

`<nava-records>` in real browsers, on a host page served with
`Content-Security-Policy: script-src 'self'; style-src 'self'`, same-origin with the API through
the dev proxy `widget/e2e/server.mjs`; and, since TICK-838, cross-origin: the sample host app
`examples/host-app/` on `http://localhost:5174` against the platform on `http://127.0.0.1:4180`
(`e2e/server.mjs` with `CORS_ORIGIN` set), served with `script-src 'self' http://127.0.0.1:4180;
style-src 'self'`. Projects `cross-origin-{chromium,firefox,webkit}`, the same `make widget-e2e` step.

## Risks, by impact, and the layer that covers each

| Risk | Layer | Where |
|---|---|---|
| A retried create writes a second record or audit entry (I7) | end to end, real stack | stack case `widget_e2e` (Chromium, nava-core, Postgres counts) |
| The widget adds an inline style or script, so a strict-CSP host breaks (CI-E9) | end to end, 3 engines | `widget/e2e/tests/widget.spec.ts`, every test, through the `strictCsp` fixture |
| The CSP detector itself never fires, so "zero violations" proves nothing | end to end, 3 engines | the `canary` test (an inline style must be reported) |
| The check passes vacuously: watcher not loaded on the page, page gone, or the page not served with the CI-E9 CSP | end to end, 3 engines | `strictCsp` teardown: fails unless the watcher is armed and every document response carries exactly `script-src 'self'; style-src 'self'` |
| `getToken` set before the element is defined: first request unauthorised, or a false `nava-error` during upgrade (TICK-832 review) | end to end, 3 engines | `upgrade order` test: first `/api/` request carries `Bearer`, `nava-error` fires 0 times |
| A retry after a lost response sends a new `Idempotency-Key` | end to end, 3 engines (stub) | `create replayed after a lost response` |
| Cross-origin: the widget's calls fail CORS, or the host page breaks under its CSP when the bundle comes from the platform URL (CI-E9 cross-origin, D-8-14) | end to end, 3 engines (stub platform) | `widget/e2e/cross-origin/host-app.spec.ts`: sign-in, list, record, create with the API on another origin; every request carries the host's `Origin` |
| The host CSP is looser than it claims, so "zero violations" proves nothing there | end to end, 3 engines | cross-origin `canary`: an inline `<style>` on the host page must be reported |
| The host signs in without the pair (bare `organization` scope, no `kc_idp_hint`), stranding users (ADR-007-A1 RR-A1-1) | unit + end to end | `examples/host-app/test/pkce.test.mjs` (the helper refuses half a pair); the stub OIDC provider refuses an authorization request without the pair, so every cross-origin test would fail |
| The SRI tag does not match the platform's manifest, or the pinned bundle does not run | end to end, 3 engines | cross-origin "Kit A" test: `src`, `integrity`, `crossorigin` equal the manifest's; the element is defined |
| An expired token: the widget gives up or redirects instead of asking `getToken` again (S26 criterion 4) | end to end, 3 engines | cross-origin "token expiry": a forced 401, then a token past its 5 s lifetime; no navigation off the host |
| A tenant that has not enabled the host app sees data (S26 criterion 5) | end to end, 3 engines (stub); fresh stack (kit) | cross-origin "Kit B"; `docs/acceptance/S26/` against nava-core |
| `widget-changed.sh` says false for a widget or SDK change: the job is skipped and `full-suite` accepts it | unit (Go, real git) | `tools/ci/cichanged/widgetchanged_test.go` |
| The CDN build grows a second chunk (CI-E13) | unit | `make widget-build` (TICK-832) |

The host page loads only same-origin script files: `csp-watch.js` first, the CDN bundle as a
deferred module, then the host's classic `host.js`, which sets `getToken` before the module runs.
So every page load is the upgrade-order case.

## Not tested here, and why

- Cross-origin against nava-core and Keycloak in CI: the widget job has no stack. The cross-origin
  projects use a stub platform whose CORS answers copy nava-core's (S23 criterion 2); the real
  CORS gate, client gate, Keycloak sign-in and SRI from nava-core are walked in three engines by
  the S26 acceptance kit (`docs/acceptance/S26/`, fresh stack, not CI). The adversarial CORS and
  client-gate cases are TICK-818's, in CI.
- Field kinds and rules in detail: the unit tests on the fake DOM (TICK-833) cover them faster.
- Visual appearance: no screenshot diffs; styling is the host's through `--nava-*` and `::part()`.

## Fixtures

- Stub API in `widget/e2e/server.mjs` (`loan_application`, two seeded records, I7 replay by key).
- Cross-origin: `widget/e2e/cross-origin/host-config.json` (the stub's two pairs, Kit A enabled,
  Kit B not); stub tokens live 5 s (`TOKEN_TTL`).
- Stack: tenant A's Alice from `docs/acceptance/guide/tools/seed.sh` (dev-only seed password).

## How to run

- Laptop: `cd widget && npm run build && npx playwright install chromium firefox webkit && npx playwright test`
  (or `make widget-e2e`).
- CI: the `widget` job of the `ci` workflow (`make widget-e2e`), and the `widget_e2e` case of the
  `stack` job (full tier: the daily run, `ci:full`, a manual run; not the smoke tier of a story-branch PR). Read the result on the pull request; do not run the stack locally.
