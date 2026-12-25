#!/bin/sh
# Frontend gates for the npm workspaces (TICK-1373): CI-C15 pins, type-check,
# CI-C2 ESLint, the stylelint colour-literal ban and the gates' own negative
# tests. Run by task lint and make lint.
set -eu
cd "$(dirname "$0")/../.."
command -v npm >/dev/null 2>&1 || { echo "ui-lint: npm not found; install Node.js 22.12 or later" >&2; exit 1; }
npm ci --silent --no-audit --no-fund
node scripts/ci/check-ui-pins.mjs
npm run --silent build -w @nava/tokens
npm run --silent test -w @nava/tokens
npm run --silent lint
npm run --silent test -w @nava/ui
npm run --silent typecheck -w @nava/console
npm run --silent typecheck -w @nava/operator-console
npm run --silent typecheck -w @nava/portal
node --test console/test/*.test.mjs
