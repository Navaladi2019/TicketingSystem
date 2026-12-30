#!/bin/sh
# The lint rules must report exactly their findings on the fixtures in
# internal/platform/lintfixture: a partly flagged or non-compiling fixture
# fails.
#   forbidigo: 5 raw HTTP client uses (T04, Security Reviewer, TICK-55),
#              1 otelpgx.WithIncludeQueryParameters (T07, TICK-94 item 4),
#              1 workflow.WithDataConverter (TICK-245),
#              1 activity.GetClient (ADR-024 D7, TICK-1946),
#              1 telemetry.EgressAny and 1 telemetry.Egress(1) conversion
#              (AR-033, TICK-1703).
#   depguard: 1 JWT library import outside internal/identity/keycloak (T15,
#              CI-11).
#   navalint setconfig: 2 tenant settings and 1 SET LOCAL
#              synchronous_commit (ADR-005 A1, A4, TICK-657) outside
#              internal/tenancy (T07), seen by both of navalint.sh's passes,
#              plus 1 in an
#              integration-tagged and 1 in a temporalstack-tagged file, seen
#              only by the tagged pass `make lint` runs.
#   navalint idpclaims: 1 Keycloak claim read and 1 admin API path outside
#              internal/identity/keycloak (T15, CI-11), seen by both passes.
#   navalint guarderrtype: 1 reference to workerguard.ErrTypeTenantGuard and
#              1 "nava.WorkflowRefNotFound" literal outside
#              internal/workerguard (AR-044, P3-26), and 1 reference to
#              seal.ErrTypeUnsealable and 1 to
#              workerguard.ErrTypeAuditSealHeadNotFound outside
#              internal/workerguard and internal/audit/seal (TICK-594),
#              seen by both passes.
#   navalint platformaudit: 1 platform_audit_log outside internal/audit/platform,
#              cmd/nava-onboard and internal/db/catalog (ADR-004-A3 A3-8,
#              TICK-1267), seen by both passes.
#   workflowcheck: 1 range over a map in a workflow function (D-3-23).
set -u
cd "$(dirname "$0")/../.."
want=10
code=0; out=$(${GOLANGCI_LINT:-golangci-lint} run --build-tags lintfixture ./internal/platform/lintfixture/ 2>&1) || code=$?
echo "$out"
test "$code" -eq 1 || { echo "lint-fixture: expected exit 1, got $code"; exit 1; }
n=$(echo "$out" | grep -c "(forbidigo)$" || true)
test "$n" -eq "$want" || { echo "lint-fixture: expected $want forbidigo findings, got $n"; exit 1; }
echo "$out" | grep -q "otelpgx.WithIncludeQueryParameters" || { echo "lint-fixture: otelpgx.WithIncludeQueryParameters was not reported"; exit 1; }
echo "$out" | grep -q "workflow.WithDataConverter" || { echo "lint-fixture: workflow.WithDataConverter was not reported"; exit 1; }
echo "$out" | grep -q "activity.GetClient" || { echo "lint-fixture: activity.GetClient was not reported"; exit 1; }
echo "$out" | grep -q "EgressAny is only for addresses we configure" || { echo "lint-fixture: telemetry.EgressAny was not reported"; exit 1; }
echo "$out" | grep -qF 'use of `telemetry.Egress` forbidden' || { echo "lint-fixture: the telemetry.Egress conversion was not reported"; exit 1; }
echo "lint-fixture: ok, $n forbidigo findings"
n=$(echo "$out" | grep -c "(depguard)$" || true)
test "$n" -eq 1 || { echo "lint-fixture: expected 1 depguard finding, got $n"; exit 1; }
echo "$out" | grep -q "identityport.go:.*lestrrat-go/jwx" || { echo "lint-fixture: the jwx import outside the adapter was not reported"; exit 1; }
echo "lint-fixture: ok, $n depguard finding"

want=8
code=0; out=$(NAVALINT_TAGS=lintfixture sh scripts/ci/navalint.sh ./internal/platform/lintfixture/ 2>&1) || code=$?
echo "$out"
test "$code" -ne 0 || { echo "lint-fixture: navalint passed the setconfig fixture"; exit 1; }
n=$(echo "$out" | grep -c "outside internal/tenancy: scope the transaction with tenancy.InTenantTx (or tenancy.AllocTx for a number)$" || true)
test "$n" -eq "$want" || { echo "lint-fixture: expected $want setconfig findings, got $n"; exit 1; }
echo "$out" | grep -q "setconfig.go:.*synchronous_commit outside internal/tenancy" || { echo "lint-fixture: SET LOCAL synchronous_commit outside internal/tenancy was not reported"; exit 1; }
for f in setconfig_integration.go setconfig_temporalstack.go; do
    echo "$out" | grep -q "$f:.*outside internal/tenancy" || { echo "lint-fixture: navalint did not check the build-tagged $f"; exit 1; }
