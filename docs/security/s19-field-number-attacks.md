# S19 field tokens: masked values through record numbers (P6-16)

TICK-682, story TICK-678 (S19). Design: ADR-005 §3.4 [Sec C5-C7], I5. The attacker is a tenant admin, or a user with a valid token for one tenant. The question: can any role read a masked field's value because the record number shows its code (`VISA/BLR/26/01/11`)?

Each attack is an integration test in `internal/server/field_number_attack_integration_test.go`. It runs the real nava-core handler over a throwaway PostgreSQL as `nava_app`, through `scripts/ci/test-integration.sh`. The TICK-679, TICK-680 and TICK-681 tests stay in force: `records_immutable_integration_test.go`, `pipeline/immutable_integration_test.go` (one test per write path), `numberformats_field_integration_test.go` and `access_mask_number_integration_test.go` (every mask trigger).

## Rows

| # | Attack | Guard | Test |
|---|---|---|---|
| 1 | Tenants A and B each own a `visa` type linked to their own `{field:branch}` format. B sends a coupled `PUT /entity-types/visa/access` (mask on `branch`, new definition on the default numbering), then A does the same. | The tenant comes from the token; RLS on every table; the type is looked up by key in the tenant's transaction. The rival's rows in `entity_definitions`, `entity_definition_versions`, `acl_versions`, `numbering_epochs`, `number_formats`, `number_format_versions` and `audit_log` stay byte-identical, and its pin does not move. | `TestFieldNumberAttackRivalTenantCoupledPublishTouchesOnlyItsOwnRows` |
| 2 | A schema-version upgrade drops a §3.4 rule from `branch` while the format still uses it: no `x-nava-immutable`, not required, no enum, an enum value with no code, or `x-nava-secret`. Sent through `POST .../versions` (format omitted, so the link is kept) and through a coupled `PUT .../access`. Then a PATCH changes a stored record's branch. | `checkFieldTokens` runs on every definition publish, on every route that publishes one. Some variants are refused earlier by the breaking-change or secret-in-content check. Nothing is written. The PATCH answers 422 `field_immutable` and echoes no value. | `TestFieldNumberAttackSchemaUpgradeCannotDropAFieldRule` |
| 3 | The mask comes first, the token second. `visa` is on a format without the field and masks `branch` (allowed). The format's next version adds `{field:branch}`. The admin moves `visa` onto it with "re-publish linked types" and with a direct link. | `checkFieldTokens` reads the type's current masks; rule `masked`. The pin stays and new numbers carry no code. | `TestFieldNumberAttackFieldTokenAddedAfterTheMaskIsRefusedOnEveryLinkRoute` |
| 4 | Reference-code tokens: `{ref:...}`, `{reference:...}`, `{code:...}`, `{field:a.b}`, `{field:a/b}`, `{field:Group}` on format create and format publish. A plain `{field:group_ref}` over a uuid reference property, required and immutable, is linked. | The template grammar knows only `{prefix}`, date parts, `{seq:N}` and `{field:<a-z key>}`. Rule 3 (enum) refuses the reference property at link. | `TestFieldNumberAttackReferenceCodeTokensAreRefusedAtEveryEntryPoint` |
| 5 | A mask publish and a `{field:branch}` link race on one type, 12 rounds. | Both publishes take the `entity_definitions` row `FOR UPDATE` before their re-check, so the second sees the first's commit. Exactly one wins each round; never a masked field in the current format. | `TestFieldNumberAttackMaskAndLinkRaceNeverLeaveAMaskedFieldInTheNumber` |

## Paths checked with no new test

- **A role created after the format.** A mask's subjects do not matter: any field mask on a format field is refused (rule 4 is conservative), and read is granted only by ACL policies, so a new role gains read only through `PUT .../access`, which re-checks. TICK-681's `TestNewRoleGainingReadOnAMaskedFormatFieldIsRefused` covers it.
- **Bulk and import writes.** No bulk or import route exists today. Every write path (create, PATCH, workflow writes through `recordports`, schema backfill materialize) goes through the pipeline's `immutableChanges`, tested per path by TICK-679. A future bulk or import route must go through the pipeline too.
- **Onboarding** publishes the default ACL with no masks (`PublishIfNone(..., nil)`).

## Guard removed, test red (shown on the PR)

With the immutable case of `checkFieldTokens` disabled, row 2 fails: the upgrade that drops `x-nava-immutable` answers 201, and the PATCH then changes the branch of `VISA/BLR/26/01/12` to `chennai`, so the number no longer matches the field.

## Finding F1: re-publish reports a field-rule refusal as internal_error

- **Attack:** a tenant admin re-publishes linked types onto a format version whose `{field:branch}` is masked on one type.
- **Status:** not exploitable. The type is refused, nothing is written.
- **Severity:** Low. The report line says `internal_error` instead of `number_format_invalid` with the rule, and the server logs ERROR for a normal refusal.
- **Fix:** map `*entitytypes.FieldTokenError` in `refusal` (`internal/server/numberformats_republish.go`).
- **Issue:** TICK-1253. **Test:** row 3.

```mermaid
sequenceDiagram
    participant C as Tenant admin
    participant API as nava-core
    participant DB as PostgreSQL (RLS)
    C->>API: PUT /entity-types/visa/access (mask branch)
    API->>DB: current format has no {field:branch}: accepted
    C->>API: PUT /number-formats/f (v2 adds {field:branch})
    C->>API: POST /number-formats/f/republish-linked {version: 2}
    API->>DB: checkFieldTokens: branch is masked
    API-->>C: 200, visa refused, code internal_error (F1)
```
