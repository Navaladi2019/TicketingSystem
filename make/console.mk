# TICK-1376 (ADR-013 D4): nava-core serves the console, embedded at build time.
# Mirrors `task console:embed`. It fails when the bundle, or the csp-nonce meta tag
# in its index.html, is missing, so a binary never ships an empty site. Until the
# console has a build (P14-05) the committed placeholder index.html is kept.
.PHONY: console-drafts-check console-embed console-deps console-test console-browsers console-build console-e2e console-airgap console-hashed console-e2e-stack operator-console-embed operator-console-build operator-console-airgap operator-console-hashed operator-console-test operator-console-e2e portal-embed portal-build portal-test portal-e2e portal-airgap portal-hashed
console-embed:
	npm run build --if-present -w @nava/console
	go run ./tools/ci/consoleembed

## TICK-1498 (ADR-016 D11): the operator web app, embedded by nava-onboard only. Mirrors
## `task operator-console:embed`. Its lint is in make lint (scripts/ci/ui-lint.sh) with the console's rules.
operator-console-build: console-deps
	npm run build -w @nava/operator-console

operator-console-embed:
	npm run build -w @nava/operator-console
	go run ./tools/ci/consoleembed -dist operator-console/dist -out internal/consolebundle/operatorbundle/assets

## TICK-1499 (P16-11): the operator app's own checks, in the console job. Typecheck, unit and component tests
## (Chromium), then the browser run against the stub in Chromium, Firefox and WebKit (CI-11, app part; storage, markup, retry key, axe).
operator-console-test: console-deps console-browsers
	npm run typecheck -w @nava/operator-console
	npm test -w @nava/operator-console
	npm run test:component -w @nava/operator-console

operator-console-e2e: console-deps console-browsers
	npm run e2e -w @nava/operator-console

## Every file under operator-console/dist/assets carries a content hash, as the console's does (console-hashed). P16-10's
## placeholder had no assets, so the check starts here.
operator-console-hashed: operator-console-build
	go run ./tools/ci/consoleembed -check-hashed -dist operator-console/dist

## The same air-gap rule as the console's (CI-C10).
operator-console-airgap: operator-console-build
	node console/scripts/airgap.mjs operator-console/dist

## TICK-1377: the console's own checks; the console job of the ci workflow runs them (TICK-1378). Lint is
## part of make lint (scripts/ci/ui-lint.sh: typecheck, ESLint with the CI-C2 bans, the gates' negative tests).
console-deps:
	npm ci

## Typecheck, the Node tests (lint gates, the CI-C10 air-gap guard's negative tests), the unit tests (session
## state machine, the guard checkers), then the component tests in Chromium (Vitest browser mode).
console-test: console-deps console-browsers
	npm run typecheck -w @nava/console
	npm test -w @nava/console
	npm run test:component -w @nava/console

## ADR-013 D7: Chromium, Firefox and WebKit (Playwright pinned by the root package-lock.json).
## PW_WITH_DEPS comes from make/widget.mk (--with-deps on a GitHub-hosted runner only).
CONSOLE_BROWSERS ?= chromium firefox webkit
console-browsers: console-deps
	$(if $(PW_WITH_DEPS),sh scripts/ci/playwright-deps.sh $(CONSOLE_BROWSERS))
	cd console && npx playwright install $(PW_WITH_DEPS) $(CONSOLE_BROWSERS)

console-build: console-deps
	npm run build -w @nava/console

## TICK-1378 (PLAN-014 P14-06): the guard suite on the built console against the stub provider, in
## Chromium, Firefox and WebKit: the HAR contract (CI-C1), storage (CI-C3), logout and tenant switch
## (CI-C4), axe and the keyboard journey (CI-C7), plus each guard's negative test. HARs and traces
## land in console/test-results. Then the CI-C5 browser canary for field masks on the canary build
## (console/e2e/canary, ADR-013 D5, TICK-1379), on dist itself (TICK-1389 retired the canary build).
console-e2e: console-deps console-browsers
	npm run e2e -w @nava/console

## TICK-1378 (CI-C10, ADR-013 D4): the built console loads nothing from another host and evaluates no
## strings. The issuer is runtime config (/console/config.json), never in the bundle, so nothing is allowed.
console-airgap: console-build
	node console/scripts/airgap.mjs console/dist

## TICK-1378 (TICK-1377 PR #1180 review): every file under console/dist/assets/ carries a content hash,
## the names nava-core serves as immutable (internal/consolebundle's hashed pattern).
console-hashed: console-build
	go run ./tools/ci/consoleembed -check-hashed -dist console/dist

## ADR-013 D3, D4: sign in, reload, sign out, the second tab, keyboard only, with the HAR, storage and axe
## guards, in Chromium, Firefox and WebKit against nava-core at CONSOLE_URL (the console_e2e stack case
## runs it), and the CI-C5 canary walk of every screen in the same three engines (TICK-1389). Needs a running
## stack whose nava-core embeds this console build.
console-e2e-stack: console-browsers
	@test -n "$(CONSOLE_URL)" || { echo "console-e2e-stack: set CONSOLE_URL (a running stack)" >&2; exit 2; }
	cd console && CONSOLE_URL="$(CONSOLE_URL)" npx playwright test --project stack-chromium --project stack-firefox --project stack-webkit --project canary-stack-chromium --project canary-stack-firefox --project canary-stack-webkit --project canary-stack-red-chromium --project canary-stack-red-firefox --project canary-stack-red-webkit

## S57 (TICK-1443, TICK-1444): the drafts live only in the drafts build. The release build (console/dist, the
## bundle nava-core serves) must have no drafts/ chunk and no data-nava-draft marker; the drafts build
## (dist-drafts, built with --mode drafts) must have both, so the check cannot pass by seeing nothing.
console-drafts-check: console-build
	node console/scripts/check-no-drafts.mjs console/dist
	cd console && npx vite build --mode drafts
	node console/scripts/check-no-drafts.mjs --expect console/dist-drafts

## TICK-1538 (ADR-017 D6): the support page, embedded by nava-portal. Mirrors `task portal:embed`. Its lint is
## in make lint (eslint and scripts/ci/ui-lint.sh), its checks are in the console job.
portal-embed:
	npm run build -w @nava/portal
	go run ./tools/ci/consoleembed -dist portal/dist -out internal/portalbundle/assets

portal-build: console-deps
	npm run build -w @nava/portal

portal-test: console-deps console-browsers
	npm run typecheck -w @nava/portal
	npm test -w @nava/portal
	npm run test:component -w @nava/portal

## The built page under the policy nava-portal sends: no violation on any screen.
portal-e2e: portal-build console-browsers
	npm run e2e -w @nava/portal

portal-airgap: portal-build
	node console/scripts/airgap.mjs portal/dist

portal-hashed: portal-build
	go run ./tools/ci/consoleembed -check-hashed -dist portal/dist
