.PHONY: bruno-cli

## Installs the pinned Bruno CLI from tools/bruno/package-lock.json (npm ci; a no-op when up to date).
# TICK-1003: the stack job runs it before the stack cases, so no case resolves
# the CLI's dependency tree from the registry; docs/acceptance/guide/tools/
# api-test.sh calls the same script, so a laptop gets the same tree. Needs npm.
bruno-cli:
	@sh tools/bruno/install.sh >/dev/null

.PHONY: acceptance-s21

## Story S21 acceptance kit (TICK-749) on a fresh stack: docs/acceptance/S21/tools/run-kit.sh
## (deletes the stack's volumes first, about 35 min). S21_EVIDENCE picks a folder under
## docs/acceptance/S21/evidence/. The GitHub workflow acceptance-s21 runs this target.
acceptance-s21: bruno-cli
	sh docs/acceptance/S21/tools/run-kit.sh

.PHONY: acceptance-s23

## Story S23 acceptance kit (TICK-819) on a fresh stack: docs/acceptance/S23/tools/run-kit.sh
## (deletes the stack's volumes first, starts on the pre-S23 build PRE_REF and upgrades it,
## about 25 min). S23_EVIDENCE picks the evidence folder (default docs/acceptance/S23/evidence).
acceptance-s23: bruno-cli
	sh docs/acceptance/S23/tools/run-kit.sh

.PHONY: acceptance-s77

## Story S77 acceptance kit (TICK-1566) on a fresh stack: docs/acceptance/S77/tools/run-kit.sh
## (deletes the stack's volumes first, then scripts/acceptance/s77.sh with a 1-minute sweep and the
## S11b case, about 20 min). S77_OUT names the transcript. The GitHub workflow acceptance-s77 runs it.
## Fails from S78 on, which allows the publish that step 1 expects to be refused.
acceptance-s77: bruno-cli
	sh docs/acceptance/S77/tools/run-kit.sh

.PHONY: acceptance-s78

## Story S78 acceptance kit (TICK-1581) on a fresh stack: docs/acceptance/S78/tools/run-kit.sh
## (deletes the stack's volumes first, then runs scripts/acceptance/s78.sh twice with a 1-minute sweep,
## about 25 min). S78_OUT names the transcript. The GitHub workflow acceptance-s78 runs it.
acceptance-s78:
	sh docs/acceptance/S78/tools/run-kit.sh

.PHONY: acceptance-s80

## Story S80 acceptance kit (TICK-1647) on a fresh stack: docs/acceptance/S80/tools/run-kit.sh
## (deletes the stack's volumes first, then runs scripts/acceptance/s80.sh twice and the Bruno folder
## S80 once). S80_OUT and S80_BRUNO_OUT name the transcripts. The GitHub workflow acceptance-s80 runs it.
acceptance-s80: bruno-cli
	sh docs/acceptance/S80/tools/run-kit.sh

.PHONY: acceptance-s36 acceptance-s36-tests

## Story S36 acceptance kit (TICK-1346) on a fresh stack: docs/acceptance/S36/tools/run-kit.sh
## (deletes the stack's volumes first, then runs scripts/acceptance/s36.sh twice). S36_OUT names the
## transcript. The GitHub workflow acceptance-s36 runs it.
acceptance-s36:
	sh docs/acceptance/S36/tools/run-kit.sh

## The tests behind S36's CI checks, by name (scripts/acceptance/s36-tests.sh; needs Docker).
acceptance-s36-tests:
	sh scripts/acceptance/s36-tests.sh

.PHONY: acceptance-s85

## Story S85 acceptance kit (TICK-1668) on a fresh stack: docs/acceptance/S85/tools/run-kit.sh
## (deletes the stack's volumes first, then runs scripts/acceptance/s85.sh, about 30 min). S85_OUT
## names the transcript. The GitHub workflow acceptance-s85 runs it.
acceptance-s85:
	sh docs/acceptance/S85/tools/run-kit.sh

.PHONY: acceptance-s90

## Story S90 acceptance kit (TICK-1885) on a fresh stack: docs/acceptance/S90/tools/run-kit.sh
## (deletes the stack's volumes first, then runs scripts/acceptance/s90.sh twice and the older workflow
## kits once). S90_OUT names the transcript. The GitHub workflow acceptance-s90 runs it.
acceptance-s90: bruno-cli
	sh docs/acceptance/S90/tools/run-kit.sh

.PHONY: acceptance-s39

## Story S39 acceptance kit (TICK-1358) on a fresh stack: docs/acceptance/S39/tools/run-kit.sh
## (deletes the stack's volumes first, then runs the Bruno folder S39, scripts/acceptance/s39.sh twice
## and the kit S80 once). S39_OUT names the transcript. The GitHub workflow acceptance-s39 runs it.
acceptance-s39: bruno-cli
	sh docs/acceptance/S39/tools/run-kit.sh

.PHONY: acceptance-s89

## Story S89 acceptance kit (TICK-1959) on a fresh stack: docs/acceptance/S89/tools/run-kit.sh
## (deletes the stack's volumes first, then runs the Bruno folder S89, scripts/acceptance/s89.sh twice
## and the kits S36 and S90 once). Needs `make console-browsers CONSOLE_BROWSERS=chromium` once. S89_OUT names the transcript. The GitHub workflow acceptance-s89 runs it.
acceptance-s89: bruno-cli
	sh docs/acceptance/S89/tools/run-kit.sh

.PHONY: acceptance-s88

## Story S88 acceptance kit (TICK-1971) on a fresh stack: docs/acceptance/S88/tools/run-kit.sh
## (deletes the stack's volumes first, then runs scripts/acceptance/s88.sh twice and the kits S36, S87, S89
## and S90 once). Needs `make console-browsers CONSOLE_BROWSERS=chromium` once. S88_OUT names the transcript. The GitHub workflow acceptance-s88 runs it.
acceptance-s88: bruno-cli
	sh docs/acceptance/S88/tools/run-kit.sh
