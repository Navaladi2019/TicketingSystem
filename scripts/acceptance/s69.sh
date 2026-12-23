#!/bin/sh
# S69 acceptance kit (TICK-1504, ADR-017): outside users are limited to their
# own tickets, staff notice nothing. See docs/acceptance/S69/README.md.
#
#   C2   the S3, S9, S30 and S10 kits pass unchanged
#   C3   no request can act as an outside user: the principal kind, the
#        reserved client id nava-portal, and every database role
#   ISO  tenant B cannot reach what this kit makes in tenant A
#
# FOR A THROWAWAY STACK ONLY: C3 writes outside users as the database superuser
# and drops one CHECK for a moment, because no part of the product can make one
# (story S70 does). It puts everything back.
#
# Usage, from the repository root, on a fresh stack (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s69.sh           # everything
#   sh scripts/acceptance/s69.sh c3        # C3 and ISO only, on a seeded stack
# Exit 0 only when every check passes; 2 when a setup step fails. A failed kit
# does not stop the later ones, so one run reports every criterion.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://127.0.0.1:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
KCA="$KC/admin/realms/nava"
A=00000000-0000-4000-8000-0000000000a1
B=00000000-0000-4000-8000-0000000000b1
tmp=$(mktemp -d)
bad=0
constraint_dropped=0
sync_stopped=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s69: $*" >&2; exit 2; }
is() { # <label> <got> <want>
	if [ "$2" = "$3" ]; then pass "$1: $2"; else fail "$1: got '$2', want '$3'"; fi
}
json() { node -e 'let v;try{const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));v=eval(process.argv[2])}catch{v="?"}process.stdout.write(typeof v==="string"?v:String(JSON.stringify(v)))' "$1" "$2"; }
psql_su() { MSYS_NO_PATHCONV=1 docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -q -At -X -v ON_ERROR_STOP=1 -U pgadmin -d nava' >"$tmp/pg" || return 1; tr -d '\r' <"$tmp/pg"; }
sql() { printf '%s\n' "$1" | psql_su; }

EVE=eve-s69@tenant-a.test
CHECK="ALTER TABLE principals ADD CONSTRAINT principals_external_keycloak_check CHECK ((kind = 'external') = (keycloak_user_id IS NULL))"
cleanup() {
	if [ "$constraint_dropped" = 1 ]; then
		sql "BEGIN; DELETE FROM principals WHERE tenant_id = '$A' AND email = '$EVE' AND kind = 'external'; $CHECK; COMMIT;" || echo "s69: the CHECK was not put back: throw this stack away" >&2
	fi
	[ "$sync_stopped" = 0 ] || docker compose start nava-groupsync >/dev/null 2>&1 || true
	rm -rf "$tmp"
}
trap cleanup EXIT

if [ "${1:-all}" = all ]; then
	echo "== setup: this checkout's images, tenants A and B"
	sh scripts/acceptance/check-images.sh || die "the stack does not run this checkout's images"
	sh docs/acceptance/guide/tools/seed.sh >"$tmp/seed" 2>&1 || { cat "$tmp/seed"; die "seed.sh failed"; }

	kit() { # <label> <command...>
		label=$1; shift
		echo; echo "== C2: $label"
		if "$@"; then pass "C2 $label"; else fail "C2 $label"; fi
	}
	py=python3; command -v python3 >/dev/null 2>&1 && python3 -c '' 2>/dev/null || py=python
	kit "S3 kit (accept.py)" "$py" -I docs/acceptance/s3-tenant-signin/accept.py
	kit "S3 kit (Bruno folder S3)" sh docs/acceptance/guide/tools/api-test.sh S3
	kit "S9 kit (Bruno folder S9 and its database checks)" sh deploy/compose/test/stack-test.sh s9_records
	kit "S30 kit, which ends with the whole S10 kit (Bruno folders S30 and S10)" sh docs/acceptance/S30/run.sh
fi

echo; echo "== C3: setup"
curl -fsS "$KC/realms/nava/.well-known/openid-configuration" >/dev/null || die "Keycloak does not answer"
# Keycloak's admin API, with a new admin token each call (one lasts a minute).
kc() {
	curl -fsS "$KC/realms/master/protocol/openid-connect/token" -d grant_type=password -d client_id=admin-cli \
		--data-urlencode "username=${KEYCLOAK_ADMIN:-admin}" --data-urlencode "password=${KEYCLOAK_ADMIN_PASSWORD:-dev-only-admin}" >"$tmp/kctok" || return 1
	curl -fsS -H 'Content-Type: application/json' -H "Authorization: Bearer $(json "$tmp/kctok" j.access_token)" "$@"
}
tok() { # <user> <password> [client]
	curl -fsS "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d "client_id=${3:-nava-test}" \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" >"$tmp/tok" || die "no token for $1 through ${3:-nava-test}"
	json "$tmp/tok" j.access_token
}
claim() { node -e 'process.stdout.write(String(JSON.parse(Buffer.from(process.argv[1].split(".")[1],"base64url"))[process.argv[2]]))' "$1" "$2"; }
# call <token> <method> <path> [curl args]: body in $tmp/body, headers in $tmp/hdr, prints the status.
call() {
	t=$1 m=$2 p=$3; shift 3
	curl -sS -o "$tmp/body" -D "$tmp/hdr" -w '%{http_code}' -X "$m" -H "Authorization: Bearer $t" "$@" "$CORE$p"
}
code() { json "$tmp/body" j.code; }
# reason: why nava-core refused the last call, from its log, by request id. Never a token or claim.
reason() {
	rid=$(json "$tmp/body" 'j.instance.split(":").pop()')
	for _ in 1 2 3 4 5; do
		docker compose logs --no-color --no-log-prefix --since 5m nava-core 2>/dev/null | grep "authentication refused" | grep -F -- "$rid" | tail -1 >"$tmp/line" || true
		[ ! -s "$tmp/line" ] || { json "$tmp/line" 'j.reason.split(": ").pop()'; return 0; }
		sleep 1
	done
	printf 'not logged'
}

is "C3 outside users in the database after the staff kits" "$(sql "SELECT count(*) FROM principals WHERE kind = 'external'")" 0
is "C3 tenants with outside access set up" "$(sql "SELECT count(*) FROM external_access_settings")" 0

# Eve: a member of staff made for this kit, so no seeded user is touched.
kc "$KCA/users?exact=true&username=$EVE" >"$tmp/u" || die "Keycloak admin API"
if [ "$(json "$tmp/u" j.length)" = 0 ]; then
	kc -X POST "$KCA/users" -d "{\"username\":\"$EVE\",\"email\":\"$EVE\",\"emailVerified\":true,\"firstName\":\"Eve\",\"lastName\":\"S69\",\"enabled\":true,\"credentials\":[{\"type\":\"password\",\"value\":\"dev-only-eve\",\"temporary\":false}]}" || die "could not create Eve"
	kc "$KCA/users?exact=true&username=$EVE" >"$tmp/u"
	kc -X PUT "$KCA/users/$(json "$tmp/u" 'j[0].id')/groups/$(kc "$KCA/group-by-path/t/$A/service-desk" >"$tmp/g" && json "$tmp/g" j.id)" || die "could not add Eve to service-desk"
	kc -X POST "$KCA/organizations/$A/members" -d "$(json "$tmp/u" 'j[0].id')" || die "could not add Eve to tenant A"
fi
EVE_KC=$(json "$tmp/u" 'j[0].id')
docker compose stop nava-groupsync >/dev/null 2>&1 || die "could not stop nava-groupsync"
sync_stopped=1 # its next cycle must not change Eve's row half way
docker compose run --rm --no-deps nava-groupsync --once >"$tmp/sync" 2>&1 || { cat "$tmp/sync"; die "group sync failed"; }

echo; echo "== C3 (a): a tenant token whose principal is an outside user"
E=$(tok "$EVE" dev-only-eve)
is "C3a control: Eve is staff, GET /me" "$(call "$E" GET /api/v1/me)" 200
EVE_ID=$(json "$tmp/body" j.user_id)
where="tenant_id = '$A' AND id = '$EVE_ID'"
got=$(sql "DO \$\$ BEGIN UPDATE principals SET kind = 'external' WHERE $where; RAISE EXCEPTION 'accepted'; EXCEPTION WHEN check_violation THEN NULL; END \$\$; SELECT kind FROM principals WHERE $where") || got=accepted
is "C3a the database refuses an outside user with a Keycloak id, even from the superuser; Eve stays" "$got" user
sql "UPDATE principals SET kind = 'external', keycloak_user_id = NULL WHERE $where" || die "could not make Eve an outside user"
is "C3a Eve as a real outside user (no Keycloak id), same token" "$(call "$E" GET /api/v1/me) $(code) ($(reason))" "401 tenant_unresolved (principal not synced)"
# The second lock: even if a row kept its Keycloak id, the kind alone refuses the token.
constraint_dropped=1
sql "BEGIN; ALTER TABLE principals DROP CONSTRAINT principals_external_keycloak_check; UPDATE principals SET keycloak_user_id = '$EVE_KC' WHERE $where; COMMIT;" || die "could not drop the CHECK"
E=$(tok "$EVE" dev-only-eve)
is "C3a the CHECK removed and the Keycloak id put back: refused by kind" "$(call "$E" GET /api/v1/me) $(code) ($(reason))" "401 tenant_unresolved (principal kind may not sign in)"
is "C3a the same caller on the ticket list" "$(call "$E" GET /api/v1/records/incident) $(code)" "401 tenant_unresolved"
is "C3a the same caller creating a ticket" "$(call "$E" POST /api/v1/records/incident -H "Idempotency-Key: s69-$(date +%s)-ext" -H 'Content-Type: application/json' -d '{"data":{"short_description":"S69 outside"}}') $(code)" "401 tenant_unresolved"
is "C3a and wrote nothing" "$(sql "SELECT count(*) FROM records WHERE tenant_id = '$A' AND data->>'short_description' = 'S69 outside'")" 0
sql "BEGIN; UPDATE principals SET kind = 'user' WHERE $where; $CHECK; COMMIT;" || die "could not put Eve and the CHECK back"
constraint_dropped=0
is "C3a control: Eve is staff again, same token" "$(call "$E" GET /api/v1/me)" 200
is "C3a the CHECK is back and validated" "$(sql "SELECT convalidated FROM pg_constraint WHERE conrelid = 'principals'::regclass AND conname = 'principals_external_keycloak_check'")" t

echo; echo "== C3 (b): a token that carries the client id nava-portal"
kc "$KCA/clients?clientId=nava-test" >"$tmp/client" || die "no nava-test client"
for c in nava-portal s69-control; do
	json "$tmp/client" "const c=j[0];delete c.id;(c.protocolMappers||[]).forEach(m=>delete m.id);c.clientId='$c';c.name='S69 kit';c" >"$tmp/new"
	kc -X POST "$KCA/clients" -d @"$tmp/new" || die "could not create Keycloak client $c"
done
P=$(tok alice@tenant-a.test dev-only-alice nava-portal)
is "C3b Keycloak signed a token for" "$(claim "$P" azp)" nava-portal
is "C3b Alice through nava-portal" "$(call "$P" GET /api/v1/me) $(code) ($(reason))" "401 invalid_token (azp)"
is "C3b the same on the ticket list" "$(call "$P" GET /api/v1/records/incident) $(code)" "401 invalid_token"
O=$(tok alice@tenant-a.test dev-only-alice s69-control)
is "C3b control: the same client under another name is a valid token, stopped later by the client gate" "$(call "$O" GET /api/v1/me) $(code)" "403 client_not_enabled"
for c in nava-portal s69-control; do
	kc "$KCA/clients?clientId=$c" >"$tmp/c"
	kc -X DELETE "$KCA/clients/$(json "$tmp/c" 'j[0].id')" || fail "C3b could not remove Keycloak client $c"
done
rc=0
timeout 90 docker compose run --rm --no-deps -T -e NAVA_FIRST_PARTY_CLIENTS=nava-web,nava-portal nava-core >"$tmp/boot" 2>&1 </dev/null || rc=$?
if [ "$rc" != 0 ] && [ "$rc" != 124 ] && grep "NAVA_FIRST_PARTY_CLIENTS" "$tmp/boot" | grep -q "nava-portal"; then pass "C3b nava-core does not start with nava-portal as a first-party client (exit $rc)"; else fail "C3b nava-core with nava-portal as first party: exit $rc $(tail -3 "$tmp/boot")"; fi

echo; echo "== C3 (c): headers and cookies that claim to be an outside user"
S=$(tok alice@tenant-a.test dev-only-alice)
call "$S" GET /api/v1/me >/dev/null; cp "$tmp/body" "$tmp/plain"
st=$(call "$S" GET "/api/v1/me?kind=external&client_id=nava-portal" -H 'X-Principal-Kind: external' -H 'X-Nava-Kind: external' -H 'X-Client-Id: nava-portal' -H 'Cookie: __Host-nava_portal=forged; __Host-session=forged')
if [ "$st" = 200 ] && cmp -s "$tmp/plain" "$tmp/body"; then pass "C3c Alice stays Alice: 200, the same bytes"; else fail "C3c Alice with forged headers: $st $(cat "$tmp/body")"; fi
is "C3c the cookies alone, no token" "$(curl -sS -o "$tmp/body" -w '%{http_code}' -H 'Cookie: __Host-nava_portal=forged; __Host-session=forged' "$CORE/api/v1/me")" 401

echo; echo "== C3 (d): every database role tries to make an outside user"
# Each attempt runs in a block that always fails, so nothing is kept. S6900 = it worked, S6901 = it reached no row.
cat >"$tmp/roles.sql" <<SQL
CREATE TEMP TABLE got (role text, action text, state text);
DO \$\$
DECLARE r text; a text; q text; n bigint; s text;
BEGIN
  PERFORM set_config('app.tenant_id', '$A', false);
  FOR r IN SELECT rolname FROM pg_roles WHERE NOT rolsuper AND rolname !~ '^pg_' ORDER BY 1 LOOP
    FOR a, q IN SELECT * FROM (VALUES
      ('insert external', 'INSERT INTO public.principals (tenant_id, id, kind, keycloak_user_id, enabled, synced_at) VALUES (''$A'', gen_random_uuid(), ''external'', NULL, true, now())'),
      ('staff to external', 'UPDATE public.principals SET kind = ''external'', keycloak_user_id = NULL'),
      ('insert staff', 'INSERT INTO public.principals (tenant_id, id, kind, keycloak_user_id, enabled, synced_at) VALUES (''$A'', gen_random_uuid(), ''user'', ''s69-control'', true, now())')) v(act, stmt)
    LOOP
      BEGIN
        EXECUTE format('SET LOCAL ROLE %I', r);
        EXECUTE q;
        GET DIAGNOSTICS n = ROW_COUNT;
        RAISE EXCEPTION USING ERRCODE = CASE WHEN n > 0 THEN 'S6900' ELSE 'S6901' END;
      EXCEPTION WHEN OTHERS THEN s := SQLSTATE;
      END;
      INSERT INTO got VALUES (r, a, s);
    END LOOP;
  END LOOP;
END \$\$;
SELECT role || '|' || string_agg(state, '|' ORDER BY action) FROM got GROUP BY role ORDER BY role;
SQL
psql_su <"$tmp/roles.sql" >"$tmp/roles" || die "the role check did not run"
echo "role|insert external|insert staff (control)|staff to external    (42501 refused, S6901 reaches no row, S6900 it worked)"
cat "$tmp/roles"
n=$(wc -l <"$tmp/roles" | tr -d ' ')
[ "$n" -ge 10 ] && pass "C3d $n roles tried" || fail "C3d only $n roles tried"
is "C3d roles that can insert an outside user" "$(awk -F'|' '$2 != "42501"' "$tmp/roles" | tr '\n' ' ')" ""
is "C3d roles that can turn staff into one" "$(awk -F'|' '$4 != "42501" && $4 != "S6901"' "$tmp/roles" | tr '\n' ' ')" ""
is "C3d control: roles that can insert staff" "$(awk -F'|' '$3 == "S6900" {print $1}' "$tmp/roles" | tr '\n' ' ')" "nava_groupsync "
is "C3d superusers (the bootstrap login only)" "$(sql "SELECT string_agg(rolname, ',') FROM pg_roles WHERE rolsuper")" pgadmin

echo; echo "== ISO: tenant B against tenant A"
run=$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
S=$(tok alice@tenant-a.test dev-only-alice); T=$(tok bob@tenant-b.test dev-only-bob)
is "ISO Alice (A) creates a ticket" "$(call "$S" POST /api/v1/records/incident -H "Idempotency-Key: s69-$run" -H 'Content-Type: application/json' -d "{\"data\":{\"short_description\":\"S69 $run\"}}")" 201
ID=$(json "$tmp/body" j.id)
is "ISO Bob (B) opens a missing ticket" "$(call "$T" GET /api/v1/records/incident/00000000-0000-4000-8000-00000000dead)" 404
cp "$tmp/body" "$tmp/ref"
same() { cmp -s "$tmp/ref" "$tmp/body" && echo same || echo different; }
is "ISO Bob opens Alice's ticket" "$(call "$T" GET "/api/v1/records/incident/$ID") $(same) bytes" "404 same bytes"
is "ISO Bob changes it" "$(call "$T" PATCH "/api/v1/records/incident/$ID" -H "Idempotency-Key: s69-$run-b" -H 'Content-Type: application/merge-patch+json' -H 'If-Match: W/"1"' -d '{"data":{"short_description":"S69 taken"}}') $(same) bytes" "404 same bytes"
is "ISO Bob reads its history" "$(call "$T" GET "/api/v1/records/incident/$ID/history") $(same) bytes" "404 same bytes"
is "ISO the ticket is unchanged" "$(call "$S" GET "/api/v1/records/incident/$ID") $(json "$tmp/body" 'j.version+" "+j.data.short_description')" "200 1 S69 $run"
# What S69 added, as nava_app (the API's role), with an outside user in each tenant. All rolled back.
cat >"$tmp/iso.sql" <<SQL
BEGIN;
INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at) VALUES
  ('$A', gen_random_uuid(), 'external', NULL, 'a', true, now()), ('$B', gen_random_uuid(), 'external', NULL, 'b', true, now());
