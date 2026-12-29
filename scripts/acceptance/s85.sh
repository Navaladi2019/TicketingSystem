#!/bin/sh
# S85 acceptance kit (TICK-1668, ADR-023): the connector registry, and the secret
# store with a key rotation. See docs/acceptance/S85/README.md.
#
# Usage, from the repository root, with a fresh stack up:
#   sh scripts/acceptance/s85.sh             all steps, about 15 minutes
#   sh scripts/acceptance/s85.sh prepare     seed both tenants and store the secrets
#   sh scripts/acceptance/s85.sh open [N]    every secret opens, except N
#   sh scripts/acceptance/s85.sh loop FILE   read them, and replace a third, until FILE exists
#   sh scripts/acceptance/s85.sh renew       replace each one once
#   sh scripts/acceptance/s85.sh attack      delete every wrap, as a stolen nava_rekey login can
#   sh scripts/acceptance/s85.sh swap        put garbage in place of every wrap, as it can too
#   sh scripts/acceptance/s85.sh clean       remove what a killed run left
# The single commands are for a person who follows docs/operator/secret-keys.md by
# hand. The full run takes its rotation and restore commands from that page: each
# block after a `kit:` comment is run as it is written there.
#
# No service may read an encrypted secret yet, so each run makes a login that can,
# s85_kit_reader, and removes it when it ends, however it ends. S85_FAIL=1 fails on
# purpose right after that login exists.
#
# Exit 0 only when every check passes.
set -eu
mode=${1:-all}
cd "$(dirname "$0")/../.."
unset MSYS_NO_PATHCONV
if [ -f .env ]; then set -a; . ./.env; set +a; fi
RUNBOOK=docs/operator/secret-keys.md
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
A=00000000-0000-4000-8000-0000000000a1
B=00000000-0000-4000-8000-0000000000b1
READER=s85_kit_reader
PROJECT=$(docker compose config --format json | node -p 'JSON.parse(require("fs").readFileSync(0,"utf8")).name')
TUNNEL=$PROJECT-s85-tunnel
PG=127.0.0.1:${S85_PG_PORT:-25432}
PG_SERVER=postgres # its name in the compose network
KEYS=${S85_KEYS:-deploy/compose/secret-keys}
tmp=$(mktemp -d)
chmod 700 "$tmp"
: >"$tmp/body"
bad=0
mine=0 # 1 once this run owns the login and the tunnel
dotenv=0 # 1 once this run lets the runbook write .env
loop_pid=
SAVED= # the runbook's copy of the wraps, which it makes in the home folder
where=setup

