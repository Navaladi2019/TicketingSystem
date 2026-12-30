# The S90 kit's helpers (scripts/acceptance/s90.sh), on top of S78's (psql_su, wait_for, eq, die).
# Source it from the repository root with the stack up. Names must agree with
# docs/acceptance/guide/build/kits_s90.py.
. docs/acceptance/S78/tools/lib.sh
die() { echo "s90: $*" >&2; exit 2; }

setup() {
	curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start the stack first"
	running=$(docker inspect -f '{{.Config.Image}}' "$(dc ps -q nava-worker)") || die "nava-worker is not a running compose service"
	NAVA_IMAGE_TAG=${running##*:}
	export NAVA_IMAGE_TAG
	sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
	# The realm has one admin of tenant A and none of tenant B: S53's kit adds both that are missing
	# (idempotent), and one group sync makes them known.
	node docs/acceptance/S53/tools/setup.mjs users >/dev/null || die "could not seed admin2@tenant-a.test and admin@tenant-b.test"
	dc run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "the group sync failed"
}

wf() { echo "s90k_$1_$RUN"; } # <name>: the workflow's key
# ticket <tenant> <name>: the record's id
ticket() { psql_su "SELECT id FROM records WHERE tenant_id = '$1' AND data->>'title' = 'S90 $RUN $2'"; }
# starts <tenant> <record>: how many workflow starts were ever booked for it, and how many runs it has: "starts|runs"
starts() { psql_su "SELECT (SELECT count(*) FROM outbox WHERE kind = 'nava.interpreter' AND payload->>'record_id' = '$2') || '|' || (SELECT count(*) FROM workflow_ref WHERE tenant_id = '$1' AND record_id = '$2')"; }
wait_closed() { wait_for 90 "SELECT EXISTS (SELECT 1 FROM workflow_ref WHERE tenant_id = '$A' AND record_id = '$1' AND closed_at IS NOT NULL)" || fail "the run on ticket $1 did not close within 90 s"; } # <record>
# ended <record>: "<workflow> <version> <outcome> <type of the saved step> <its result in the published body>"
ended() {
	psql_su "SELECT d.key || ' ' || v.version || ' ' || coalesce(w.outcome, 'none') || ' ' || (b.step->>'type') || ' ' || coalesce(b.step->>'result', 'none')
		FROM workflow_ref w
		JOIN workflow_definition_versions v ON v.tenant_id = w.tenant_id AND v.id = w.definition_version_id
		JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id
		JOIN LATERAL jsonb_each_text(v.step_ids) s ON s.value = w.step_id::text
		JOIN LATERAL jsonb_array_elements(v.body::jsonb->'steps') AS b(step) ON b.step->>'key' = s.key
		WHERE w.tenant_id = '$A' AND w.record_id = '$1'"
}
# stored <tenant> <workflow>: "<versions>|<current version>|<drafts>|<on>"; "0||0|" for a key nobody has
stored() {
	psql_su "SELECT (SELECT count(*) FROM workflow_definition_versions v JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id WHERE d.tenant_id = '$1' AND d.key = '$2')
		|| '|' || coalesce((SELECT current_version::text FROM workflow_definitions WHERE tenant_id = '$1' AND key = '$2'), '')
		|| '|' || (SELECT count(*) FROM workflow_drafts WHERE tenant_id = '$1' AND key = '$2')
		|| '|' || coalesce((SELECT enabled::text FROM workflow_definitions WHERE tenant_id = '$1' AND key = '$2'), '')"
}
