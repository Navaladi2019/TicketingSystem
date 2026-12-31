# Console guard suite (TICK-1378, PLAN-014 P14-06)

The browser guards every console change runs against: ADR-013 D2 (HAR contract), D3 (storage, logout), D4 (air-gap), D6 (axe, keyboard), D7 (three engines); CI-C1, CI-C3, CI-C4, CI-C7, CI-C10.

## Scope

The built console (`console/dist`) in Chromium, Firefox and WebKit against a stub provider (`console/e2e/stub-server.ts`: PKCE S256, refresh-token rotation, two tenants, `/api/v1/me`), and the same guards against the real stack in the `console_e2e` stack case. Also the built widget bundle, for the air-gap guard. Not in scope: the canary harness for field masks (TICK-1379, P14-07), and each later screen's own states, which those screens' tasks add to the same helpers.

## Risks, by impact

| # | Risk | Guard | Layer | Where |
|---|---|---|---|---|
| 1 | A token reaches `localStorage`, `sessionStorage`, IndexedDB or a cookie, and outlives the tab | CI-C3: no JWT-shaped value, no key outside the two-entry allowlist; the PKCE record `nava.oidc.pending` only in `sessionStorage`, exactly `{state, verifier, nonce, expires}`, gone after a good or a failed callback (state mismatch, `?error=`) | e2e (3 engines), at: redirecting to the provider, signed in, after a refresh, after a tenant switch, after sign-out, second tab signed out, each failed callback | `console/e2e/guards.spec.ts`, `guards/storage.ts` |
| 2 | Another tab or a late network answer keeps a session alive after sign-out or a tenant switch | CI-C4: the second tab shows the signed-out state on the `BroadcastChannel` logout and never calls with its old token; after a switch every call is fresh and carries only the new tenant's token; the old tenant's record URL is the reference 404. The generation guard in `refresh` and in the code exchange (`complete()`) drops a late answer | e2e (3 engines) and unit | `guards.spec.ts`, `guards/session.ts`; `console/test/unit/session.test.ts` ("a late code exchange never revives a cleared session", "a late refresh never revives...") |
| 3 | The console calls an endpoint outside the published contract, an operator endpoint, or a third party | CI-C1: a HAR of every guarded run; any request not a `(method, path template)` of `api/openapi.bundled.yaml`, any `/api/v1/operator/*`, any non-OIDC call to the issuer, any other origin fails. Keycloak's own login page requests (made by a document on the issuer's origin) are Keycloak's and are not judged. The tenant display name never appears in a URL or a console log line (ADR-013-E1) | e2e (3 engines, stub and stack); unit for the rules | `guards/har.ts`, `guards/fixture.ts`, `console/test/unit/guards.test.ts` |
| 4 | A bundle loads a font, script or style from a CDN (breaks air-gapped installs and the D4 CSP) or evaluates strings | CI-C10: no `http(s)://` or `//` in `url()`, `@import`, `import()` or `src`, and no `eval` / `new Function`, in `console/dist` and `widget/dist`. The issuer is runtime config, never in the bundle, so nothing is allowed | file scan | `console/scripts/airgap.mjs`, `console/test/airgap.test.mjs` |
| 5 | A screen is unusable with a screen reader or the keyboard | CI-C7: axe with zero serious or critical findings at every state the journeys reach, and a keyboard-only journey (Tab to the account menu, arrow keys, Enter) | e2e (3 engines) | `guards/a11y.ts`, `guards.spec.ts`; NVDA and VoiceOver by hand per release (`release-checklist.md`) |
| 6 | A Vite upgrade changes the asset hash shape, so nava-core serves every asset `no-cache` | Every file under `console/dist/assets/` matches `internal/consolebundle`'s hashed pattern | Go test plus a CI step | `consolebundle.Unhashed`, `go run ./tools/ci/consoleembed -check-hashed` |

## Each guard turns red

The negative tests stay in the suite, so a guard that stops catching its breach goes red itself:

| Guard | Negative test |
|---|---|
| CI-C1 | A raw `fetch("/internal/debug")`, a `POST /api/v1/operator/tenants`, the display name in a query string and in a `console.log` line: each is reported (`guards-negative.spec.ts`; the rules also in `test/unit/guards.test.ts`) |
| CI-C3 | A JWT written to `sessionStorage`, extra fields in the PKCE record, the PKCE record in `localStorage`, a JWT cookie, an IndexedDB database: each is reported |
| CI-C4 | A second tab with no `BroadcastChannel` keeps its shell after the first signs out: `secondTabDropped` reports it |
| CI-C7 | A `<button>` with no accessible name injected into `main`: axe reports `button-name (critical)` |
| CI-C10 | A CDN `url()` (bare, quoted, protocol-relative), `@import`, `@import url()`, `import()`, `src=` in HTML, `.src=` in code, `eval`, `new Function`: each is one finding; the configured issuer and plain strings such as the SVG namespace are not |
| hashed assets | `assets/index.js`, a nine-character hash, a nested asset, no `assets/` at all: each exits 1 (`tools/ci/consoleembed/main_test.go`) |

