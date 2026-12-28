.PHONY: check-coverage

# The coverage gate (TICK-518): merges the unit profile (make test,
# coverage.out) and the integration profile against a real PostgreSQL (make
# test-integration, coverage-integration.out), drops the files listed in
# tools/ci/coverage-exclude.txt (each with its reason), and fails when the
# total is below COVERAGE_MIN percent, listing the 20 worst-covered packages.
# It writes the merged profile (coverage-total.out) and coverage.html even
# when it fails. COVERAGE_REPORT_ONLY=1 prints the gap and exits 0 (local
# use; CI enforces since the total reached the minimum, TICK-518).
# Run make test and make test-integration first; on a laptop without Docker,
# COVERAGE_PROFILES=coverage.out checks the unit half alone.
# -mains: a package tree excluded as a test-only helper must not be imported
# by any cmd/* binary (TICK-518 condition); that fails even report-only.
COVERAGE_MIN ?= 95
# coverage-integration-solo*.out: the integration-solo jobs' profiles
# (NAVA_IT_PART=solo-1 and solo-2, TICK-1890), merged when present; a full local run writes only the first.
COVERAGE_PROFILES ?= coverage.out coverage-integration.out $(wildcard coverage-integration-solo*.out)
COVERAGE_REPORT_ONLY ?=
check-coverage:
	@status=0; \
	go run ./tools/ci/coverage check -min $(COVERAGE_MIN) -exclude tools/ci/coverage-exclude.txt -mains ./cmd/... \
		-o coverage-total.out $(if $(COVERAGE_REPORT_ONLY),-report-only -all) $(COVERAGE_PROFILES) || status=$$?; \
	if [ -f coverage-total.out ]; then go tool cover -html=coverage-total.out -o coverage.html || status=2; fi; \
	exit $$status
