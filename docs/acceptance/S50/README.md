# S50 acceptance kit: requester actions and tenant theme

Story TICK-1399 · task TICK-1406 (P8A2-05) · ADR-007-A2 (A2-5, § Theme), ADR-010-A6 (`transition` rule), PLAN-008-A2.

**Result: PASS** on a fresh stack at `0793133d2` (images on tag `0793133d256b`, 13 `nava/*` containers), 2026-12-11, by the Quality, Testing & CI Advisor: 43 requests, 100 of 100 checks, run twice on the same stack. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt).

The first run of the kit failed on three steps, all mistakes in the kit and none in the product: S50.3 signed in as a tenant B admin the realm does not have (and S50.24 then read the theme with no valid token), and S50.11 expected an `instance` that this 404 leaves out on purpose. They now use Bob (tenant B) and the documented 404.

## What you can now do

As tenant A's admin, save a brand theme (accent colours, corner radius, font) with `PUT /api/v1/tenant/settings/theme`, read it back with `GET`, and get a clear 422 naming the failing colour pair and its ratio when a theme makes text hard to read. As the seeded requester, reopen your own resolved incident and cancel an open one, and nothing else. Tenant B never sees tenant A's theme.

## Try it

From the repository root, on the story branch, with Docker, Go and Node.js:

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh          # build, empty volumes, every service healthy
sh docs/acceptance/guide/tools/seed.sh        # tenants A (acme) and B (globex), their users
```

Run it headless with `sh docs/acceptance/guide/tools/api-test.sh S50`, or open the Bruno collection in `docs/acceptance/guide/bruno/` with the `local` environment and run the folder **S50**. It signs in as the requester (`auditor@tenant-a.test`), tenant A's admin and Bob (tenant B), raises its own incidents, and ends by clearing the theme, so it runs again on the same stack.

## Acceptance lines (TICK-1399)

| # | Line | Bruno steps | Expected |
|---|---|---|---|
| 1 | The requester lists the moves on their own resolved incident and sees "Reopen"; `POST {to: in_progress}` returns state and version; the incident shows `in_progress`. | S50.5 to S50.7 | `200`, a `Reopen` label to `in_progress`, no `cancelled` offered; `{state, version}` only; the record reads `in_progress` at that version. |
| 2 | Moving it to `resolved`, or sending `priority` in the body, is refused and nothing changes. Another requester's incident answers "not found". | S50.8 to S50.11 | `403 forbidden`; `400 unknown_field`; version, state and audit trail unchanged; `404 not_found`. |
| 3 | "Cancel request" works on an open incident; on a resolved one it is not offered and is refused. | S50.12 to S50.15 | `200` to `cancelled`; not listed on the resolved one; `403 forbidden`. |
| 4 | The admin saves a theme and reads it back; unreadable button text returns 422 naming pair and ratio; a non-admin may read it but gets 403 on `PUT`. | S50.16 to S50.23 (S50.21a: a non-admin reads it) | `200` with an `ETag`; `422 theme_contrast` with `mode`, `pair` `on-accent/accent`, `ratio`, `required` 4.5; `422 theme_invalid` naming token and reason, never the value; `403` on `PUT` for a non-admin (who can still `GET`); `428`; `412`. |
| 5 | A theme saved in `acme` is never returned to `globex`. | S50.24 | Tenant B reads `{"light":{}}`. |

The integration tests behind these lines are in `internal/server/tenanttheme_integration_test.go` (theme) and `internal/server/records_transitions_integration_test.go` (transitions). The theme grammar's regression corpus is `tokens/test/theme-corpus.json` (spike S3: 0 injection items accepted).

## Isolation check

Bob (tenant B) against tenant A's incidents, S50.15a to S50.15m. He can cancel his own incident (the control), so a refusal comes from the tenant boundary.

| Bob tries | Result |
|---|---|
| List the moves on A's resolved and A's open incident | `404 not_found`, byte for byte the answer for an unknown id |
| Reopen A's resolved one and cancel A's open one, with the real `ETag` and a comment | The same `404`, byte for byte |
| Afterwards, read as A's admin | State, version and audit trail unchanged; no comment written |

## Not included

- The requester's buttons and the themed portal pages: this story is the API only.
- Tenants that already have an incident policy do not get the Reopen and Cancel rules (`PublishIfNone`); their admin adds them.
- The two tenants come from `seed.sh`, which publishes the default rules with onboarding's own code (`nava-onboard reconcile-default-acl`), not from a full onboarding.

## Release gate

`cmd/nava-themecheck` re-runs the contrast check over stored themes against the current `@nava/tokens` defaults. The `tokens` CI job runs it over `tokens/test/theme-fixtures.json`; the production dump step is in `docs/quality/release-checklist.md`.
