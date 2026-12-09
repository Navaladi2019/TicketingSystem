# TICK-1376 (ADR-013 D4): nava-core serves the console, embedded at build time.
# Mirrors `task console:embed`. It fails when the bundle, or the csp-nonce meta tag
# in its index.html, is missing, so a binary never ships an empty site. Until the
# console has a build (P14-05) the committed placeholder index.html is kept.
.PHONY: console-embed console-deps console-test console-browsers console-e2e-stack
console-embed:
	npm run build --if-present -w @nava/console
	go run ./tools/ci/consoleembed

## TICK-1377: the console's own checks as the widget job runs them. Lint is part of make lint
## (scripts/ci/ui-lint.sh: typecheck, ESLint with the CI-C2 bans, the gates' negative tests).
console-deps:
	npm ci

## Typecheck, gate and unit tests (Node), the component tests in Chromium (Vitest browser mode), then the built
## console in Chromium against a stub provider (console/e2e/stub.spec.ts), and the CI-C5 browser canary for
## field masks on the canary build (console/e2e/canary, ADR-013 D5, TICK-1379).
console-test: console-deps console-browsers
	npm run typecheck -w @nava/console
	npm test -w @nava/console
	npm run test:component -w @nava/console
	npm run e2e -w @nava/console

console-browsers: console-deps
	cd console && npx playwright install $(PW_WITH_DEPS) chromium

## ADR-013 D3, D4: sign in, reload, sign out in Chromium against nava-core at CONSOLE_URL (the console_e2e
## stack case runs it). Needs a running stack whose nava-core embeds this console build.
console-e2e-stack: console-browsers
	@test -n "$(CONSOLE_URL)" || { echo "console-e2e-stack: set CONSOLE_URL (a running stack)" >&2; exit 2; }
	cd console && CONSOLE_URL="$(CONSOLE_URL)" npx playwright test --project stack
