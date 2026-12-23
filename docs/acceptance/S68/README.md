# S68 acceptance kit: group sync keeps running beside outside users

Story TICK-1503 · task TICK-1510 (P17-01) · design [ADR-017](../../adr/ADR-017-outside-users.md) D2.

## What this proves

An *outside user* is a person in our database who does not sign in through Keycloak, so their row has no Keycloak id. Without this story, one such row stops its tenant's group sync, and staff who leave keep their access. With it, the database hides that row from group sync.

- **(a)** Group changes still take effect within 10 minutes (the S5 kit).
- **(b)** With an outside user in the tenant, a member of staff added in Keycloak gets access at the next sync, one removed loses it, and the outside user's row does not change.

**Use a stack you throw away.** [`add-outside-user.sql`](add-outside-user.sql) writes outside users as the database superuser, because no part of the product can create one yet (story S70 does that). It needs the schema of TICK-1512 (S69).

## Setup

From the repository root, on the story branch, in one shell (on Windows, Git Bash), with Docker, Go, make, curl, jq and Node.js:

```sh
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh      # deletes the stack's data and starts it empty
sh docs/acceptance/guide/tools/seed.sh    # tenants A and B, their users, one group sync
```

## (a) The S5 kit still passes

Run [`s5-group-changes-within-10-minutes.md`](../s5-group-changes-within-10-minutes.md) from its step 4. Its steps 1 and 2 are the setup above. Wherever it says to run step 3, run this instead:

```sh
docker compose run --rm --no-deps nava-groupsync --once
```

**Pass:** steps 4 to 7 give the results that kit states; step 7's report is all `PASS`.

## (b) Joiners and leavers work beside an outside user

```sh
CORE=http://localhost:${NAVA_CORE_PORT:-18080}; KC=${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}
json() { node -e 'process.stdout.write(String(eval("j=>"+process.argv[1])(JSON.parse(require("fs").readFileSync(0,"utf8")))))' "$1"; }
tok() { curl -fsS "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
  -d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" | json j.access_token; }
# Keycloak's admin API, with a new admin token each call (one lasts a minute).
A=00000000-0000-4000-8000-0000000000a1; KCA=$KC/admin/realms/nava
kc() { curl -fsS -H 'Content-Type: application/json' -H "Authorization: Bearer $(curl -fsS "$KC/realms/master/protocol/openid-connect/token" \
  -d grant_type=password -d client_id=admin-cli -d username=admin --data-urlencode "password=${KEYCLOAK_ADMIN_PASSWORD:-dev-only-admin}" | json j.access_token)" "$@"; }
user_id() { kc -G "$KCA/users" --data-urlencode "username=$1" -d exact=true | json 'j[0].id'; }
me() { curl -sS -w '\n%{http_code}\n' -H "Authorization: Bearer $1" "$CORE/api/v1/me"; }
sync() { docker compose run --rm --no-deps nava-groupsync --once; }
sql() { MSYS_NO_PATHCONV=1 docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava'; }
staff() { echo "SELECT p.enabled, p.deleted_at IS NOT NULL AS tombstoned, count(m.group_id) AS groups FROM principals p
  LEFT JOIN group_members m ON m.tenant_id = p.tenant_id AND m.principal_id = p.id WHERE p.email = '$1' GROUP BY 1, 2;" | sql; }
unchanged() { outside > outside-after.txt; diff outside-before.txt outside-after.txt && echo UNCHANGED; }
outside() { echo "SELECT xmin, p.* FROM principals p WHERE kind = 'external' ORDER BY tenant_id;" | sql; }
```

1. Put Alice back as the seed left her, because the S5 kit took her out of `service-desk` and disabled her, then sync. Safe to run if she is already back:
   ```sh
   ALICE_ID=$(user_id alice@tenant-a.test); DESK=$(kc "$KCA/group-by-path/t/$A/service-desk" | json j.id)
   kc "$KCA/users/$ALICE_ID" | json '(j.enabled=true,JSON.stringify(j))' | kc -X PUT "$KCA/users/$ALICE_ID" -d @-
   kc -X PUT "$KCA/users/$ALICE_ID/groups/$DESK"
   sync
   ```
2. Add an outside user to tenants A and B, and keep a copy of the rows:
   ```sh
   sql < docs/acceptance/S68/add-outside-user.sql
   outside > outside-before.txt; cat outside-before.txt
   ```
   **Pass:** two rows of kind `external`, with no `keycloak_user_id`.
3. **A joiner gets access.** Create Jo in Keycloak, in tenant A's organisation and its `service-desk` group, then sync:
   ```sh
   kc -X POST "$KCA/users" -d '{"username":"jo@tenant-a.test","email":"jo@tenant-a.test","emailVerified":true,"firstName":"Jo","lastName":"A","enabled":true,"credentials":[{"type":"password","value":"dev-only-jo","temporary":false}]}'
   JO_ID=$(user_id jo@tenant-a.test)
   kc -X POST "$KCA/organizations/$A/members" -d "$JO_ID"
   kc -X PUT "$KCA/users/$JO_ID/groups/$DESK"
   sync
   me "$(tok jo@tenant-a.test dev-only-jo)"
   unchanged
   ```
   **Pass:** the sync ends with `"failed":0`. Jo gets `200`, tenant `…0000000000a1`, with `/service-desk` in `group_paths`. Then `UNCHANGED`.
4. Sign in as Alice (staff in A) and Bob (staff in B):
   ```sh
   ALICE=$(tok alice@tenant-a.test dev-only-alice); BOB=$(tok bob@tenant-b.test dev-only-bob)
   me "$ALICE"; me "$BOB"; staff alice@tenant-a.test
   ```
   **Pass:** `200` twice, with `/service-desk` in Alice's `group_paths`; then `t | f | 1`.
5. **A leaver loses access.** Delete Alice in Keycloak, then sync. Do it within 5 minutes of step 4, before her token expires:
   ```sh
   kc -X DELETE "$KCA/users/$ALICE_ID"
   sync
   ```
   **Pass:** the sync ends with `"failed":0`.
6. Call the API with the same tokens, and check Alice's row and the outside users:
   ```sh
   me "$ALICE"; me "$BOB"; staff alice@tenant-a.test; unchanged
   ```
   **Pass:** Alice gets `401 tenant_unresolved`. Bob still gets `200`. Alice's row is closed and her group is gone: `f | t | 0`. Then `UNCHANGED`, which compares `xmin` too, so it also catches a write that changes no value.

Throw the stack away: `docker compose down -v`.

## How it would fail

On a build without this story, the sync in (b) step 3 logs `cannot scan NULL into *string` for tenants A and B, Jo gets `401`, and in step 6 Alice still gets `200`.
