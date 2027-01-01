.PHONY: acceptance-s37 acceptance-s37-tests

## Story S37 acceptance kit (TICK-1351) on a fresh stack: docs/acceptance/S37/tools/run-kit.sh
## (deletes the stack's volumes first, then runs scripts/acceptance/s37.sh once). S37_OUT names the
## transcript. The GitHub workflow acceptance-s37 runs it.
acceptance-s37: bruno-cli
	sh docs/acceptance/S37/tools/run-kit.sh

## The tests behind S37's checks, by name (scripts/acceptance/s37-tests.sh; needs Docker).
acceptance-s37-tests:
	sh scripts/acceptance/s37-tests.sh
