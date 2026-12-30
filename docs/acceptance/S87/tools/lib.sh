# The S87 kit's helpers (scripts/acceptance/s87.sh), on top of S90's (setup, stored, starts, wait_closed) and S78's
# (call, token, psql_su, wait_for, eq). Source it from the repository root with the stack up.
. docs/acceptance/S90/tools/lib.sh
die() { echo "s87: $*" >&2; exit 2; }

# A check's ticket type and workflow are both called "S87 <check> <run>"; the type's key is s87_<check>_<run>.
type_of() { echo "s87_$1_$RUN"; }
# published <check>: the keys of the workflows with a published version for that check's type
published() {
	psql_su "SELECT DISTINCT d.key FROM workflow_definitions d
		JOIN workflow_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id
		JOIN entity_definitions e ON e.tenant_id = v.tenant_id AND e.id = v.trigger_entity_definition_id
		WHERE d.tenant_id = '$A' AND e.key = '$(type_of "$1")'"
}
# drafts <check>: how many drafts there are for that check's type
drafts() { psql_su "SELECT count(*) FROM workflow_drafts WHERE tenant_id = '$A' AND body::jsonb->'trigger'->>'entity' = '$(type_of "$1")'"; }
# raise <check> <title>: a new ticket of priority 3 in no team, as tenant A's administrator; prints its id
raise() {
	[ "$(call "$(token admin@tenant-a.test dev-only-admin-a)" POST "/api/v1/records/$(type_of "$1")" "{\"data\":{\"short_description\":\"S87 $RUN $2\",\"priority\":3,\"state\":\"new\"}}")" = 201 ] || die "could not create a ticket: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}
# steps_of <check>: what its published workflow does, without keys and names (kit.mjs steps)
steps_of() {
	[ "$(call "$(token admin@tenant-a.test dev-only-admin-a)" GET "/api/v1/workflow-definitions/$(published "$1")")" = 200 ] || { echo "no published workflow"; return 0; }
	node docs/acceptance/S87/tools/kit.mjs steps "$tmp/body"
}
# position <record>: "<team>|<priority>|<the run is open>|<type of the step it is at>|<days it still waits>"
position_sql() {
	echo "SELECT coalesce(regexp_replace(g.path, '^.*/', ''), 'none') || '|' || (r.data->>'priority') || '|' || (w.closed_at IS NULL)::text || '|' || (b.step->>'type')
			|| '|' || coalesce(round(extract(epoch FROM w.wait_until - now()) / 86400)::text, 'none')
		FROM records r
		JOIN workflow_ref w ON w.tenant_id = r.tenant_id AND w.record_id = r.id
		JOIN workflow_definition_versions v ON v.tenant_id = w.tenant_id AND v.id = w.definition_version_id
		JOIN LATERAL jsonb_each_text(v.step_ids) s ON s.value = w.step_id::text
		JOIN LATERAL jsonb_array_elements(v.body::jsonb->'steps') AS b(step) ON b.step->>'key' = s.key
		LEFT JOIN groups g ON g.tenant_id = r.tenant_id AND g.id = r.assignment_group_id
		WHERE r.tenant_id = '$A' AND r.id = '$1'"
}
position() { psql_su "$(position_sql "$1")"; }

# kit <label> <tag>: one test of console/e2e/s87-kit.spec.ts. Its own output folder: Playwright empties the folder it
# is given, and the trace of a failed test must outlive the next one.
kit() {
	if (cd console && CONSOLE_URL="$CORE" S87_RUN="$RUN" npx playwright test --project s87-kit --reporter=list --output "test-results/s87-$RUN-${2#@}" --grep "$2"); then pass "$1"; else fail "$1: see the Playwright output above"; fi
}
