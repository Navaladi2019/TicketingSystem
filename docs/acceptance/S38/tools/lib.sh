# The S38 kit's helpers (scripts/acceptance/s38.sh), on top of S78's (sign-in, API calls, psql_su,
# wait_for, eq). Source it from the repository root with the stack up.
. docs/acceptance/S78/tools/lib.sh
die() { echo "s38: $*" >&2; exit 2; }
TYPE=s38_ticket_$RUN
PREFIX=A$(printf %s "$RUN" | cut -c1-5 | tr 0-9a-f A-P)
# Every text that must not reach Temporal has this word: the ticket's title, the agent's prompt, and what
# the model says and passes to its tools.
SECRET=kitsecret$RUN
TRIED=$tmp/runs # "<workflow id>" of every run of the kit, one in each line
: >"$TRIED"

setup() {
	curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start the stack first"
	running=$(docker inspect -f '{{.Config.Image}}' "$(dc ps -q nava-worker)") || die "nava-worker is not a running compose service"
	case $running in
	nava/nava-worker-agentkit:*) ;;
	*) die "nava-worker runs $running, whose agents can do nothing: start the stack with docs/acceptance/S38/compose.kit.yaml (make acceptance-s38)" ;;
	esac
	NAVA_IMAGE_TAG=${running##*:}
	export NAVA_IMAGE_TAG
	sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
	# The realm has no tenant B admin: S18's kit adds one (idempotent), and one group sync makes it known.
	node docs/acceptance/S18/tools/kit.mjs admin-b >/dev/null || die "could not seed admin@tenant-b.test"
	dc run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "the group sync failed"
	# The Temporal UI answers history requests; it publishes no port, so the kit asks from inside it.
	dc --profile operator up -d --no-deps --wait --wait-timeout 180 temporal-ui >/dev/null 2>&1 || die "could not start temporal-ui"
	# The helper that decides runs in fake-model's container, which reaches the database and is never killed.
	CGO_ENABLED=0 GOOS=linux GOARCH=$(docker version -f '{{.Server.Arch}}') go build -o "$tmp/decide" docs/acceptance/S38/decide/main.go || die "could not build the helper decide"
	dc exec -T fake-model sh -c 'cat >/tmp/decide && chmod 755 /tmp/decide' <"$tmp/decide" || die "could not copy the helper decide"
	# One row for each change that the test action really makes. No unique key: a second one would show.
	psql_su "CREATE TABLE IF NOT EXISTS s38_effect (id uuid PRIMARY KEY DEFAULT gen_random_uuid(), tenant_id uuid NOT NULL, run_id uuid NOT NULL, call_no int NOT NULL, made_at timestamptz NOT NULL DEFAULT now());
		GRANT INSERT ON s38_effect TO nava_worker" || die "could not create s38_effect"
	sign_in
}

# admin_of <tenant>: that tenant's administrator's token
admin_of() { if [ "$1" = "$A" ]; then echo "$ADMIN"; else echo "$ADMIN_B"; fi; }

