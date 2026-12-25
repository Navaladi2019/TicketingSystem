#!/bin/sh
# MS-6 (TICK-294): api/openapi.bundled.yaml and api/api.gen.go are generated
# from api/openapi.yaml and api/paths/*.yaml. Regenerate and fail on any
# difference, and the same for nava-portal's server code from
# api/portal.openapi.yaml (TICK-1536), so an edit to the source without `go generate ./api` is caught
# and generated files are never hand-merged.
set -eu
cd "$(dirname "$0")/../.."
go generate ./api ./internal/portal/portalapi
if ! git diff --exit-code -- api/ internal/portal/portalapi/ || [ -n "$(git ls-files --others --exclude-standard -- api/ internal/portal/portalapi/)" ]; then
	git ls-files --others --exclude-standard -- api/ internal/portal/portalapi/ | sed 's/^/untracked: /'
	echo "openapi-generated: api/ or internal/portal/portalapi/ differs from a fresh 'go generate ./api ./internal/portal/portalapi'; run it and commit the result" >&2
	exit 1
fi
