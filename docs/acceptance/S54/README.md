# S54 acceptance kit: form layout in the ticket type definition

Story TICK-1424 · task TICK-1425 (P13A1-08) · ADR-014 L1 to L4.

**Result: PASS** on a fresh stack at `d15be4530` (images on tag `d15be4530bb9`, 13 `nava/*` containers), 2026-12-10, by the Quality, Testing & CI Advisor. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt).

| Check | Result |
|---|---|
| Steps 1 to 4 as tenant A's admin, twice | PASS, 20 requests and 55 tests each time |
| Steps 1 to 4 as tenant B's admin, the tenants swapped | PASS, 20 requests and 55 tests |
| Isolation | While one tenant's layout was published, the other tenant's Incident showed `"layout": null`, in both directions |
| Database after the three runs | No `schema_backfills` row; every published version is `compatible`; no refused publish left a version; every earlier ticket row kept its `version`, `schema_version` and `updated_at` |

One limit: step 4 compared at most two tickets per tenant, because a fresh stack starts with none. That no ticket changes on a larger set was not run.

## What you can now do

A tenant admin can arrange a ticket type's fields: up to 6 pinned at the top, named sections, and the short list a requester fills in on the portal, in steps if wanted. Publishing the arrangement makes a new version of the type and changes no ticket. There is no screen yet (S55); this is the API.

## Seed (once)

From the repository root, on the story branch, with Docker, Go and Node.js:

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh                    # build, empty volumes, every service healthy
sh docs/acceptance/guide/tools/seed.sh                  # tenants A and B, their users and types
sh docs/acceptance/guide/tools/api-test.sh S54          # every step below
```

Or open `docs/acceptance/guide/bruno` in Bruno, choose the `local` environment and run the folder **S54**. The folder ends by removing the layout, so it can run again.

The story's tenant `acme` is tenant A here, and its admin is `admin@tenant-a.test`. The seeded Incident type has no Category, Site, Room or Device name, so the first publish adds them as optional fields together with the layout.

To repeat the swapped run, seed tenant B's admin (`node docs/acceptance/S18/tools/kit.mjs admin-b`, then `docker compose run --rm --no-deps nava-groupsync --once`), and pass `--env-var` overrides for the `admin_a_*`, `alice_*` and `bob_*` users after `api-test.sh S54`.

## Acceptance steps

| # | Step (TICK-1424) | Requests | Expected | Fails if |
|---|---|---|---|---|
| 1 | Publish an Incident layout: Priority and Category pinned, sections "Location" and "Device", a two-step portal form. | S54.6, S54.7 | `201`, the next version, `"compat":"compatible"`, the layout in the answer. The same request again answers the same version. | The version is `needs_backfill`, or the repeat makes another version. |
| 2 | Read the type. | S54.8, S54.9 | The current version carries the layout; version 1 has `"layout": null`. `backfill` is what it was before step 1 (absent when there was none). | The layout is missing or changed, or a new backfill job is listed. |
| 3 | Publish a wrong layout. | S54.10 to S54.12, S54.15 | `422 invalid_layout`, one error each: `/definition/layout/pinned` `max_items` (7 pinned), `/definition/layout/portal/fields` `required:short_description` (a required field left out), `/definition/layout/pinned/1` `unknown_property`. The current version is still step 1's. | Any other status or pointer, or a new version. |
| 4 | Compare the tickets before and after. | S54.5a, S54.18 | The same tickets, each with the same `version`, `schema_version` and `updated_at`. | Any of them differs. |

To count in the database instead (step 4), before step 1 and after step 3:

```sh
docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) psql -U pgadmin -d nava -Atc "SELECT count(*), max(updated_at), md5(string_agg(id::text || version || updated_at, chr(44) ORDER BY id)) FROM records"'
```

## Further checks in the folder

| Request | Expected |
|---|---|
| S54.13 a user who is not an admin publishes a layout | `403 forbidden` |
| S54.14 a stale `If-Match` | `412 version_conflict` |
| S54.16 a tenant B user reads tenant B's Incident | `"layout": null`: tenant A's layout does not show |
| S54.17 a publish that says nothing about the layout | `201`, the layout is kept |
| S54.19 a publish with `"layout": null` | `201`, the layout is gone |

Every rule of ADR-014 L2, and another tenant's key (`404`), are covered by `internal/server/entitytypes_layout_integration_test.go`.

## Not included

The Layout tab and the forms that follow the layout (S55), and the AI layout drafter (S56).
