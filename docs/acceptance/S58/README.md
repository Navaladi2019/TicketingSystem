# S58 acceptance kit: your own time zone

Story TICK-1450 · task TICK-1451 (P14A1-01) · ADR-013-A1 (per-user time zone) · builds on S46 (console) and ADR-013-E2 (`Me.tenant_time_zone`).

**Result: PASS** on a fresh stack at `1d5d78dcf` (images on tag `1d5d78dcf55f`, 13 `nava/*` containers), 2026-12-10, by the Technical Lead. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt). Screenshots: [`evidence/`](evidence/).

Two limits of this run:

- **No console screen shows a time yet** (the areas are empty until S47 and S48). The browser steps read the zone in force from the time-zone dialog, which uses the same hook as every time on screen. Times on screen are covered by component tests only (`console/test/component/tenantTimeZone.test.tsx`).
- **"The same person in two tenants"** is covered by the integration test `TestMyTimeZoneSamePrincipalTwoTenants`, because each seeded user belongs to one tenant.

## What you can now do

Open the user menu in the console and choose "Time zone". Pick a zone (for example `Europe/Berlin`) and every time on screen reads in it and names it. Choose "Use tenant default" and the times go back to the organisation's zone. A colleague who changed nothing still sees the organisation's zone. The same API is `GET` and `PUT /api/v1/me/time-zone`, and `GET /api/v1/me` returns the value as `time_zone`.

## Seed (once)

From the repository root, on the story branch, with Docker, Go and Node.js:

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh          # build, empty volumes, every service healthy
sh docs/acceptance/guide/tools/seed.sh        # tenants A and B, their users
sh scripts/acceptance/s58.sh                  # every check below; ends with "s58: PASS"
```

On ports other than the defaults, the browser part also needs the console's origin in the `webOrigins` of Keycloak's `nava-web` client. The dev realm lists only `http://localhost:18080`, so without it sign-in ends with "Sign-in could not be completed". The recorded run used core port 28080 and added that origin to its own Keycloak.

The rest of this section is for checking by hand.

Set tenant A's zone to `Asia/Kolkata` (the story's "acme"), as `admin@tenant-a.test`. Shell helpers used below:

```sh
CORE=http://localhost:${NAVA_CORE_PORT:-18080}; KC=${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}
tok() { curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
  -d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" | node -e 'process.stdout.write(JSON.parse(require("fs").readFileSync(0,"utf8")).access_token)'; }
ADMIN=$(tok admin@tenant-a.test dev-only-admin-a)   # tenant A's admin
ALICE=$(tok alice@tenant-a.test dev-only-alice)     # tenant A's fulfiller
REQ=$(tok requester-emea@tenant-a.test dev-only-requester-emea)   # tenant A's requester (password: see docs/acceptance/guide/bruno/environments/local.bru)
BOB=$(tok bob@tenant-b.test dev-only-bob)           # tenant B
etag() { curl -fsS -D - -o /dev/null -H "Authorization: Bearer $1" "$CORE$2" | sed -n 's/^[Ee][Tt][Aa][Gg]: *//p' | tr -d '\r'; }
put() { # <token> <path> <etag> <key> <json>
  curl -sS -w '\n%{http_code}\n' -X PUT -H "Authorization: Bearer $1" -H "Content-Type: application/json" \
    -H "Idempotency-Key: $4" -H "If-Match: $3" --data "$5" "$CORE$2"; }
put "$ADMIN" /api/v1/tenant/settings/time-zone "$(etag "$ADMIN" /api/v1/tenant/settings/time-zone)" s58-tenant-$$ '{"time_zone":"Asia/Kolkata"}'   # expect 200
```

