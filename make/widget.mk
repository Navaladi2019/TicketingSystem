# TICK-832 (PLAN-008 P8-27, ADR-007 D7, RFC-017 CI-E13): the <nava-records>
# widget in widget/, as the ci workflow's widget job runs it. Node is the
# version pinned in widget/.nvmrc; the toolchain is pinned by
# widget/package-lock.json (npm ci). The widget builds on sdk/ts, which npm
# test builds first.

WIDGET_DIR := widget

.PHONY: widget-sdk widget-deps widget-lint widget-test widget-build ci-widget-changed

## The widget imports @nava/sdk from sdk/ts/dist, so build it before any widget step (lint needs it too).
widget-sdk:
	cd sdk/ts && npm ci && npm run build

widget-deps: widget-sdk
	cd $(WIDGET_DIR) && npm ci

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
