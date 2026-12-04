# Widget browser tests (TICK-836)

PLAN-008 P8-31. ADR-007 D7, D8, D9, I7; RFC-017 CI-E8, CI-E9, CI-E13; D-8-14.

## Scope

`<nava-records>` in real browsers, on a host page served with
`Content-Security-Policy: script-src 'self'; style-src 'self'`, same-origin with the API through
the dev proxy `widget/e2e/server.mjs`. The cross-origin page is TICK-838's: it becomes another
Playwright project in `widget/playwright.config.ts`, run by the same `make widget-e2e` step.

## Risks, by impact, and the layer that covers each

| Risk | Layer | Where |
|---|---|---|
| A retried create writes a second record or audit entry (I7) | end to end, real stack | stack case `widget_e2e` (Chromium, nava-core, Postgres counts) |
| The widget adds an inline style or script, so a strict-CSP host breaks (CI-E9) | end to end, 3 engines | `widget/e2e/tests/widget.spec.ts`, every test, through the `strictCsp` fixture |
| The CSP detector itself never fires, so "zero violations" proves nothing | end to end, 3 engines | the `canary` test (an inline style must be reported) |
| The check passes vacuously: watcher not loaded on the page, page gone, or the page not served with the CI-E9 CSP | end to end, 3 engines | `strictCsp` teardown: fails unless the watcher is armed and every document response carries exactly `script-src 'self'; style-src 'self'` |
| `getToken` set before the element is defined: first request unauthorised, or a false `nava-error` during upgrade (TICK-832 review) | end to end, 3 engines | `upgrade order` test: first `/api/` request carries `Bearer`, `nava-error` fires 0 times |
| A retry after a lost response sends a new `Idempotency-Key` | end to end, 3 engines (stub) | `create replayed after a lost response` |
| `widget-changed.sh` says false for a widget or SDK change: the job is skipped and `full-suite` accepts it | unit (Go, real git) | `tools/ci/cichanged/widgetchanged_test.go` |
| The CDN build grows a second chunk (CI-E13) | unit | `make widget-build` (TICK-832) |

The host page loads only same-origin script files: `csp-watch.js` first, the CDN bundle as a
deferred module, then the host's classic `host.js`, which sets `getToken` before the module runs.
So every page load is the upgrade-order case.

## Not tested here, and why

- Cross-origin embedding: TICK-838 (D-8-14), once S23 is in `main`.
- Field kinds and rules in detail: the unit tests on the fake DOM (TICK-833) cover them faster.
- Visual appearance: no screenshot diffs; styling is the host's through `--nava-*` and `::part()`.

## Fixtures

- Stub API in `widget/e2e/server.mjs` (`loan_application`, two seeded records, I7 replay by key).
- Stack: tenant A's Alice from `docs/acceptance/guide/tools/seed.sh` (dev-only seed password).

## How to run

- Laptop: `cd widget && npm run build && npx playwright install chromium firefox webkit && npx playwright test`
  (or `make widget-e2e`).
- CI: the `widget` job of the `ci` workflow (`make widget-e2e`), and the `widget_e2e` case of the
  `stack` job (full tier: the daily run, `ci:full`, a manual run; not the smoke tier of a story-branch PR). Read the result on the pull request; do not run the stack locally.