## Found by the suite

The keyboard journey found that Enter (or Space) on "Sign out" and "Switch tenant" closed the account menu and did nothing, in all three engines: the items ran their action on `onClick`, which the menu primitive does not fire for the keyboard. Fixed in the same PR (`onSelect`). The two tests ("keyboard only: Enter on ... activates it") now guard it in all three engines.

## Fixtures

- `console/e2e/stub-server.ts`: tenants `acme` ("Acme Corp") and `globex` ("Globex Ltd"). A sign-in with `prompt=login` and no alias switches to the other one, and every API call is recorded with its token and tenant.
- `console/e2e/guards/fixture.ts`: the `guard` fixture. One browser context with `recordHar`, CSP and page-error watching, and `storage()` / `a11y()` that collect findings at each state. When the test ends it closes the context, checks the HAR and the console log lines, and fails on any finding. It attaches the HAR to the test.
- `console/e2e/guards/close.ts` (TICK-1659): the fixture gives `context.close()` 15 s. WebKit sometimes never finishes it, after every check in the test has passed. The likely cause is Playwright's HAR recorder, which waits for each open page without a limit. So after 5 s the fixture logs one line and closes the pages, which ends those waits: the HAR is still written and every check still runs. If the close still hasn't finished at 15 s, the test fails with "the browser didn't close", its name, and any breach recorded before the close. The checks after the close are skipped, and the message says so: CI-C1's reading of the HAR, response bodies, request URLs and bodies, and console lines. A forbidden value in one of those is therefore not reported. A test never passes after a hang, not even one marked `test.fail()`. `guards-close.spec.ts` proves the limit, the release of a stuck recording, and that CI-C1 still reads the HAR after a normal close and after a release.
- `console/e2e/guards/stall.ts` (TICK-1597): in WebKit only, the fixture wraps `page.goto`. If the load's HTML request has no response after 15 s, the fixture opens the same URL once more and logs one line (test name and URL path, no query string). A second stall fails the test with "stalled twice". The cause is [WebKit 327297](https://bugs.webkit.org/show_bug.cgi?id=327297): a load that switches browsing context group, as our `Cross-Origin-Opener-Policy: same-origin` header makes it do, sometimes never finishes (7 of 1,435 loads in a test on one CPU, 0 of 1,435 without the header). The HAR check skips only the abandoned request. Any response (4xx and 5xx included), a network error, or a slow page whose HTML has arrived is not retried. Playwright's `retries` stays off. Covered by `console/e2e/stall-stub.spec.ts` in three engines. The redirect to Keycloak can stall the same way after `page.goto` has returned, so a test that opens the console signed out, or in a new tab, uses `openSignIn(page, path)` from the same file (`signInRequester` does): if the page request to Keycloak has no response after 15 s, it opens the path once more, with the same log line, HAR exemption and "stalled twice" failure. Any answer from Keycloak ends the retry, so a sign-in fault still fails the test. Covered by `console/e2e/sign-in-stall-stub.spec.ts` in three engines. Known limit: other redirects and in-page navigations are not retried, including the silent sign-in after a deep-link `page.goto` or a reload. The canary walk on the real stack makes its own pages, so `console/e2e/canary/walk-all.ts` wraps both of them the same way, for the sign-in and for each screen it opens. The walk does not wait for the abandoned request, does not count it as an unread body, and checks the second load in full. Covered by `console/e2e/canary-stall-stub.spec.ts` in three engines. Remove the file and its uses once Playwright ships a WebKit with 327297 fixed.

## Deliberately not tested here

- **Tenant switch on the real stack.** No seeded user belongs to two organizations. The stub covers it in three engines.
- **The record API 404 inside the console.** There is no record screen yet. The S46 kit checks it with `curl`.
- **Screen readers.** That pass is manual, once per release.

## Run it

- Locally (cheap, no stack): `npm run build -w @nava/console`, then `cd console && npx playwright test --project stub-chromium --project negative`. Add `--project stub-firefox --project stub-webkit` after `npx playwright install firefox webkit`. The air-gap guard: `node console/scripts/airgap.mjs console/dist`. Unit tests: `npm test -w @nava/console`.
- CI: the `console` job of the `ci` workflow (`make console-test`, `make console-e2e`, `make console-airgap`, `make console-hashed`, `make console-embed`) on every pull request into a story branch. The widget's air-gap step is `make widget-airgap` in the `widget` job. The stack journeys are the `console_e2e` stack case (full tier, `make console-e2e-stack`).
