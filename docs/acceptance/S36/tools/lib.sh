# The S36 kit's helpers (scripts/acceptance/s36.sh), on top of S78's (sign-in, API calls, psql_su,
# wait_for, eq). Source it from the repository root with the stack up.
. docs/acceptance/S78/tools/lib.sh
die() { echo "s36: $*" >&2; exit 2; }
TYPE=s36_incident_$RUN
PREFIX=T$(printf %s "$RUN" | cut -c1-5 | tr 0-9a-f A-P)
SIGNAL=nava.interpreter.signal

setup() {
	curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start the stack first"
	running=$(docker inspect -f '{{.Config.Image}}' "$(dc ps -q nava-worker)") || die "nava-worker is not a running compose service"
	NAVA_IMAGE_TAG=${running##*:}
	export NAVA_IMAGE_TAG
	sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
	# The realm has no tenant B admin: S18's kit adds one (idempotent), and one group sync makes it known.
	node docs/acceptance/S18/tools/kit.mjs admin-b >/dev/null || die "could not seed admin@tenant-b.test"
	dc run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "the group sync failed"
	# The Temporal UI answers history requests; it publishes no port, so the kit asks from inside it.
	dc --profile operator up -d --no-deps --wait --wait-timeout 180 temporal-ui >/dev/null 2>&1 || die "could not start temporal-ui"
	sign_in
}

# make_incident_type <token> <tenant>: "flow" picks the workflow that starts for an incident.
make_incident_type() {
	[ "$(call "$1" GET /api/v1/me)" = 200 ] || die "me: $(cat "$tmp/body")"
	[ "$(json "$tmp/body" j.tenant_id)" = "$2" ] || die "the admin is not in tenant $2: $(cat "$tmp/body")"
	me=$(json "$tmp/body" j.user_id)
	def='{"schema":{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["title"],"properties":{"title":{"type":"string","minLength":1},"state":{"type":"string","enum":["open","closed"]},"flow":{"type":"string","enum":["none","waits","fails"]},"result":{"type":"string","enum":["ok"]}}},"fixed_columns":{"state":"state"},"states":{"initial":"open","states":["open","closed"],"transitions":[{"from":"open","to":"closed"}]}}'
	[ "$(call "$1" POST /api/v1/entity-types "{\"key\":\"$TYPE\",\"name\":\"S36 incident $RUN\",\"number_prefix\":\"$PREFIX\",\"definition\":$def}")" = 201 ] || die "create the type: $(cat "$tmp/body")"
	[ "$(call "$1" PUT "/api/v1/entity-types/$TYPE/access" "{\"rules\":[{\"id\":\"s36-admin\",\"ops\":[\"read\",\"write\"],\"who\":{\"users\":[\"$me\"]}}],\"masks\":[]}" 'W/"0"')" = 200 ] || die "publish the type's access: $(cat "$tmp/body")"
}

trigger() { printf '"trigger":{"on":"record.created","entity":"%s","when":{"field":{"path":"/flow","op":"eq","value":"%s"}}}' "$TYPE" "$1"; }
wait_step() { printf '{"key":"%s","type":"wait_signal","name":"record_changed","timeout":"P1D","on_timeout":"done","next":"%s"}' "$1" "$2"; }
# waits_workflow: waits for a save three times, then ends. It writes nothing.
waits_workflow() { printf '{"format":"nava.workflow/v1",%s,"start":"wait1","steps":[%s,%s,%s,{"key":"done","type":"end"}]}' "$(trigger waits)" "$(wait_step wait1 wait2)" "$(wait_step wait2 wait3)" "$(wait_step wait3 done)"; }
# fails_workflow: after one save it writes a value that the type's enum does not have.
fails_workflow() { printf '{"format":"nava.workflow/v1",%s,"start":"wait1","steps":[%s,{"key":"bad","type":"update_record","set":{"result":"not-in-the-list"},"next":"done"},{"key":"done","type":"end"}]}' "$(trigger fails)" "$(wait_step wait1 bad)"; }

incident() { # <token> <flow>: prints the new record's id
	[ "$(call "$1" POST "/api/v1/records/$TYPE" "{\"data\":{\"title\":\"S36 $RUN\",\"flow\":\"$2\"}}")" = 201 ] || die "create an incident: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}
# save <token> <record> <version it is at> <title>: prints the status
save() { call "$1" PATCH "/api/v1/records/$TYPE/$2" "{\"data\":{\"title\":\"$4\"}}" "W/\"$3\"" application/merge-patch+json; }
# save_three <token> <record>: three saves of a record at version 1 in one curl call; prints the statuses
save_three() {
	url="$CORE/api/v1/records/$TYPE/$2"
	auth="Authorization: Bearer $1"
	set --
	for v in 1 2 3; do
		[ "$v" = 1 ] || set -- "$@" --next
		set -- "$@" -sS -o /dev/null -w '%{http_code} ' -X PATCH -H "$auth" -H 'Content-Type: application/merge-patch+json' \
			-H "Idempotency-Key: s36-$RUN-$(rand 8)" -H "If-Match: W/\"$v\"" --data "{\"data\":{\"title\":\"save $v\"}}" "$url"
	done
	curl "$@" | sed 's/ $//'
}

run_of() { psql_su "SELECT outbox_id FROM workflow_ref WHERE tenant_id = '$1' AND record_id = '$2' AND kind = 'nava.interpreter'"; } # <tenant> <record>
wait_waiting() { wait_for 90 "SELECT record_changed_signal_id IS NOT NULL FROM workflow_ref WHERE outbox_id = '$1'" || die "run $1 does not wait on record_changed after 90 s"; }
wait_closed() { wait_for 90 "SELECT closed_at IS NOT NULL FROM workflow_ref WHERE outbox_id = '$1'" || fail "run $1 did not close within 90 s"; }
# position <run>: "<key of the step it is on> <number of the last signal it took>"
position() {
	psql_su "SELECT s.key || ' ' || w.signal_taken_seq FROM workflow_ref w
		JOIN workflow_definition_versions v ON v.tenant_id = w.tenant_id AND v.id = w.definition_version_id, jsonb_each_text(v.step_ids) s
		WHERE w.outbox_id = '$1' AND s.value = w.step_id::text"
}
wait_step_is() { # <run> <step key>: eq or fail reports it afterwards
	wait_for 90 "SELECT EXISTS (SELECT 1 FROM workflow_ref w JOIN workflow_definition_versions v ON v.tenant_id = w.tenant_id AND v.id = w.definition_version_id
		WHERE w.outbox_id = '$1' AND w.step_id = (v.step_ids->>'$2')::uuid)" || fail "run $1 did not reach the step $2 within 90 s"
}
signals() { psql_su "SELECT count(*) FROM outbox WHERE target_key = 'nava.interpreter:$1' AND kind = '$SIGNAL'"; } # <run>
undelivered() { psql_su "SELECT count(*) FROM outbox WHERE (id = '$1' OR target_key = 'nava.interpreter:$1') AND (dead_at IS NOT NULL OR dispatched_at IS NULL)"; } # <run>
relay() { # <stop|start>
	case $1 in
	stop) dc stop nava-relay >/dev/null 2>&1 || die "could not stop nava-relay" ;;
	start) dc start nava-relay >/dev/null 2>&1 || die "could not start nava-relay" ;;
	esac
}

# direct_signal <tenant> <run>: a signal of a producer that does not touch the ticket, as S38's AI
# answers will be: the next number under the lock of the run's row. Prints its id.
direct_signal() {
	psql_su "WITH r AS (UPDATE workflow_ref SET signal_seq = signal_seq + 1 WHERE tenant_id = '$1' AND outbox_id = '$2' AND closed_at IS NULL RETURNING signal_seq),
	s AS (SELECT o.causation_id, v.step_ids->>'signal:record_changed' AS signal FROM outbox o
		JOIN workflow_definition_versions v ON v.tenant_id = o.tenant_id AND v.id = (o.payload->>'definition_version_id')::uuid WHERE o.tenant_id = '$1' AND o.id = '$2'),
	n AS (SELECT gen_random_uuid() AS id),
	o AS (INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq, causation_id, causation_depth, payload)
		SELECT n.id, '$1', '$SIGNAL', 1, 's36:' || n.id, 'nava.interpreter:$2', r.signal_seq, s.causation_id, 0, jsonb_build_object('signal', s.signal) FROM n, r, s RETURNING id, causation_id),
	c AS (INSERT INTO workflow_cause (tenant_id, outbox_id, ref_outbox_id, causation_origin_id, causation_depth) SELECT '$1', id, '$2', causation_id, 0 FROM o)
	SELECT id FROM o"
}

# wakes <tenant> <run>: the outbox ids of the signals in the run's Temporal history, in the order it received them.
wakes() {
	dc exec -T temporal-ui wget -q -O - "http://127.0.0.1:8080/api/v1/namespaces/nava/workflows/t%3A$1%3Anava.interpreter%3A$2/history" >"$tmp/history.json" 2>"$tmp/history.err" ||
		{ echo "no history: $(head -c 200 "$tmp/history.err")"; return 0; }
	json "$tmp/history.json" '(j.history ?? j).events.map(e => e.workflowExecutionSignaledEventAttributes).filter(Boolean).map(a => JSON.parse(Buffer.from(a.input.payloads[0].data, "base64").toString()).outbox_id).join(" ")'
}
