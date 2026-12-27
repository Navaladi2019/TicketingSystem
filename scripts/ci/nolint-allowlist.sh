#!/bin/sh
# ADR-002-E1: the only forbidigo waiver outside tests is the GetMe GroupPaths
# call, and forbidigo is excluded only for tests and the telemetry package,
# plus two rules that each switch off one ban by its text.
#  1. Directives: matches every spelling golangci-lint honours (any case,
#     spaces, comma lists) and pins the waiver to the call line, so moving it
#     above `package` or a func declaration (file or function scope) fails.
#  2. Config: a forbidigo exclusion rule for any other path, a forbidigo rule
#     with no path, an exclusion rule for any path whose linters is missing or
#     empty (it applies to every linter, forbidigo included), or a global linters.exclusions.paths entry (which turns
#     off every linter, forbidigo included) fails, so the api.go file
#     exclusion cannot come back. Two other rules are allowed, each
#     only exactly as written below. $interp is the interpreter's determinism
#     scope (D-3-23, P3-22a): it excludes only the time.Now and math/rand
#     bans' own findings (by their text), outside internal/workflow/interp.
#     $egress is the allow list for telemetry.EgressAny (AR-033, TICK-1703):
#     it excludes only that ban's findings (by their text), in the ten files
#     that build a client for addresses we configure.
#  3. Generated files: golangci-lint skips every linter, nolintlint included,
#     on a file with a "Code generated ... DO NOT EDIT." header, so the set of
#     such files is pinned too.
# Adding a waiver, an exclusion or a generated file means editing this file:
# a reviewed change.
set -eu
cd "$(dirname "$0")/../.."
code=0

want='internal/server/api.go:	raw, err := h.paths.GroupPaths(ctx, p.TenantID, p.PrincipalID) //nolint:forbidigo // ADR-002: GetMe is the one allowed GroupPaths caller'
got=$(git grep --untracked -i -E 'nolint[^/]*forbidigo' -- '*.go' ':!*_test.go' ':!docs/' | tr -d '\r' || true)
if [ "$got" != "$want" ]; then
	printf 'nolint allow-list (ADR-002-E1): forbidigo waivers changed\nwant:\n%s\ngot:\n%s\n' "$want" "$got" >&2
	code=1
fi

interp='      - path-except: ^internal/workflow/interp/\n        linters: [forbidigo]\n        text: interpreter determinism'
egress='      - path: ^(cmd/nava-core/(deps|identity)\\.go|cmd/nava-groupsync/main\\.go|cmd/nava-onboard/main\\.go|cmd/nava-portal/main\\.go|internal/operatorcli/run\\.go|internal/ai/model/openaicompat/openaicompat\\.go|internal/identity/keycloak/keycloaktest/(keycloaktest|vanish)\\.go|internal/portal/oidc/oidctest/oidctest\\.go)$\n        linters: [forbidigo]\n        text: EgressAny is only for addresses we configure'
bad=$(tr -d '\r' < .golangci.yml | awk -v interp="$interp" -v egress="$egress" '
	function flush() {
		if (item == interp || item == egress) { item = ""; return }
		q = item; gsub(/[ \t]#[^\n]*/, "", q) # a commented-out linters line does not count
		if (item != "" && q !~ /(^      - |\n        )linters:[ ]*(\[|\n        [ ]*- )[ ]*["\047]?[A-Za-z]/) print "exclusion rule without linters: " item
		if (item ~ /forbidigo/) {
			p = item; sub(/.*path:[ ]*/, "", p); sub(/[ \n].*/, "", p)
			if (item !~ /path:/ || (p != "_test\\.go" && p != "^internal/platform/telemetry/")) print "forbidigo exclusion rule: " item
		}
		item = ""
	}
	/^[^ #]/ { flush(); lin = ($0 ~ /^linters:/); excl = 0; sect = ""; next }
	lin && /^  [^ #]/ { flush(); excl = ($0 ~ /^  exclusions:/); sect = ""; next }
	lin && excl && /^    [^ #]/ { flush(); sect = $1; next }
	lin && excl && sect == "rules:" && /^      - / { flush(); item = $0; next }
	lin && excl && sect == "rules:" && item != "" && /^        / { item = item "\n" $0; next }
	lin && excl && sect == "paths:" && /^      - / { print "global exclusion path: " $0 }
	END { flush() }
')
if [ -n "$bad" ]; then
	printf 'nolint allow-list (ADR-002-E1): forbidigo may be excluded only for _test\\.go and ^internal/platform/telemetry/, or by the two pinned rules; every exclusion rule must name its linters\n%s\n' "$bad" >&2
	code=1
fi

gen=$(git grep --untracked -l -E '^// Code generated .* DO NOT EDIT\.$' -- '*.go' ':!docs/' | tr -d '\r' | sort || true)
if [ "$gen" != "$(printf 'api/api.gen.go\ninternal/apitest/api.gen.go\ninternal/portal/portalapi/api.gen.go\ninternal/tenantsettings/theme/defaults_gen.go')" ]; then
	printf 'nolint allow-list (ADR-002-E1): generated-file headers changed (golangci-lint skips these files)\n%s\n' "$gen" >&2
	code=1
fi
exit $code
