# TICK-1376 (ADR-013 D4): nava-core serves the console, embedded at build time.
# Mirrors `task console:embed`. It fails when the bundle, or the csp-nonce meta tag
# in its index.html, is missing, so a binary never ships an empty site. Until the
# console has a build (P14-05) the committed placeholder index.html is kept.
.PHONY: console-embed
console-embed:
	npm run build --if-present -w @nava/console
	go run ./tools/ci/consoleembed
