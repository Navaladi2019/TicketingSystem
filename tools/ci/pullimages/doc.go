// Package pullimages holds the tests of scripts/ci/pull-images.sh (TICK-1233),
// the bounded-retry image pull that the integration, isolation and
// commit-check-budget suites run before they start any container. The tests
// run the real script against a fake docker on PATH: no daemon, no network.
package pullimages