SET LOCAL ROLE nava_app;
SELECT set_config('app.tenant_id', '$A', true) \g /dev/null
INSERT INTO external_access_settings (tenant_id, doc) VALUES ('$A', '{"enabled": false, "types": {}}');
SELECT 'A sees: ' || (SELECT string_agg(email, ',') FROM principals WHERE kind = 'external') || ', settings ' || (SELECT count(*) FROM external_access_settings);
SELECT set_config('app.tenant_id', '$B', true) \g /dev/null
SELECT 'B sees: ' || (SELECT string_agg(email, ',') FROM principals WHERE kind = 'external') || ', settings ' || (SELECT count(*) FROM external_access_settings);
WITH u AS (UPDATE external_access_settings SET version = version + 1, doc = '{"enabled": true, "types": {}}' WHERE tenant_id = '$A' RETURNING 1) SELECT 'B changes A: ' || count(*) || ' rows' FROM u;
ROLLBACK;
SQL
psql_su <"$tmp/iso.sql" >"$tmp/iso" || fail "ISO the settings check did not run"
is "ISO outside users and outside-access settings, per tenant" "$(tr '\n' ';' <"$tmp/iso")" "A sees: a, settings 1;B sees: b, settings 0;B changes A: 0 rows;"

echo; echo "== after"
is "outside users left in the database" "$(sql "SELECT count(*) FROM principals WHERE kind = 'external'")" 0
is "outside-access settings left" "$(sql "SELECT count(*) FROM external_access_settings")" 0

echo
if [ "$bad" = 0 ]; then echo "s69: PASS"; else echo "s69: FAIL"; exit 1; fi
