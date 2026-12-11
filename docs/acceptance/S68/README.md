# S68 acceptance kit: group sync keeps running beside outside users

Story TICK-1503 · task TICK-1510 (P17-01) · design [ADR-017](../../adr/ADR-017-outside-users.md) D2.

## What this proves

An *outside user* is a person in our database who does not sign in through Keycloak, so their row has no Keycloak id. Without this story, one such row stops its tenant's group sync, and staff who leave keep their access. With it, the database hides that row from group sync.

- **(a)** Group changes still take effect within 10 minutes (the S5 kit).
- **(b)** With an outside user in the tenant, removing a member of staff in Keycloak ends their access at the next sync, and the outside user's row does not change.

**Use a stack you throw away.** [`add-outside-user.sql`](add-outside-user.sql) loosens the `principals` table, because the product does not accept outside users yet (story S69 does that).

## Setup

From the repository root, on the story branch, in one shell (on Windows, Git Bash), with Docker, Go, make, curl and Node.js:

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

Re-enable Alice, if you have not, before (b).

## (b) A leaver loses access beside an outside user

```sh
CORE=http://localhost:${NAVA_CORE_PORT:-18080}; KC=${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}
json() { node -e 'process.stdout.write(String(eval("j=>"+process.argv[1])(JSON.parse(require("fs").readFileSync(0,"utf8")))))' "$1"; }
tok() { curl -fsS "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
  -d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" | json j.access_token; }
me() { curl -sS -w '\n%{http_code}\n' -H "Authorization: Bearer $1" "$CORE/api/v1/me"; }
sync() { docker compose run --rm --no-deps nava-groupsync --once; }
sql() { MSYS_NO_PATHCONV=1 docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava'; }
outside() { echo "SELECT xmin, p.* FROM principals p WHERE kind = 'external' ORDER BY tenant_id;" | sql; }
```

1. Add an outside user to tenants A and B, and keep a copy of the rows:
   ```sh
   sql < docs/acceptance/S68/add-outside-user.sql
   outside > outside-before.txt; cat outside-before.txt
   ```
   **Pass:** two rows of kind `external`, with no `keycloak_user_id`.
2. Sign in as Alice (staff in A) and Bob (staff in B):
   ```sh
   ALICE=$(tok alice@tenant-a.test dev-only-alice); BOB=$(tok bob@tenant-b.test dev-only-bob)
   me "$ALICE"; me "$BOB"
   ```
   **Pass:** `200` twice.
3. Delete Alice in Keycloak, then sync. Do it within 5 minutes of step 2, before her token expires:
   ```sh
   ADM=$(curl -fsS "$KC/realms/master/protocol/openid-connect/token" -d grant_type=password -d client_id=admin-cli \
     -d username=admin --data-urlencode "password=${KEYCLOAK_ADMIN_PASSWORD:-dev-only-admin}" | json j.access_token)
   ID=$(curl -fsS -H "Authorization: Bearer $ADM" "$KC/admin/realms/nava/users?username=alice%40tenant-a.test&exact=true" | json 'j[0].id')
   curl -fsS -X DELETE -H "Authorization: Bearer $ADM" "$KC/admin/realms/nava/users/$ID"
   sync
   ```
   **Pass:** the sync exits `0`, and its log has no `error`.
4. Call the API with the same tokens:
   ```sh
   me "$ALICE"; me "$BOB"
   ```
   **Pass:** Alice gets `401 tenant_unresolved`. Bob still gets `200`.
5. Check that Alice's row is closed and her groups are gone, and that the outside users did not change:
   ```sh
   echo "SELECT p.enabled, p.deleted_at IS NOT NULL AS tombstoned, count(m.group_id) AS groups FROM principals p
     LEFT JOIN group_members m ON m.tenant_id = p.tenant_id AND m.principal_id = p.id
     WHERE p.email = 'alice@tenant-a.test' GROUP BY 1, 2;" | sql
   outside > outside-after.txt; diff outside-before.txt outside-after.txt && echo UNCHANGED
   ```
   **Pass:** `f | t | 0`, then `UNCHANGED`. The comparison includes `xmin`, so it also catches a write that changes no value.

Throw the stack away: `docker compose down -v`.

## How it would fail

On a build without this story, step 3's sync logs `cannot scan NULL into *string` for tenants A and B, and step 4 still answers Alice `200`.