# make_tenant <tenant>: AI switched on with a model for "triage", a ticket type, two agents (version 1 may
# propose once, version 2 twice) and one workflow for each.
make_tenant() {
	t=$(admin_of "$1")
	[ "$(call "$t" GET /api/v1/me)" = 200 ] || die "me: $(cat "$tmp/body")"
	[ "$(json "$tmp/body" j.tenant_id)" = "$1" ] || die "the admin is not in tenant $1: $(cat "$tmp/body")"
	me=$(json "$tmp/body" j.user_id)
	[ "$(call "$t" GET /api/v1/ai/settings)" = 200 ] || die "read the AI settings: $(cat "$tmp/body")"
	[ "$(call "$t" PUT /api/v1/ai/settings '{"opt_in":true,"residency":null,"turn_text_retention_days":30}' "W/\"$(json "$tmp/body" j.version)\"")" = 200 ] || die "switch AI on: $(cat "$tmp/body")"
	if [ "$(psql_su "SELECT count(*) FROM ai_model_config WHERE tenant_id = '$1' AND role = 'triage' AND state = 'active'")" = 0 ]; then
		[ "$(call "$t" POST /api/v1/ai/models '{"role":"triage","installation_model":"standard"}')" = 201 ] || die "choose a model: $(cat "$tmp/body")"
	fi
	def='{"schema":{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["title"],"properties":{"title":{"type":"string","minLength":1},"state":{"type":"string","enum":["open","closed"]},"flow":{"type":"string","enum":["once","twice"]},"path":{"type":"string","enum":["next","rejected","timeout","error"]}}},"fixed_columns":{"state":"state"},"states":{"initial":"open","states":["open","closed"],"transitions":[{"from":"open","to":"closed"}]}}'
	[ "$(call "$t" POST /api/v1/entity-types "{\"key\":\"$TYPE\",\"name\":\"S38 ticket $RUN\",\"number_prefix\":\"$PREFIX\",\"definition\":$def}")" = 201 ] || die "create the type: $(cat "$tmp/body")"
	[ "$(call "$t" PUT "/api/v1/entity-types/$TYPE/access" "{\"rules\":[{\"id\":\"s38-admin\",\"ops\":[\"read\",\"write\"],\"who\":{\"users\":[\"$me\"]}}],\"masks\":[]}" 'W/"0"')" = 200 ] || die "publish the type's access: $(cat "$tmp/body")"
	load_workflow "$1" once 1
	load_workflow "$1" twice 2
}

trigger() { printf '"trigger":{"on":"record.created","entity":"%s","when":{"field":{"path":"/flow","op":"eq","value":"%s"}}}' "$TYPE" "$1"; }
# ai_workflow <flow> <agent version>: the AI step, and after each way out a step that writes its name to the ticket.
ai_workflow() {
	printf '{"format":"nava.workflow/v1",%s,"start":"ai","steps":[{"key":"ai","type":"agent","agent":{"key":"%s","version":%s},"apply":{"actions":["kit_change"]},"next":"next","on_rejected":"rejected","on_timeout":"timeout","on_error":"error"},' "$(trigger "$1")" "$AGENT" "$2"
	for p in next rejected timeout error; do printf '{"key":"%s","type":"update_record","set":{"path":"%s"},"next":"done"},' "$p" "$p"; done
	printf '{"key":"done","type":"end"}]}'
}
AGENT=s38_$RUN
# load_workflow <tenant> <flow> <max_proposals>: publishes a workflow with no AI step, as the API allows, then puts
# the one with the AI step in its place in the database. Agents have no API yet, so their row is written too.
load_workflow() {
	key=s38_$2_$RUN
	[ "$(publish "$(admin_of "$1")" "$key" "{\"format\":\"nava.workflow/v1\",$(trigger "$2"),\"start\":\"done\",\"steps\":[{\"key\":\"done\",\"type\":\"end\"}]}")" = 201 ] || die "publish $key: $(cat "$tmp/body")"
	psql_su "SET session_replication_role = replica;
		INSERT INTO agent_version (tenant_id, agent_key, version, source, spec) VALUES ('$1', '$AGENT', $3, 'platform',
			'{\"model_role\":\"triage\",\"prompt\":\"Help with the ticket. $SECRET\",\"tools\":[\"kit_read\"],\"max_proposals\":$3}');
		UPDATE workflow_definition_versions v SET body = b.t::json, body_sha256 = sha256(convert_to(b.t, 'UTF8')),
			step_ids = (SELECT jsonb_object_agg(k, gen_random_uuid()) FROM unnest(ARRAY['ai','next','rejected','timeout','error','done']) k)
		FROM (SELECT \$def\$$(ai_workflow "$2" "$3")\$def\$::text AS t) b, workflow_definitions d
		WHERE d.tenant_id = '$1' AND d.key = '$key' AND v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version" || die "could not load the workflow $key"
}

# --- the fake model

fake() { dc exec -T fake-model wget -q -O - "http://127.0.0.1:8089/fake/$1" | tr -d '\r\n'; }
# script <JSON array of steps>: what the model answers next, in order. Any other request is refused and noted.
script() {
	printf %s "$1" | dc exec -T fake-model sh -c 'cat >/tmp/s.json && printf "PUT /fake/script HTTP/1.0\r\nContent-Length: %s\r\n\r\n" "$(wc -c </tmp/s.json)" | cat - /tmp/s.json | nc 127.0.0.1 8089' | grep -q ' 204 ' || die "the fake model refused the script $1"
}
ALL_PLAYED='{"remaining":0,"unexpected":[]}'
# The steps. Each one also says what the request before it must end with.
reads() { printf '{"expect":{"last_role":"user","tools":["kit_read","propose_kit_change"]},"reply":{"text":"I look. %s","tool_calls":[{"id":"r1","name":"kit_read","arguments":{"note":"%s"%s}}]}}' "$SECRET" "$SECRET" "${1:-}"; } # [more arguments]
proposes() { printf '{"expect":{"last_role":"tool","last_contains":"%s"},"reply":{"text":"I propose. %s","tool_calls":[{"id":"%s","name":"propose_kit_change","arguments":{"note":"%s"}}]}}' "$1" "$SECRET" "$2" "$SECRET"; } # <in the last tool result> <call id>
says() { printf '{"expect":{"last_role":"tool","last_contains":"%s"},"reply":{"text":"I am done. %s"}}' "$1" "$SECRET"; } # <in the last tool result>

# --- runs

# ticket <tenant> <flow>: creates one and sets TICKET, and RUN_ID and AGENT_ID once the agent has its row.
ticket() {
	[ "$(call "$(admin_of "$1")" POST "/api/v1/records/$TYPE" "{\"data\":{\"title\":\"$SECRET\",\"flow\":\"$2\"}}")" = 201 ] || die "create a ticket: $(cat "$tmp/body")"
	TICKET=$(json "$tmp/body" j.id)
	wait_for 90 "SELECT EXISTS (SELECT 1 FROM agent_run WHERE tenant_id = '$1' AND subject_record_id = '$TICKET')" || die "no agent for the ticket $TICKET after 90 s: $(dc logs --tail 5 nava-worker 2>&1)"
	RUN_ID=$(psql_su "SELECT outbox_id FROM workflow_ref WHERE tenant_id = '$1' AND record_id = '$TICKET' AND kind = 'nava.interpreter'")
	AGENT_ID=$(psql_su "SELECT id FROM agent_run WHERE tenant_id = '$1' AND subject_record_id = '$TICKET'")
	printf '%s\n' "t:$1:nava.interpreter:$RUN_ID" "t:$1:nava.agent:$AGENT_ID" >>"$TRIED"
}
# A dead worker's task is given up after 5 to 135 seconds (docs/architecture/agent-host.md), so these wait for 200.
waits() { # waits until the agent has an open suggestion, and sets SUGGESTION
	wait_for 200 "SELECT EXISTS (SELECT 1 FROM ai_suggestion WHERE run_id = '$AGENT_ID' AND status = 'pending')" || die "the agent $AGENT_ID proposed nothing in 200 s: $(state), $(fake report)"
	SUGGESTION=$(psql_su "SELECT id FROM ai_suggestion WHERE run_id = '$AGENT_ID' AND status = 'pending'")
}
ends() { wait_for 200 "SELECT closed_at IS NOT NULL FROM workflow_ref WHERE outbox_id = '$RUN_ID'" || fail "$1: the workflow did not end in 200 s: $(state)"; } # <check>
# state: "<agent's status> <its way out> applied:<n> | <the workflow's outcome> | <path on the ticket> | changes:<rows of s38_effect>"
state() {
	psql_su "SELECT concat_ws(' ', a.status, coalesce(a.exit, '-'), 'applied:' || coalesce(a.applied_count::text, '-'), '|', coalesce(w.outcome, 'open'), '|',
			coalesce(r.data->>'path', '-'), '|', 'changes:' || (SELECT count(*) FROM s38_effect e WHERE e.run_id = a.id))
		FROM agent_run a JOIN workflow_ref w ON w.tenant_id = a.tenant_id AND w.outbox_id = '$RUN_ID' JOIN records r ON r.tenant_id = a.tenant_id AND r.id = a.subject_record_id WHERE a.id = '$AGENT_ID'"
}
APPLIED="succeeded next applied:1 | completed | next | changes:1"
REJECTED="succeeded on_rejected applied:0 | completed | rejected | changes:0"
turns() { psql_su "SELECT count(*) FROM agent_turn WHERE run_id = '$AGENT_ID'"; }
# decide <tenant> <accept|reject>: the kit's helper on SUGGESTION
decide() {
	by=$(psql_su "SELECT published_by FROM workflow_definition_versions v JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id WHERE d.tenant_id = '$1' AND d.key = 's38_once_$RUN'")
	dc exec -T -e S38_APP_DATABASE_URL="postgres://nava_app:${NAVA_APP_DB_PASSWORD:-dev-only-app}@pgbouncer:5432/nava?sslmode=disable" fake-model /tmp/decide "$1" "$SUGGESTION" "$2" "$by" 2>&1 | tr -d '\r'
}

# --- Temporal

# history <workflow id>: its history into $tmp/history.json
history() {
	dc exec -T temporal-ui wget -q -O - "http://127.0.0.1:8080/api/v1/namespaces/nava/workflows/$(printf %s "$1" | sed 's/:/%3A/g')/history" </dev/null >"$tmp/history.json" 2>"$tmp/history.err"
}
# running <activity>: whether the agent's last event is that it scheduled this activity
running() { history "t:$1:nava.agent:$AGENT_ID" && [ "$(json "$tmp/history.json" '(j.history ?? j).events.at(-1).activityTaskScheduledEventAttributes?.activityType?.name ?? "-"')" = "$2" ]; } # <tenant> <activity>
wait_running() {
	end=$(($(date +%s) + 60))
	until running "$1" "$2"; do [ "$(date +%s)" -lt "$end" ] || die "the agent did not get to $2 in 60 s"; done
}

# --- the crash

kill_worker() { docker kill "$(dc ps -q nava-worker)" >/dev/null || die "could not kill nava-worker"; } # SIGKILL: it can't tell anybody
start_worker() { dc up -d --no-deps --no-build --wait --wait-timeout 180 nava-worker >/dev/null 2>&1 || die "could not start nava-worker"; }