done
echo "lint-fixture: ok, $n setconfig findings"

want=4
n=$(echo "$out" | grep -c "identityport.go:.*outside internal/identity/keycloak" || true)
test "$n" -eq "$want" || { echo "lint-fixture: expected $want idpclaims findings, got $n"; exit 1; }
echo "$out" | grep -q 'Keycloak claim "organization"' || { echo "lint-fixture: the organization claim read was not reported"; exit 1; }
echo "$out" | grep -q "Keycloak admin API" || { echo "lint-fixture: the admin API path was not reported"; exit 1; }
echo "lint-fixture: ok, $n idpclaims findings"

want=4
n=$(echo "$out" | grep -c "guarderrtype.go:.*outside internal/workerguard: only the worker guard builds this failure type (AR-044)$" || true)
test "$n" -eq "$want" || { echo "lint-fixture: expected $want guarderrtype findings, got $n"; exit 1; }
echo "$out" | grep -q "workerguard.ErrTypeTenantGuard used outside" || { echo "lint-fixture: the ErrTypeTenantGuard reference was not reported"; exit 1; }
echo "$out" | grep -q 'failure type "nava.WorkflowRefNotFound"' || { echo "lint-fixture: the nava.WorkflowRefNotFound literal was not reported"; exit 1; }
echo "lint-fixture: ok, $n guarderrtype findings"

want=4
n=$(echo "$out" | grep -c "guarderrtype.go:.*outside internal/workerguard and internal/audit/seal: only the worker guard and the audit sealer build this failure type (TICK-594)$" || true)
test "$n" -eq "$want" || { echo "lint-fixture: expected $want guarderrtype audit.seal findings, got $n"; exit 1; }
echo "$out" | grep -q "seal.ErrTypeUnsealable used outside" || { echo "lint-fixture: the seal.ErrTypeUnsealable reference was not reported"; exit 1; }
echo "$out" | grep -q "workerguard.ErrTypeAuditSealHeadNotFound used outside" || { echo "lint-fixture: the ErrTypeAuditSealHeadNotFound reference was not reported"; exit 1; }
echo "lint-fixture: ok, $n guarderrtype audit.seal findings"

want=2
n=$(echo "$out" | grep -c "platformaudit.go:.*platform_audit_log outside internal/audit/platform, cmd/nava-onboard and internal/db/catalog (ADR-004-A3 A3-8): write entries with platform.AppendPlatform$" || true)
test "$n" -eq "$want" || { echo "lint-fixture: expected $want platformaudit findings, got $n"; exit 1; }
echo "lint-fixture: ok, $n platformaudit findings"

# workflowcheck (D-3-23): exactly the 1 planted map range in workflow code.
code=0; out=$(GOFLAGS=-tags=lintfixture sh scripts/ci/workflowcheck.sh ./internal/platform/lintfixture/ 2>&1) || code=$?
echo "$out"
n=$(echo "$out" | grep -c "is non-deterministic, reason: iterates over map$" || true)
test "$n" -eq 1 || { echo "lint-fixture: expected 1 workflowcheck finding, got $n"; exit 1; }
echo "$out" | grep -q "workflowmaprange.go:.*MapOrderWorkflow is non-deterministic" || { echo "lint-fixture: the planted map range was not reported"; exit 1; }
echo "lint-fixture: ok, $n workflowcheck finding"

# ADR-002-E1: api.go carries one line-scoped waiver, not a file exclusion, so
# the raw http.Client ban must still fire in that very file. Append a raw
# client use to a copy-restored api.go and expect exactly that finding.
api=internal/server/api.go
bak=$(mktemp)
cp "$api" "$bak"
trap 'cp "$bak" "$api"; rm -f "$bak"' EXIT
printf '
// LintFixtureRawClient exists only while lint-fixture.sh runs.
func LintFixtureRawClient() *http.Client { return http.DefaultClient }
' >> "$api"
grep -q '"net/http"' "$api" || sed -i '0,/^import (/s//import (\n\t"net\/http"/' "$api"
code=0; out=$(${GOLANGCI_LINT:-golangci-lint} run ./internal/server/ 2>&1) || code=$?
echo "$out"
echo "$out" | grep -q "api.go:.*use telemetry.NewOutboundClient" || { echo "lint-fixture: the http.Client ban did not fire in $api"; exit 1; }
echo "lint-fixture: ok, http.Client ban fires in $api"
