.PHONY: acceptance-s87

## Story S87 acceptance kit (TICK-1961) on a fresh stack: docs/acceptance/S87/tools/run-kit.sh
## (deletes the stack's volumes first, then runs scripts/acceptance/s87.sh twice, S90's kit once and the
## offline check of the console's build). Needs `make console-browsers CONSOLE_BROWSERS=chromium` once.
## S87_OUT names the transcript. The GitHub workflow acceptance-s87 runs it.
acceptance-s87: bruno-cli
	sh docs/acceptance/S87/tools/run-kit.sh
