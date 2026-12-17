# TICK-832 (PLAN-008 P8-27, ADR-007 D7, RFC-017 CI-E13): the <nava-records>
# widget in widget/, as the ci workflow's widget job runs it. Node is the
# version pinned in widget/.nvmrc; the toolchain is pinned by the root
# package-lock.json (npm workspaces, npm ci). The widget builds on sdk/ts, which npm
# test builds first.

WIDGET_DIR := widget

.PHONY: widget-sdk widget-deps widget-lint widget-test widget-build ci-widget-changed

## The widget imports @nava/sdk from sdk/ts/dist, so build it before any widget step (lint needs it too).
widget-sdk:
	npm ci
	cd sdk/ts && npm run build

widget-deps: widget-sdk

widget-lint: widget-deps
	cd $(WIDGET_DIR) && npm run lint

widget-test: widget-deps
	cd $(WIDGET_DIR) && npm test

## Both builds, then CI-E13: the CDN build is exactly one file, no dynamic import().
widget-build: widget-deps
	cd $(WIDGET_DIR) && npm run build && npm run check:chunks

## Whether the ci workflow's widget job runs: prints true or false (TICK-832).
ci-widget-changed:
	@sh scripts/ci/widget-changed.sh

# TICK-836 (PLAN-008 P8-31, D-8-14; RFC-017 CI-E9, CI-E8): the widget in real browsers.
# Playwright and its browsers are pinned by the root package-lock.json (@playwright/test).
# A GitHub-hosted runner also installs the browsers' system libraries (--with-deps, sudo);
# a self-hosted runner (RUNNER_ENVIRONMENT=self-hosted) or a laptop is expected to have them.
WIDGET_BROWSERS ?= chromium firefox webkit
PW_WITH_DEPS := $(if $(filter github-hosted,$(RUNNER_ENVIRONMENT)),--with-deps,)

.PHONY: widget-browsers widget-e2e widget-e2e-stack widget-hosts widget-s1-ssr

## Playwright's browsers (WIDGET_BROWSERS, default all three) for the widget's e2e tests.
widget-browsers: widget-deps
	$(if $(PW_WITH_DEPS),sh scripts/ci/playwright-deps.sh $(WIDGET_BROWSERS))
	cd $(WIDGET_DIR) && npx playwright install $(PW_WITH_DEPS) $(WIDGET_BROWSERS)

## Spike S1 sample hosts (ADR-007-A2): installs and builds the React, Vue, Svelte and Angular browser hosts and the
## Angular, Next.js and Nuxt server-rendering hosts (widget/e2e/hosts, outside the root workspaces).
widget-hosts: widget-deps
	cd $(WIDGET_DIR) && npm run s1:build

## Spike S1, server rendering: the built v2 module imported under Node shims and in real Next.js, Nuxt and Angular SSR
## renders. A missing build fails (run make widget-hosts first).
widget-s1-ssr:
	cd $(WIDGET_DIR) && npm run s1:ssr

## CI-E9: e2e/tests in Chromium, Firefox and WebKit against the stub API, same-origin through
## the dev proxy, under "script-src 'self'; style-src 'self'"; fails on any CSP violation.
widget-e2e: widget-browsers
	cd $(WIDGET_DIR) && npm run build --silent && npx playwright test

## CI-E8 for the widget: e2e/stack in Chromium against nava-core at NAVA_CORE_URL (the
## widget_e2e stack case runs it and checks Postgres). Needs a running stack.
widget-e2e-stack:
	@test -n "$(NAVA_CORE_URL)" -a -n "$(NAVA_KEYCLOAK_URL)" || { echo "widget-e2e-stack: set NAVA_CORE_URL and NAVA_KEYCLOAK_URL (a running stack)" >&2; exit 2; }
	$(MAKE) --no-print-directory widget-browsers WIDGET_BROWSERS=chromium
	cd $(WIDGET_DIR) && npm run build --silent && WIDGET_E2E=stack UPSTREAM="$(NAVA_CORE_URL)" KEYCLOAK_URL="$(NAVA_KEYCLOAK_URL)" npx playwright test

# TICK-1378 (CI-C10, ADR-013 D4): the built widget loads nothing from another host and evaluates no
# strings (console/scripts/airgap.mjs, the same guard as the console's). Needs make widget-build first.
.PHONY: widget-airgap
widget-airgap:
	node console/scripts/airgap.mjs $(WIDGET_DIR)/dist

# TICK-1373 (ADR-013 spike S2): the @nava/ui gallery under the console's CSP, three engines.
.PHONY: ui-e2e
ui-e2e: widget-browsers
	cd ui && npm run e2e

# TICK-837 (ADR-007 D7, D-8-8): nava-core serves the CDN file, embedded at build time. Run
# after widget-build and before building nava-core; the copies are git-ignored. It fails when
# widget/dist/cdn holds no bundle, so a binary never ships with an empty manifest. make
# ci-binaries and deploy/compose/nava-core/Dockerfile both run widget-build, then this.
EMBED_DIR := internal/embedbundle/assets

.PHONY: widget-embed
widget-embed:
	@ls $(WIDGET_DIR)/dist/cdn/nava-records.*.js $(WIDGET_DIR)/dist/cdn-v2/nava-widget.*.js >/dev/null 2>&1 || { echo "widget-embed: no $(WIDGET_DIR)/dist/cdn/nava-records.<version>.js: run make widget-build first" >&2; exit 1; }
	rm -f $(EMBED_DIR)/nava-records.*.js $(EMBED_DIR)/nava-widget.*.js
	cp $(WIDGET_DIR)/dist/cdn/nava-records.*.js $(EMBED_DIR)/
	cp $(WIDGET_DIR)/dist/cdn-v2/nava-widget.*.js $(EMBED_DIR)/
