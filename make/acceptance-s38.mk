.PHONY: acceptance-s38

## Story S38 acceptance kit (TICK-1355) on a fresh stack: docs/acceptance/S38/tools/run-kit.sh
## (deletes the stack's volumes first, then runs scripts/acceptance/s38.sh once). Its nava-worker is
## built with the tag agentkit, which gives agents a test tool and a test action. S38_OUT names the
## transcript. The GitHub workflow acceptance-s38 runs it.
acceptance-s38:
	sh docs/acceptance/S38/tools/run-kit.sh