(If a password differs on your stack, the realm's dev-only users are listed in `docs/acceptance/guide/bruno/environments/local.bru`.)

## Acceptance criteria

| # | Criterion (TICK-1450) | Steps | Expected |
|---|---|---|---|
| AC1 | The fulfiller who never set a zone sees the tenant zone. | **API:** `curl -H "Authorization: Bearer $ALICE" $CORE/api/v1/me`. **Console:** sign in as `alice@tenant-a.test`, user menu > "Time zone". | `time_zone` is `null`, `tenant_time_zone` is `Asia/Kolkata`. The dialog reads "Times are shown in Asia/Kolkata." |
| AC2 | Setting `Europe/Berlin` changes every time for that person only. | **API:** `E=$(etag "$ALICE" /api/v1/me/time-zone)`; `put "$ALICE" /api/v1/me/time-zone "$E" s58-set-$$ '{"time_zone":"Europe/Berlin"}'`; then `GET /api/v1/me` as Alice and as the requester. **Console:** as Alice, user menu > "Time zone", pick `Europe/Berlin`, Save. Reload. In a second window, sign in as the requester. | `PUT` is `200` and returns the new `ETag`. Alice's `/me` has `time_zone: "Europe/Berlin"`, the requester's has `null`. After the reload Alice's dialog reads "Times are shown in Europe/Berlin."; the requester's reads `Asia/Kolkata`. |
| AC3 | "Use tenant default" goes back to the tenant zone. | **API:** `put "$ALICE" /api/v1/me/time-zone "$(etag "$ALICE" /api/v1/me/time-zone)" s58-clear-$$ '{"time_zone":null}'`. **Console:** user menu > "Time zone" > "Use tenant default: Asia/Kolkata" > Save. | `PUT` is `200` with `time_zone: null`; `/me` returns `null`; the dialog reads `Asia/Kolkata` again. |
| AC4 | An unknown zone is refused with `422` and changes nothing. | `put "$ALICE" /api/v1/me/time-zone "$(etag "$ALICE" /api/v1/me/time-zone)" s58-bad-$$ '{"time_zone":"Mars/Olympus"}'`; repeat with `Local`. Then `GET /api/v1/me/time-zone`. | Both are `422` with code `invalid_time_zone` and `errors[].pointer` `/time_zone`; the value is not echoed. The `GET` still returns the value from before. |
| AC5 | The same person in a second tenant has a separate setting. | Set Alice's zone to `Europe/Berlin` (AC2). Then as Bob (tenant B): `curl -H "Authorization: Bearer $BOB" $CORE/api/v1/me`. Then aim Alice's token at tenant B: `put "$ALICE" "/api/v1/me/time-zone?tenant_id=<tenant B id>" "$E" s58-x-$$ '{"time_zone":"Asia/Tokyo"}'` with an extra `-H "X-Tenant-Id: <tenant B id>"`; a body with `"tenant_id":"<tenant B id>"` must be `400`. | Bob's `/me` has `time_zone: null`. The request aimed at B changes only Alice's own row in tenant A (`GET` as Alice shows `Asia/Tokyo`, Bob's `/me` still `null`); the body naming a tenant is `400 unknown_field`. (The seeded realm gives each user one tenant, so "the same person in two tenants" is covered by the integration test `TestMyTimeZoneSamePrincipalTwoTenants`; here the probe shows a token cannot reach another tenant's row.) |

## Further checks (each `put` as Alice unless noted)

| Check | Expected |
|---|---|
| `put` with `If-Match` empty | `428 if_match_required` |
| `put` with `If-Match: "stale"` | `412 version_conflict`, with the current `ETag` header |
| `put` with a body naming `principal_id` (another person's id, for example the requester's `user_id` from their `/me`) | `400 unknown_field`; the requester's `/me` is unchanged |
| `put` with no `Idempotency-Key` | `400 validation_failed`, pointer `/header/Idempotency-Key` |
| Repeat one `put` with the same `Idempotency-Key` | the same stored `200`; written once |
| Console: pick a zone and force a refusal (stop the API, then Save) | an error shows in the dialog; with the API back, Save again sends the same `Idempotency-Key` |
| Integration (service-account) token `PUT` | `403` (covered by `TestMyTimeZoneIntegrationPrincipal`; the seed has no service account) |

The Bruno collection has the same API checks as folder `S58` (`docs/acceptance/guide/bruno/S58/`; needs `tools/seed.sh`, ends by clearing Alice's zone).

## How a check can fail

AC1 fails if `time_zone` is not `null` for a person who never set one, or a time shows no zone name. AC2 fails if the requester's times change, or a reload loses Alice's zone. AC3 fails if a cleared zone leaves a time in `Europe/Berlin`. AC4 fails on any status but `422`, or if the stored value changed. AC5 fails if Bob's `/me` shows any zone Alice set, or a body or header naming tenant B changes anything but Alice's own row.

## Not included

Business hours and SLA clocks, notification or export zones, and provisioning zones from the identity provider (ADR-013-A1 A1-5, A1-6c: rules for future designs).
