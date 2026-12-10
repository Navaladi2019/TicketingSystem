# P8A2-02 (PLAN-008-A2, ADR-007-A2 A2-4): @nava/tokens in tokens/. One JSON, every output.
# The toolchain is pinned by the root package-lock.json (npm workspaces).

.PHONY: tokens-build tokens-test tokens-check

tokens-build:
	npm ci
	npm run build -w @nava/tokens

tokens-test: tokens-build
	npm test -w @nava/tokens

## Fails on a stale committed dist/ or defaults.json, and on a removed or renamed token name
## without a major version bump against BASE (default origin/main).
tokens-check: tokens-test
	git diff --exit-code -- tokens/dist tokens/defaults.json
	node tokens/scripts/check-names.mjs $(or $(BASE),origin/main)