dc() { MSYS_NO_PATHCONV=1 docker compose "$@"; }
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s85: $*" >&2; exit 1; }
step() { where=$1; echo "== $1"; }
eq() { if [ "$2" = "$3" ]; then pass "$1: $2"; else fail "$1: got $2, want $3"; fi; }
# expect <name> <exit code> <command...>: runs it and compares the exit code.
expect() {
	name=$1 want=$2 got=0
	shift 2
	"$@" || got=$?
	eq "$name, exit code" "$got" "$want"
}
rand() { od -An -N"$1" -tx1 /dev/urandom | tr -d ' \n'; }
json() { node -e 'let v;try{const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));v=eval(process.argv[2])}catch{v="?"}process.stdout.write(typeof v==="string"?v:String(JSON.stringify(v)))' "$1" "$2"; }
# psql_su <sql> [database]
psql_su() { printf '%s\n' "$1" | dc exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -q -At -X -v ON_ERROR_STOP=1 -U pgadmin -d "$1"' sh "${2:-nava}"; }

# --- the kit's login and its way to PostgreSQL ---------------------------------
drop_reader() {
	psql_su 'DROP DATABASE IF EXISTS s85_restore WITH (FORCE)' postgres
	# A full run's own restore. By hand, it is the operator's database.
	[ "$mode" != all ] || psql_su 'DROP DATABASE IF EXISTS wrap_restore WITH (FORCE)' postgres
	if [ "$(psql_su "SELECT count(*) FROM pg_roles WHERE rolname = '$READER'")" = 1 ]; then
		psql_su "DROP OWNED BY $READER; DROP ROLE $READER"
	fi
}
# reader_left: logins, policies and table rights of the kit that still exist.
reader_left() {
	psql_su "SELECT (SELECT count(*) FROM pg_roles WHERE rolname = '$READER') || '|' || (SELECT count(*) FROM pg_policies WHERE policyname LIKE 's85_kit%' OR '$READER' = ANY(roles::text[]))
		|| '|' || (SELECT count(*) FROM information_schema.role_table_grants WHERE grantee = '$READER') || '|' || (SELECT count(*) FROM pg_database WHERE datname = 's85_restore')"
}
make_reader() {
	password=$(rand 24)
	own="tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid"
	psql_su "BEGIN;
		CREATE ROLE $READER LOGIN NOSUPERUSER NOBYPASSRLS NOINHERIT PASSWORD '$password' CONNECTION LIMIT 12;
		GRANT CONNECT ON DATABASE nava TO $READER;
		GRANT USAGE ON SCHEMA public TO $READER;
		GRANT SELECT ON tenant_secret, tenant_secret_key TO $READER;
		CREATE POLICY s85_kit_secret ON tenant_secret FOR SELECT TO $READER USING ($own);
		CREATE POLICY s85_kit_key ON tenant_secret_key FOR SELECT TO $READER USING ($own);
		COMMIT;"
	S85_READER_DATABASE_URL="postgres://$READER:$password@$PG/nava?sslmode=disable"
	S85_APP_DATABASE_URL="postgres://nava_app:${NAVA_APP_DB_PASSWORD:-dev-only-app}@$PG/nava?sslmode=disable"
	export S85_READER_DATABASE_URL S85_APP_DATABASE_URL
}
# PostgreSQL publishes no port, so a container forwards one, on 127.0.0.1 only.
open_tunnel() {
	docker rm -f "$TUNNEL" >/dev/null 2>&1 || true
	MSYS_NO_PATHCONV=1 docker run -d --name "$TUNNEL" --network "${PROJECT}_default" -p "$PG:5432" \
		--entrypoint /usr/local/bin/temporal-server "nava/temporal-server:${NAVA_IMAGE_TAG:-dev}" proxy -listen :5432 -to "$PG_SERVER:5432" >/dev/null
	docker network connect "${PROJECT}_internal" "$TUNNEL"
}
# save_dotenv, restore_dotenv: the runbook writes the new password to .env. A person's
# own file comes back when the run ends.
save_dotenv() {
	if [ -f .env ]; then cp -p .env "$tmp/dotenv"; fi
	was=${NAVA_REKEY_DB_PASSWORD:-}
	dotenv=1
}
restore_dotenv() {
	[ "$dotenv" = 1 ] || return 0
	rm -f .env .env.new
	if [ -f "$tmp/dotenv" ]; then cp -p "$tmp/dotenv" .env; fi
	dotenv=0
	unset NAVA_REKEY_DB_PASSWORD
	[ -z "$was" ] || export NAVA_REKEY_DB_PASSWORD="$was"
	dc run --rm --no-deps -T db-roles >/dev/null 2>&1
}
finish() {
	st=$?
	trap - EXIT
	set +e
	if [ -n "$loop_pid" ]; then : >"$tmp/stop"; wait "$loop_pid"; fi
	if [ "$mine" = 1 ]; then
		drop_reader
		# Not drop_reader's exit code: it is 0 also when PostgreSQL doesn't answer.
		[ "$(reader_left)" = "0|0|0|0" ] || { echo "s85: the login $READER may still exist: run s85.sh clean" >&2; st=1; }
		docker rm -f "$TUNNEL" >/dev/null 2>&1
	fi
	restore_dotenv || { echo "s85: could not set the password of nava_rekey back: run docker compose run --rm --no-deps db-roles" >&2; st=1; }
	[ -z "$SAVED" ] || rm -f "$SAVED"
	rm -rf "$tmp"
	[ "$st" = 0 ] || echo "s85: FAIL in: $where" >&2
	exit "$st"
}
trap finish EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

start() {
	[ "$(reader_left)" = "0|0|0|0" ] || die "another s85.sh is running, or one was killed: wait, or run s85.sh clean"
	mine=1
	open_tunnel
	make_reader
	[ "${S85_FAIL:-0}" = 0 ] || die "failing on purpose (S85_FAIL)"
	go build -o "$tmp/seed" $(ls docs/acceptance/S85/seed/*.go | grep -v _test.go)
}
# seed <command> [flags]: both tenants.
seed() {
	command=$1
	shift
	"$tmp/seed" "$command" -tenants "$A,$B" -keys "$KEYS" "$@"
}
prepare() {
	curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start the stack first"
	sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
	# The realm has no admin of tenant B: S18's kit adds one, and a group sync makes them known.
	node docs/acceptance/S18/tools/kit.mjs admin-b >/dev/null || die "could not add admin@tenant-b.test"
	groupsync
	seed put -count 3
}
groupsync() { dc run --rm --no-deps -T nava-groupsync --once >/dev/null 2>&1 || die "the group sync failed"; }
attack() {
	dc exec -T -e PGPASSWORD="${NAVA_REKEY_DB_PASSWORD:-dev-only-rekey}" postgres \
		psql -X -h 127.0.0.1 -U nava_rekey -d nava -v ON_ERROR_STOP=1 -c 'DELETE FROM tenant_secret_key'
}
# swap: the same login puts garbage in place of every wrap, under the same key ids.
swap() {
	dc exec -T -e PGPASSWORD="${NAVA_REKEY_DB_PASSWORD:-dev-only-rekey}" postgres \
		psql -X -h 127.0.0.1 -U nava_rekey -d nava -v ON_ERROR_STOP=1 <<'SQL'
BEGIN;
SELECT string_agg(format('(%L, %L, %L, %s, decode(repeat(''5a'', %s), ''hex''))', tenant_id, secret_id, kek_id, secret_version, octet_length(wrapped_dek)), ', ') AS garbage
FROM tenant_secret_key \gset
DELETE FROM tenant_secret_key;
INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) VALUES :garbage;
COMMIT;
SQL
}

case $mode in
prepare) start; prepare; exit 0 ;;
open) start; seed open -locked "${2:-0}"; exit 0 ;;
loop) [ -n "${2:-}" ] || die "loop needs the file that ends it"; start; seed loop -stop "$2"; exit 0 ;;
renew) start; seed renew; exit 0 ;;
attack) attack; exit 0 ;;
swap) swap; exit 0 ;;
clean) mine=1; drop_reader; docker rm -f "$TUNNEL" >/dev/null 2>&1 || true; exit 0 ;;
all) ;;
*) die "usage: s85.sh [prepare|open [N]|loop FILE|renew|attack|swap|clean]" ;;
esac

# --- the full run ---------------------------------------------------------------
# block <name>: the runbook's commands after `<!-- kit: name -->`.
block() {
	awk -v want="<!-- kit: $1 -->" '$0 == want { on = 1; next } on && /^```sh$/ { body = 1; next } on && /^```$/ { exit } on && body' "$RUNBOOK" >"$tmp/block"
	[ -s "$tmp/block" ] || die "$RUNBOOK has no block $1"
}
# runbook <name>: runs that block in this shell, so its variables stay.
runbook() {
	block "$1"
	echo "-- runbook: $1"
	. "$tmp/block"
}
# runbook_code <name>: the same, and its exit code goes to $code.
runbook_code() {
	block "$1"
	echo "-- runbook: $1"
	set +e # dash ends the script at a failure in a sourced file, also before ||
	. "$tmp/block"
	code=$?
	set -e
}
token() { # <username> <password>
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" -o "$tmp/tok.json" || die "no token for $1 from $KC"
	json "$tmp/tok.json" j.access_token
}
sign_in() { # tokens live 300 s
	ADMIN=$(token admin@tenant-a.test dev-only-admin-a)
	ADMIN_B=$(token admin@tenant-b.test dev-only-admin-b)
	ALICE=$(token alice@tenant-a.test dev-only-alice)
}
# call <token> <method> <path> [body] [If-Match]: the answer in $tmp/body, prints the status.
call() {
	set -- "$@" "" ""
	curl -sS -o "$tmp/body" -D "$tmp/headers" -w '%{http_code}' -X "$2" -H "Authorization: Bearer $1" -H 'Content-Type: application/json' \
		-H "Idempotency-Key: s85-$(rand 12)" ${5:+-H "If-Match: $5"} ${4:+--data "$4"} "$CORE$3"
}
ON='{"enabled":true,"adapter_version":1,"config":{}}'
HOOK=/api/v1/adapters/webhook.generic
# hook: how the last list shows webhook.generic: [enabled, adapter_version, version].
hook() { json "$tmp/body" 'j.items.filter(i=>i.key==="webhook.generic").map(i=>[i.enabled,i.adapter_version,i.version])[0] ?? "missing"'; }
adapter_rows() { psql_su "SELECT (SELECT count(*) FROM tenant_adapter) || '|' || (SELECT coalesce(max(version), 0) FROM tenant_adapter) || '|' || (SELECT count(*) FROM audit_log WHERE subject_type = 'tenant_adapter')"; }
# refused <name> <status> <code> <token> <path> <body> <If-Match>
refused() {
	eq "$1" "$(call "$4" PUT "$5" "$6" "$7") $(json "$tmp/body" j.code)" "$2 $3"
}
# kek_ids <pair>: the key ids that the pair's wraps are locked with.
kek_ids() { psql_su "SELECT string_agg(DISTINCT kek_id, ' ') FROM tenant_secret_key WHERE kek_id LIKE '$1:%'"; }
wraps_per_secret() { psql_su "SELECT count(*) = (SELECT count(*) FROM tenant_secret) FROM tenant_secret_key"; }
audit_secrets() { psql_su "SELECT count(*) FROM audit_log WHERE subject_type = 'tenant_secret'"; }

# changed <command>: how many wraps the runs of that command changed for the key $NEW.
changed() { grep "\"command\":\"$1\"" "$LOG" | grep -F "$NEW" | sed -n 's/.*"changed":\([0-9]*\).*/\1/p' | awk '{ n += $1 } END { print n + 0 }'; }
# rotate <pair>: the runbook's seven steps, as written.
rotate() {
	PAIR=$1
	runbook functions
	runbook step0
	runbook step1
	# On Windows the mode means nothing.
	[ "$(uname -s)" != Linux ] || eq "$PAIR, step 1: only the operator can open the new files" \
		"$(stat -c %a "$KEYS/new" "$KEYS/new/$PAIR-private.pem" "$OFFLINE_1/$PAIR-${NEW##*:}-private.pem" "$OFFLINE_2/$PAIR-${NEW##*:}-private.pem" | tr '\n' ' ')" "700 600 600 600 "
	eq "$PAIR: the offline copies" "$(cat "$OFFLINE_1"/*"${NEW##*:}"* | cksum)" "$(cat "$OFFLINE_2"/*"${NEW##*:}"* | cksum)"
	runbook step2
	eq "$PAIR, step 2: keys in the private file" "$(kek "$KEYS/$PAIR-private.pem" | tr '\n' ' ')" "$OLD $NEW "
	runbook step3
	tries=1
	runbook_code step4
	while [ "$code" = 3 ] && [ "$tries" -lt 5 ]; do # as the runbook says for a skipped secret
		tries=$((tries + 1))
		runbook_code step4
	done
	eq "$PAIR, step 4: rekey, exit code" "$code" 0
	# The loop leaves 4 secrets of each pair alone; the others may have a new wrap already.
	eq "$PAIR, step 4: it added a wrap to each secret that nobody replaced" "$([ "$(changed rekey)" -ge 4 ] && echo yes || echo "no, $(changed rekey)")" yes
	expect "$PAIR: status between steps 4 and 5 finds the old key" 4 secrets nava-secrets status --expect "$NEW" --expect "$OTHER"
	tries=1
	runbook_code step5
	while [ "$code" = 3 ] && [ "$tries" -lt 5 ]; do
		tries=$((tries + 1))
		runbook_code step5
	done
	eq "$PAIR, step 5: drop, exit code" "$code" 0
	eq "$PAIR, step 5: it deleted their old wraps" "$([ "$(changed drop)" -ge 4 ] && echo yes || echo "no, $(changed drop)")" yes
	runbook step6
	runbook step7 # without the day between
	pass "$PAIR: the seven steps, status ends with 0"
	eq "$PAIR: every wrap is under the new key" "$(kek_ids "$PAIR")" "$NEW"
	eq "$PAIR: the private file holds the new key alone" "$(kek "$KEYS/$PAIR-private.pem")" "$NEW"
}

step "setup: both tenants, and three secrets of each kind for each"
start
prepare
sign_in
eq "setup: every secret opens, and no other tenant finds it" "$(seed open >"$tmp/out" && echo yes || echo no)" yes
cat "$tmp/out"
go test -count=1 docs/acceptance/S85/seed/*.go >"$tmp/out" 2>&1 && pass "setup: the seed program's tests" || { cat "$tmp/out"; fail "setup: the seed program's tests"; }

step "step 1: the admin of tenant A switches a connector on"
eq "step 1: A's admin lists the connectors" "$(call "$ADMIN" GET /api/v1/adapters)" 200
eq "step 1: webhook.generic is there and off" "$(hook)" "[false,1,0]"
eq "step 1: A's admin switches it on, version 1" "$(call "$ADMIN" PUT "$HOOK" "$ON" 'W/"0"')" 200
eq "step 1: the answer" "$(json "$tmp/body" '[j.enabled,j.adapter_version,j.version]')" "[true,1,1]"
eq "step 1: B's admin lists the connectors" "$(call "$ADMIN_B" GET /api/v1/adapters)" 200
eq "step 1: B's is still off" "$(hook)" "[false,1,0]"
eq "step 1: Alice, not an admin, lists them" "$(call "$ALICE" GET /api/v1/adapters) $(json "$tmp/body" j.code)" "403 forbidden"
refused "step 1: Alice switches it on" 403 forbidden "$ALICE" "$HOOK" "$ON" 'W/"1"'

echo "-- an app: kit-backend of tenant Kit A"
sh scripts/acceptance/embedding-tenants.sh >"$tmp/kit-tenants" 2>"$tmp/out" || { cat "$tmp/out" >&2; die "embedding-tenants.sh failed"; }
KIT_A=$(sed -n 1p "$tmp/kit-tenants" | sed 's/.*"tenant_id":"\([^"]*\)".*/\1/')
node docs/acceptance/S24/tools/kit.mjs group "$KIT_A" >/dev/null || die "could not make kit-backend's group"
groupsync
node docs/acceptance/S24/tools/kit.mjs register "$tmp" "$KIT_A" "$tmp/app-secret" >/dev/null || die "could not register kit-backend"
groupsync
node docs/acceptance/S85/tools/kit.mjs password admin@kit-a.test dev-only-kit-a || die "could not give admin@kit-a.test a password"
KIT_ADMIN=$(token admin@kit-a.test dev-only-kit-a)
[ "$(call "$KIT_ADMIN" PUT /api/v1/embedding-clients/kit-backend '{"state":"enabled","allowed_origins":[]}' 'W/"0"')" = 200 ] || die "could not enable kit-backend: $(cat "$tmp/body")"
curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=client_credentials -d client_id=kit-backend \
	--data-urlencode "client_secret=$(tr -d '\r\n' <"$tmp/app-secret")" -o "$tmp/tok.json" || die "no token for kit-backend"
APP=$(json "$tmp/tok.json" j.access_token)
eq "step 1: the app is signed in to Kit A" "$(call "$APP" GET /api/v1/me) $(json "$tmp/body" j.tenant_id)" "200 $KIT_A"
eq "step 1: the app lists the connectors" "$(call "$APP" GET /api/v1/adapters) $(json "$tmp/body" j.code)" "403 forbidden"
refused "step 1: the app switches one on" 403 forbidden "$APP" "$HOOK" "$ON" 'W/"0"'

step "step 2: refused changes write nothing"
sign_in
rows=$(adapter_rows)
eq "step 2: rows, highest version and audit entries before" "$rows" "1|1|1"
refused "step 2: an unknown connector" 404 not_found "$ADMIN" /api/v1/adapters/webhook.unknown "$ON" 'W/"0"'
refused "step 2: a version this release lacks" 422 adapter_version_unsupported "$ADMIN" "$HOOK" '{"enabled":true,"adapter_version":99,"config":{}}' 'W/"1"'
refused "step 2: a configuration that doesn't fit" 422 adapter_config_invalid "$ADMIN" "$HOOK" '{"enabled":true,"adapter_version":1,"config":{"color":"red"}}' 'W/"1"'
refused "step 2: an outdated If-Match" 412 version_conflict "$ADMIN" "$HOOK" "$ON" 'W/"0"'
eq "step 2: nothing was written" "$(adapter_rows)" "$rows"
eq "step 2: A's connector is as it was" "$(call "$ADMIN" GET /api/v1/adapters) $(hook)" "200 [true,1,1]"

# The runbook's settings, for this run.
umask 022 # as in a new shell: the runbook's commands must protect the files themselves
# Docker on Windows can't mount Git Bash's /tmp by that name.
holders=$(cygpath -m "$tmp" 2>/dev/null || echo "$tmp")
OFFLINE_1=$holders/holder-1 OFFLINE_2=$holders/holder-2 HOLDER_1='Kit Holder One' HOLDER_2='Kit Holder Two' LOG=$tmp/nava-secrets.log
mkdir "$OFFLINE_1" "$OFFLINE_2" "$tmp/old-keys"
cp "$KEYS"/*.pem "$tmp/old-keys/"

step "step 3: rotate the inbound pair by the runbook while secrets are read and replaced"
# fresh-stack.sh built it, and can use a second registry; the runbook's build can't.
docker image inspect "nava/nava-secrets:${NAVA_IMAGE_TAG:-dev}" >/dev/null || die "no image nava/nava-secrets:${NAVA_IMAGE_TAG:-dev}: run docker compose --profile secrets build nava-secrets"
dc exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) exec pg_dump -U pgadmin nava' >"$tmp/before.sql"
echo "a database dump from before the rotation: $(wc -c <"$tmp/before.sql") bytes"
outbound=$(cksum <"$KEYS/outbound-private.pem") outbound_id=$(kek_ids outbound)
seed loop -stop "$tmp/stop" >"$tmp/loop.log" 2>&1 &
loop_pid=$!
sleep 5
kill -0 "$loop_pid" 2>/dev/null || { cat "$tmp/loop.log"; die "the loop ended early"; }
rotate inbound
eq "step 3: the outbound pair's private file is unchanged" "$(cksum <"$KEYS/outbound-private.pem")" "$outbound"
eq "step 3: the outbound secrets are under the same key" "$(kek_ids outbound)" "$outbound_id"
step "step 3, also for the outbound pair"
rotate outbound
: >"$tmp/stop"
code=0
wait "$loop_pid" || code=$?
loop_pid=
cat "$tmp/loop.log"
eq "step 3: the loop ran through both rotations without a failed call, exit code" "$code" 0
eq "step 3: every secret has exactly one wrap" "$(wraps_per_secret)" t
expect "step 3: every secret opens with the new keys" 0 seed open

step "step 4: the dump from before the rotation"
psql_su 'CREATE DATABASE s85_restore' postgres
psql_su "REVOKE ALL ON DATABASE s85_restore FROM PUBLIC; GRANT CONNECT ON DATABASE s85_restore TO $READER" postgres
db psql -X -q -v ON_ERROR_STOP=1 -U pgadmin -d s85_restore <"$tmp/before.sql" >/dev/null
live=$S85_READER_DATABASE_URL live_keys=$KEYS
S85_READER_DATABASE_URL=$(printf %s "$live" | sed "s|/nava?|/s85_restore?|")
KEYS=$tmp/old-keys
expect "step 4: it opens with the old private keys" 0 seed open
KEYS=$live_keys
expect "step 4: it doesn't open with the new ones" 0 seed open -expect unavailable
S85_READER_DATABASE_URL=$live
psql_su 'DROP DATABASE s85_restore WITH (FORCE)' postgres
sign_in
eq "step 4: A's audit export" "$(call "$ADMIN" GET /api/v1/audit/entries:export)" 200
mv "$tmp/body" "$tmp/export-a.jsonl"
eq "step 4: B's audit export" "$(call "$ADMIN_B" GET /api/v1/audit/entries:export)" 200
mv "$tmp/body" "$tmp/export-b.jsonl"
for t in a b; do
	eq "step 4: the export of tenant $t has the secrets' entries" "$(grep -q '"tenant_secret"' "$tmp/export-$t.jsonl" && echo yes || echo no)" yes
done
dc logs --no-color >"$tmp/stack.log" 2>&1
printf 'a log line with s85-marker-value.x in it\n' >"$tmp/control"
expect "step 4: the search finds a marker that is there" 1 "$tmp/seed" scan "$tmp/control"
expect "step 4: no marker in the dump, the logs of all services, the command log and both exports" 0 \
	"$tmp/seed" scan "$tmp/before.sql" "$tmp/stack.log" "$LOG" "$tmp/export-a.jsonl" "$tmp/export-b.jsonl"

step "step 5: the check on which service gets a private key"
code=0
go test -count=1 -v -run 'TestPrivateKeyMounts|TestNavaCoreGetsPublicKeysOnly|TestSecretKeysStayOutOfGitAndImages' ./deploy/compose >"$tmp/out" 2>&1 || code=$?
grep -E '^ *--- |^(ok|FAIL)' "$tmp/out" || true
eq "step 5: passes on this stack, and refuses each wrong one, exit code" "$code" 0
eq "step 5: one of the wrong ones gives nava-core a private key" "$(grep -c -- '--- PASS: .*refused:_the_file_on_nava-core' "$tmp/out" | sed 's/^[1-9][0-9]*$/yes/')" yes

# last_run <text>: whether the last nava-secrets run printed it.
last_run() { printf '%s\n' "$out" | grep -qF "$1" && echo yes || echo no; }
status() { secrets nava-secrets status --expect "$(kek "$KEYS/$PAIR-public.pem")" --expect "$OTHER"; }
live_wraps() { db psql -X -v ON_ERROR_STOP=1 -U pgadmin -d nava -c 'COPY (SELECT tenant_id, secret_id, kek_id, secret_version, wrapped_dek FROM tenant_secret_key) TO STDOUT' | sort; }
# check_backup <name> <pair yes|no ...>: the runbook's check before a restore. It saves the
# wraps as they are, and says for each key of the backup whether a holder has it.
check_backup() {
	runbook wraps-check >"$tmp/check"
	cat "$tmp/check"
	eq "$1: it saved every wrap there is now" "$(grep -c "^saved $(live_wraps | grep -c .) wraps in " "$tmp/check") $(sort "$SAVED" | cksum)" "1 $(live_wraps | cksum)"
	# On Windows the mode means nothing.
	[ "$(uname -s)" != Linux ] || eq "$1: only the operator can open the saved wraps" "$(stat -c %a "$SAVED")" 600
	mv "$SAVED" "$tmp/saved-wraps"
	SAVED=$tmp/saved-wraps
	eq "$1: a holder has the private key of each key in the backup" \
		"$(sed -n 's/^backup key \([a-z]*\):.*: \(.*\)$/\1 \2/p' "$tmp/check" | sed '/ no$/!s/ .*/ yes/' | tr '\n' ' ')" "$2 "
}
# only_missing: how many secrets of the backup have only keys that check_backup found nowhere.
only_missing() {
	MISSING=$(sed -n 's/^backup key \(.*\): no$/\1/p' "$tmp/check" | tr '\n' ' ')
	runbook wraps-count >"$tmp/count"
	sed -n '$p' "$tmp/count"
}
# plant: the same login adds a wrap under an invented key to one secret of tenant A.
plant() {
	dc exec -T -e PGPASSWORD="${NAVA_REKEY_DB_PASSWORD:-dev-only-rekey}" postgres \
		psql -X -h 127.0.0.1 -U nava_rekey -d nava -v ON_ERROR_STOP=1 -c "INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek)
			SELECT tenant_id, secret_id, 'inbound:local:s1:ffffffffffffffffffffffffffffffff', secret_version, wrapped_dek FROM tenant_secret_key
			WHERE tenant_id = '$A' AND kek_id LIKE 'inbound:%' ORDER BY secret_id LIMIT 1"
}
# old_backup <name>: restores wraps from before.sql, which is older than both rotations.
# 8 secrets haven't changed since; the loop replaced the other 4.
old_backup() {
	PAIR=inbound
	runbook functions
	BACKUP=$tmp/before.sql
	runbook wraps-load
	check_backup "$1" "inbound yes outbound yes"
	runbook wraps-copy
	runbook_code wraps-status
	eq "$1: status finds the old keys, exit code" "$code" 4
	unexpected=$(printf '%s\n' "$out" | sed -n 's/.*"kek_id":"\([^"]*\)".*"expected":false.*/\1/p' | sort -u)
	eq "$1: keys of a wrap that shouldn't be there" "$(printf '%s\n' "$unexpected" | sed 's/:.*//' | tr '\n' ' ')" "inbound outbound "
	for old in $unexpected; do
		PAIR=${old%%:*}
		runbook functions
		OLD=$old
		runbook_code old-rekey
		eq "$1, $PAIR: rekey with the old key from an offline copy adds 4 wraps" "$(last_run '"changed":4')" yes
		eq "$1, $PAIR: and skips the 2 secrets without a wrap, exit code" "$code $(last_run '"skipped":2')" "$2"
		runbook old-drop
		eq "$1, $PAIR: drop deletes the 4 old wraps" "$(last_run '"changed":4')" yes
		eq "$1, $PAIR: every wrap is under the key in use" "$(kek_ids "$PAIR")" "$NEW"
	done
	runbook_code old-status
	eq "$1: only the 4 replaced secrets are left, exit code" "$code $(last_run '"finding":"no_wrap","count":4') $(last_run '"finding":"no_expected_wrap","count":0') $(last_run '"finding":"unexpected_key","count":0')" "4 yes yes yes"
	expect "$1: the 8 others open" 0 seed open -locked 4
}

step "extra 1: a stolen nava_rekey login deletes every wrap, and the backup is older than the rotations"
PAIR=inbound
runbook functions
entries=$(audit_secrets)
attack
eq "extra 1: the deletion left no audit entry" "$(audit_secrets)" "$entries"
expect "extra 1: no secret opens" 0 seed open -locked 12
expect "extra 1: status finds it" 4 status
stolen=${NAVA_REKEY_DB_PASSWORD:-dev-only-rekey}
save_dotenv
runbook wraps-password
eq "extra 1: the new password is in .env, once" "$(grep -c '^NAVA_REKEY_DB_PASSWORD=.' .env)" 1
# The next start, by someone whose shell doesn't have the new password. The start applies
# the grants again, which know nothing of the kit's login: it goes, and comes back after.
drop_reader
(
	unset NAVA_REKEY_DB_PASSWORD
	dc up -d --wait --no-build >"$tmp/out" 2>&1
) || { cat "$tmp/out"; die "docker compose up -d failed"; }
make_reader
code=0
(NAVA_REKEY_DB_PASSWORD=$stolen && attack) >"$tmp/out" 2>&1 || code=$?
eq "extra 1: after docker compose up -d in a new shell, the stolen password is refused" "$code $(grep -c 'password authentication failed' "$tmp/out")" "2 1"
code=0
(unset NAVA_REKEY_DB_PASSWORD && status) || code=$?
eq "extra 1: and the new one works: status runs, exit code" "$code" 4
old_backup "extra 1" "3 yes"

step "extra 2: the login swaps every wrap for garbage, and the backup is older than the rotations"
swap
expect "extra 2: no secret opens" 0 seed open -locked 4 -corrupt 8
old_backup "extra 2" "3 yes"
seed renew
expect "extra 2: after the customers entered theirs again, status" 0 status
expect "extra 2: every secret opens" 0 seed open

step "extra 3: every wrap is deleted, and the backup is recent"
PAIR=inbound
runbook functions
BACKUP=$tmp/backup.sql
plant # so the backup has a key that no holder has
db pg_dump -U pgadmin nava >"$BACKUP"
"$tmp/seed" renew -tenants "$B" -keys "$KEYS" -kind inbound_hmac # 3 replaced after the backup
seed put -count 1                                                 # 4 stored after it
attack
expect "extra 3: no secret opens" 0 seed open -locked 16
runbook wraps-load
holder_1=$OFFLINE_1 holder_2=$OFFLINE_2
OFFLINE_1=$tmp/nobody OFFLINE_2=$tmp/nobody
check_backup "extra 3, without the holders' folders" "inbound no inbound no outbound no"
eq "extra 3, without the holders' folders: secrets of the backup that nobody could open" "$(only_missing)" 12
OFFLINE_1=$holder_1 OFFLINE_2=$holder_2
check_backup "extra 3, with one invented key in the backup" "inbound yes inbound no outbound yes"
eq "extra 3: secrets that have only the invented key, so the backup is good" "$(only_missing)" 0
runbook wraps-copy
runbook_code wraps-status
eq "extra 3: status still finds the 7 secrets from after the backup, exit code" "$code $(last_run '"finding":"no_wrap","count":7')" "4 yes"
expect "extra 3: all others open again" 0 seed open -locked 7
seed renew
runbook_code wraps-status
eq "extra 3: after the customers entered theirs again, status, exit code" "$code" 0
expect "extra 3: every secret opens" 0 seed open

step "extra 4: every wrap is swapped for garbage, and the backup is recent"
db pg_dump -U pgadmin nava >"$BACKUP"
swap
expect "extra 4: status doesn't see it" 0 status
expect "extra 4: but no secret opens" 0 seed open -corrupt 16
runbook wraps-load
check_backup "extra 4" "inbound yes outbound yes"
runbook wraps-copy
expect "extra 4: the same restore repairs it" 0 seed open
put_wraps "$SAVED" # the runbook's undo
eq "extra 4: the undo puts back exactly the saved wraps" "$(live_wraps | cksum)" "$(sort "$SAVED" | cksum)"
expect "extra 4: which are the garbage, so no secret opens" 0 seed open -corrupt 16
seed renew
expect "extra 4: after the customers entered theirs again, every secret opens" 0 seed open
restore_dotenv || fail "extra: could not set the stack's password back"

step "last: the kit's login is gone"
eq "last: login, policies, table rights, databases while the kit runs" "$(reader_left)" "1|2|2|0"
drop_reader
eq "last: after the clean-up" "$(reader_left)" "0|0|0|0"
docker rm -f "$TUNNEL" >/dev/null 2>&1 || true
code=0
S85_FAIL=1 sh scripts/acceptance/s85.sh open >"$tmp/out" 2>&1 || code=$?
eq "last: a run that fails half-way, exit code" "$code" 1
eq "last: it failed where it was told to" "$(grep -c 'failing on purpose' "$tmp/out")" 1
eq "last: and left nothing either" "$(reader_left)" "0|0|0|0"

[ "$bad" = 0 ] || { where="the FAIL lines above"; exit 1; }
echo "s85: PASS"
