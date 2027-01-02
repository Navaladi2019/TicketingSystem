---
title: "Core: record write pipeline (write, read, list)"
section: system
status: delivered
normative: docs/architecture/record-write-pipeline.md
sources: [internal/server/history_outside.go, internal/server/person_labels.go, docs/architecture/record-write-pipeline.md, docs/architecture/tenant-tx-batching.md, internal/records/pipeline/pipeline.go, internal/records/pipeline/batch.go, internal/records/pipeline/audit.go, internal/records/pipeline/read.go, internal/records/store/store.go, internal/records/store/batch.go, internal/records/store/unique.go, internal/records/store/list.go, internal/server/records.go, internal/server/records_patch.go, internal/server/records_list.go, api/errors.yaml, internal/records/pipeline/code.go, internal/workflow/recordports/materialize.go, internal/records/pipeline/effective.go, internal/server/records_list_backfill.go, internal/records/pipeline/comments.go, internal/records/store/comments.go, internal/server/records_comments.go, internal/workflow/recordports/recordports.go, internal/records/pipeline/transition.go, internal/server/records_transitions.go, internal/records/pipeline/category.go, internal/records/actionrun/actionrun.go, internal/records/pipeline/actionrun.go]
packages: [internal/records/pipeline, internal/records/store, internal/server, internal/records/actionrun]
adrs: [ADR-001, ADR-004, ADR-005, ADR-009, ADR-007-A2, ADR-010-A6, ADR-015, ADR-010-A7, ADR-017-E1, ADR-012, ADR-024, ADR-019, ADR-019-A3]
stories: [S29, S12, S19, S36, S50, S59, S69, S70, S72, S80]
invariants: [I1, I4, I5, I6, I7, I9]
operations: [createRecord, patchRecord, getRecord, listRecords, getRecordHistory, addRecordComment, listRecordComments, addRecordLink, listRecordLinks, listRecordTransitions, transitionRecord, runRecordAction, listRecordDecisions]
tables: [records, record_write_keys, idempotency_keys, audit_log, record_counters, record_shares, groups, comments, record_links]
tests: [TestWriteTakesTheTenantFromTheTransaction, TestWriteRefusesAnActorOfAnotherTenant, TestCrossTenantWritesRefused, TestIdempotencyKeyReplays, TestIdempotencyKeyIsScopedByPrincipal, TestIdempotencyKeyMismatchConflicts, TestUpdateOfAnUnreadableRecordIsNotFound, TestFieldCheckRunsBeforeValidationAndTheStateModel, TestCreateValidatesBeforeWriting, TestIncidentTransitions, TestWriteChecksTheRowBeforeAndAfter, TestUniqueConcurrentCreatesOneWins, TestEveryWriteBumpsVersionOnce, TestConcurrentUpdatesOneWins, TestAuditAndSinkInTheWriteTransaction, TestDiffIsBuiltFromStoredJSONB, TestSecretInRecordDiffIsRefused, TestInsertRecordAsExpected, TestCreateRollsBackAtEveryStage, TestPipelineKill, TestFixedColumnsOnlyInTheirColumn, TestRecordWritersOnlyInPipeline, TestCompileReadAgreesWithAllows, TestTwoWritesPerTransactionDeadlockIsRetryable, TestMaterializeWritesMissingDefaultsOnce, TestMaterializeRecordHoldingTheKeyWritesNothing, TestMaterializeRefusalsWriteNothing, TestMaterializeLosesToALiveWrite, TestMaterializeRefusesEverythingButTheBackfill, TestErrorCode, TestEffectiveAppliesDefaultsToACopy, TestEffectiveUnderReadsTheStoredVersionOnlyWhenItIsNotCurrent, TestApplyDefaultsOnlyInHelper, TestEveryRecordSurfaceReturnsTheEffectiveValue, TestAMaskedFieldNeverShowsItsDefault, TestAddCommentWritesOneAuditEntryAndLeavesTheRecordAlone, TestAddCommentRefusalsWriteNothing, TestAddLinkRules, TestAnAuthorizerWithoutTheInternalCheckRefusesWorkNotes, TestAddLinkRefusesATargetOfAnotherTypeAndAnUnknownLinkType, TestCanInternalOfAnotherTenantsPrincipalIsForbidden, TestAnyFailedStatementFailsTheWholeCommentOrLink, TestAddCommentVisibilityAndRefusals, TestAddCommentReplayWritesOnce, TestListCommentsHidesWorkNotesFromTheRequester, TestHistoryHidesWorkNoteEntriesFromTheRequester, TestLinks, TestAnUnreadableTargetInTheCallersOwnTenantIsTheMissingTarget, TestImmutableChanges, TestImmutableRefusedOnEveryUpdatePath, TestImmutableFillFromAbsentOnce, TestImmutableAddedByLaterVersion, TestImmutableMaterializeFillsFromAbsent, TestMaterializedRefusesImmutableChange, TestImmutableNeverAnswersForAMaskedField, TestWorkflowWriter_ImmutableIsValidationRejection, TestPatchImmutableFieldIs422AndWritesNothing, TestErrorCodeFieldImmutable, TestDecideTransition, TestDecideTransitionChecksWriteOnTheRowAfterTheMove, TestDecideTransitionMaskCheckFailsClosed, TestTransitionRequesterReopensOwnResolvedRecord, TestTransitionRefusesWhatNoRuleGrants, TestTransitionsOfAnotherTenantsRecordAreNotFound, TestTransitionsGetAndPostAgree, TestTransitionRuleToARemovedStateGrantsNothing, TestTransitionWritesTheSameOutboxAndAuditAsPatch, TestTransitionResponseHoldsNoRecordBody, TestTransitionCommentIsPublicAndAtomic, TestTransitionIdempotencyAndIfMatch, TestTransitionLabelsFollowAcceptLanguage, TestTransitionsHonourAMaskOnState, TestTransitionsOfAnotherRequestersRecordAreNotFound, TestTransitionRefusalsWriteNothing, TestTransitionLosingARaceIsStaleAndLeavesNoComment, TestActionRunsInOneAuditedSave, TestActionRefusalsWriteNothing, TestActionNeedsEveryWriteRight, TestRecordUpdateOfTooManyValuesIsRefused]
---

## Purpose

`pipeline.Write` is the only way to create or update a record (ADR-001 I4).
It runs inside the caller's `tenancy.InTenantTx` transaction and never
commits, so the record, its write key, its audit entry and whatever the
`EventSink` wrote commit together or not at all. Reads go through
`pipeline.Get` and `pipeline.List`; only the pipeline imports
`internal/records/store`. The rules are in the normative
[record-write-pipeline.md](../../../architecture/record-write-pipeline.md).

## Entry point

- HTTP: `createRecord` (`handlers.CreateRecord`, `internal/server/records.go`),
  `patchRecord` (`internal/server/records_patch.go`), `getRecord`,
  `listRecords` (`internal/server/records_list.go`).
- Go: `(*pipeline.Pipeline).Write(ctx, tx, pipeline.Command)` in
  `internal/records/pipeline/pipeline.go`; `pipeline.Get`, `pipeline.QueueGet`
  and `pipeline.List` in `internal/records/pipeline/read.go`.
- Other writers (workflows, rules) call the same `Write` with a system
  `Source`; the architecture test `TestRecordWritersOnlyInPipeline` fails on
  any other writer of `records`. A customer's claim of a guest's ticket (S72,
  `moveTicket`, `internal/server/guest_codes.go`) is one too: it changes the
  requester with a system `Source`, so the access policy isn't checked, and the
  audit entry still names the customer.

```mermaid
flowchart TD
    A["Command.check<br/>(op, source, key, causation)"] --> B["tenancy.TenantOf(tx)<br/>Actor.TenantID must match"]
    B --> CD{"Causation.Depth > limit?"}
    CD -- yes --> TD["rejectTooDeep<br/>(see core-cascades)"]
    CD -- no --> PF["prefetch: definition id, write key,<br/>current definition, policy (batch.go)"]
    PF --> RP{"replay(pre, cmd)<br/>record_write_keys hit?"}
    RP -- same write --> RR[earlier Result]
    RP -- other write --> IC[ErrIdempotencyConflict]
    RP -- none --> OP{op}
    OP -- create --> C1["canWriteFields (masks)"]
    OP -- update --> U0["store.Get, SharesFor, CanRead<br/>unreadable = ErrNotFound;<br/>version == ExpectedVersion"]
    U0 --> U1["mergePatch, canWriteFields"]
    C1 --> V["ApplyDefaults, Validate,<br/>state model"]
    U1 --> V
    V --> S["Record.Split fixed columns;<br/>defaultRequester (create)"]
    S --> W["canWrite(before, after)"]
    W --> UQ["checkUnique: advisory xact lock + SELECT<br/>checkGroup: groups live"]
    UQ --> N{create of a gaps type?}
    N -- yes --> AL["allocate: tenancy.AllocTx<br/>(see core-numbering)"]
    N -- no --> WR
    AL --> WR["INSERT (asserted, at commit) or<br/>UPDATE ... WHERE version = expected"]
    WR --> K["record_write_keys row (keyed system writes)"]
    K --> AU["appendRecordEntry -> audit.Append"]
    AU --> EV["EventSink.RecordChanged(tx, Event)"]
    EV --> RES[Result]
```

## Steps

| # | Step | Where | Invariant | Proving test |
|---|---|---|---|---|
| 1 | Check the command's shape: op and record, source, a user write with an idempotency key, a depth-0 write that names an origin (`Write` mints it), a workflow write at depth 0, an AI write without `source_ref` | `Command.check` | A cascade origin is minted, never given (ADR-001 A5) | `TestWriteRefusesBadCommands`, `TestDepthZeroWritesMintTheirOrigin` |
| 2 | Tenant from the transaction; an actor of another tenant is refused | `Pipeline.perform`, `tenancy.TenantOf` | I1, I2 | `TestWriteTakesTheTenantFromTheTransaction`, `TestWriteRefusesAnActorOfAnotherTenant`, `TestCrossTenantWritesRefused` |
| 3 | Prefetch in one batch (definition id, write key, current definition, ACL policy); on the HTTP create the same batch carries BEGIN and the request's idempotency claim | `Pipeline.QueuePrefetch`, `Pipeline.prefetch` (`batch.go`), `idempotency.ResolveClaim` in the handler | The claim is the transaction's first write | `TestCreateRecordFailureInFirstOrLastTripLeavesNothing` |
| 4 | Replay a keyed system write from `record_write_keys`, per principal | `replay`, `store.QueueWriteKeyByKey` | I7: a retry never acts twice | `TestIdempotencyKeyReplays`, `TestIdempotencyKeyIsScopedByPrincipal`, `TestIdempotencyKeyMismatchConflicts` |
| 5 | Update only: load the record, check read access (unreadable = not found), then the version | `write.update`, `store.Get`, `authz.SharesFor`, `ACL.CanRead` | No version or existence oracle | `TestUpdateOfAnUnreadableRecordIsNotFound`, `TestConcurrentUpdatesOneWins` |
| 5a | S36 (hook PR #1492, its caller PR #1529), an update by a workflow run only: with the record locked and before anything is written, check that the run is still open. A repeat of a saved step answers before this | `Command.AfterLock`, set by `recordports.Writer` to `workerguard.LockOpenRun` | A closed run writes nothing ([ADR-024](../adr/adr-024.md) D7) | `TestApplyStepWritesNothingOnceItsRunIsClosed`, `TestSavedStepRepeatsAfterItsRunClosed` |
| 6 | Mask write check on the caller's own data, before anything else can depend on a masked field | `write.canWriteFields` -> `ACL.CanWriteFields` | I5 (see [core-masks](core-masks.md)) | `TestFieldCheckRunsBeforeValidationAndTheStateModel`, `TestFieldNotWritableWritesNothing` |
| 7 | JSON Merge Patch (update), defaults, JSON Schema, state model | `mergePatch` (`patch.go`), `Compiled.ApplyDefaults`, `Compiled.Validate`, `Compiled.AllowsTransition` | I4: validation before every write | `TestCreateValidatesBeforeWriting`, `TestInvalidCreateWritesNothing`, `TestIncidentTransitions` |
| 7a | S19: an update or materialize keeps the stored value of every `x-nava-immutable` property: after the mask check and defaults, before validation; create is untouched | `immutableChanges` (`pipeline.go`), in `write.update` and `materialized` | ADR-005 §3.4 rule 2 (C7); a refusal never reveals a masked value | `TestImmutableRefusedOnEveryUpdatePath`, `TestImmutableNeverAnswersForAMaskedField`, `TestMaterializedRefusesImmutableChange` |
| 7b | S19: a create of a type whose format has `{field:<key>}` tokens binds the record's codes after validation | `Compiled.Bind` in `write.create` | See [core-numbering](core-numbering.md) | `TestCreateBindsAFieldFormatAfterValidation` |
| 8 | Split fixed columns out of `data`; default `requester_id` to the caller on a user/AI create | `store.Record.Split`, `write.defaultRequester` | A fixed property is stored only in its column | `TestFixedColumnsOnlyInTheirColumn` |
| 8a | Create only: set `org_unit_id` to the requester's primary unit, or NULL with no requester or no primary unit (S31, ADR-010 D8). Set before the write check, so `CanWrite` judges the row as stored; a body that names `org_unit_id` is `422 field_not_writable`. The create audit payload carries it; it is never recomputed | `write.resolveUnit`, `store.PrimaryUnit` | A record never gets another tenant's unit | `TestCreateSetsOrgUnitFromRequestersPrimaryUnit`, `TestCreateWithoutPrimaryUnitLeavesOrgUnitNull`, `TestCreateRefusesOrgUnitInBody`, `TestOrgUnitStaysWhenRequesterMoves`, `TestOrgUnitOnEveryInsertPath`, `TestRecordNeverGetsAnotherTenantsOrgUnit` |
| 9 | Row write check on before and after rows, then (ADR-010-A7) each field the caller wrote must be listed by a `write` policy admitting each row: `403` before `422 field_not_writable`. The written fields are `callerWrites`: the create body before defaults, or the patch keys whose value changes; never a server-made change. Runs before the unique and group lookups (skipped for `rule`, `workflow`, `function`, `system`) | `write.canWrite` -> `ACL.CanWrite`, `callerWrites` | I5 (see [core-acl](core-acl.md#write-fields-adr-010-a7)) | `TestWriteChecksTheRowBeforeAndAfter`, `TestOnlyTheSystemSourcesSkipTheAuthorizer`, `TestCallerWrites`, `TestRequesterPatchReplayWritesOnce` |
| 10 | Unique properties: `pg_advisory_xact_lock` on the canonical value, then a `SELECT`; assignment group must be live | `write.checkUnique`, `store.LockUnique`, `store.UniqueTaken`, `write.checkGroup`, `store.GroupLive`; batched on create by `write.checkCreate` | Safe under PgBouncer transaction pooling | `TestUniqueConcurrentCreatesOneWins`, `TestUniqueConcurrentUpdateAndCreateOneWins`, `TestCreateChecksEveryUniquePropertyInOneBatch`, `TestGroupLive` |
| 11 | Number (create): see [core-numbering](core-numbering.md) | `write.allocate` | I4: a refused create never moves the counter | `TestRefusedCreatesLeaveTheCounter` |
| 12 | Write: create `INSERT` (queued at commit and asserted against the 201, or sent now); update `UPDATE ... version = version + 1 WHERE version = expected` | `write.writeCreateAtCommit`, `store.QueueInsertRecordAsExpected`, `write.writeCreate`, `store.Update` | One version bump per write (optimistic concurrency) | `TestInsertRecordAsExpected`, `TestEveryWriteBumpsVersionOnce`, `TestCreateChecksWhatTheInsertStored` |
| 13 | Keyed write row, audit entry (diff built from the stored jsonb; secrets refused), event sink, all in the same transaction | `write.finish`, `store.InsertWriteKey`, `appendRecordEntry` -> `audit.Append`, `EventSink.RecordChanged` | I6 entry point: the sink runs in the write's transaction; the wired sink is `eventsink.Sink` (S11b), which starts and signals `nava.interpreter` runs | `TestAuditAndSinkInTheWriteTransaction`, `TestEventSink_CreateStartsTriggeredDefinitions`, `TestEventSink_SignalsOnlyWaitingRunsNeverTheWriter`, `TestDiffIsBuiltFromStoredJSONB`, `TestSecretInRecordDiffIsRefused`, `TestCreateRollsBackAtEveryStage`, `TestPipelineKill` |

## OpMaterialize: the schema backfill write

**S29, on the story branch `TICK-740/search-finish`** (ADR-009 D3 to D6;
TICK-917, merged with TICK-916). The [schema backfill
workflow](../workflows/schema-backfill.md) rewrites each record that lacks a
new default with `pipeline.Write` and `Op: OpMaterialize`. It is the same
pipeline, so the record is validated, versioned and audited like any other
write (I4).

| Rule | What happens |
|---|---|
| Command shape | The record id, an empty patch, `Source` system, `ActorSystem` `schema-backfill` (`pipeline.ActorSchemaBackfill`), and the job's causation. `Command.check` refuses a non-empty patch, another source, a principal, another `ActorSystem`, an idempotency key, a workflow ref or an expected version: the rewrite reads the current version itself (`TestMaterializeRefusesEverythingButTheBackfill`). |
| Nothing missing | The current version's defaults are applied to the stored payload and compared **before any SQL write**. If nothing changes, nothing is written, bumped or audited, and `Result.Written` is false (`TestMaterializeRecordHoldingTheKeyWritesNothing`). |
| Something missing | It writes through the update path: `version` + 1 (the ETag changes), `schema_version` becomes the current version, and `updated_at` is **kept**. One `update` audit entry, `actor_system = schema-backfill`, caused by the publish entry at its depth + 1, or a new origin for a rollout job (`TestMaterializeWritesMissingDefaultsOnce`). |
| No side effects | No `EventSink` call: no `on_updated` workflow starts, no signal, no outbox row (D6). |
| A live write wins | It runs `WHERE version = expected` like any update. A user edit that committed first makes it `ErrVersionConflict`, and the job leaves the id queued (`TestMaterializeLosesToALiveWrite`). |
| Failure codes | `pipeline.ErrorCode(err)` (`code.go`) gives a stable code that matches `^[a-z_]{1,64}$` and names what went wrong, never a value (`TestErrorCode`). **Stored** in `schema_backfill_failures.code`: `invalid_command`, `validation_failed`, `field_immutable` (S19), `unique_violation`, `illegal_transition`, `assignment_group_removed`, `forbidden` and `cascade_too_deep`. Any database error, from the pipeline or from the job itself, is stored as `db_error`. **Not stored:** `version_conflict` and `retryable` (the id stays queued), and `not_found` (`recordports.Materialize` turns it into "not written, no error": the record is gone and counts as `skipped`). |
| Who may call it | Only the schema backfill, through `internal/workflow/recordports` (`materialize.go`). `internal/schemabackfill` does not import the pipeline. |

Because `updated_at` is kept while `version` moves, "last updated" still means
the last change to the record's content (ADR-009 R8). An edit form left open
during the rewrite gets one `412 version_conflict` and re-reads (R2).

## Immutable properties (S19, story branch)

On the story branch `TICK-678/field-number-tokens` (TICK-679, ADR-005 §3.4
rule 2). For each property the **current** definition marks
`x-nava-immutable` (see [core-metadata](core-metadata.md)):

| Stored value (`before`) | Payload after the write | Result |
|---|---|---|
| absent or `null` | anything | allowed: set once (also records stored before the keyword was added, and the schema backfill) |
| a value | equal (`reflect.DeepEqual` on the decoded JSON) | allowed |
| a value | absent, `null` or not equal | refused: `*ErrFieldImmutable{Fields}`, nothing written |

There is no normalisation: the pipeline decodes with `UseNumber`, so `1` to
`1.0` is a change, and `"a"` to `"A"` is one. The check runs after
`canWriteFields`, so a caller who cannot write a masked field gets
`field_not_writable`, never an answer that depends on its stored value. It
runs on every update path: PATCH, workflow writes through `recordports`
(where it is a validation rejection, not retried) and `OpMaterialize`.
Create is untouched. Bulk and import routes do not exist yet; they must go
through `pipeline.Write` and inherit the check.

## Comments and links (S12)

**On the story branch `TICK-338/comments-notes-links`, not yet on `main`**
(TICK-905, PR #1024; contract on TICK-338, S12 D-3-22 to D-3-25 = PLAN-003
D-3-30 to D-3-33). Two entry points sit beside `Write` in
`internal/records/pipeline/comments.go`, under the same transaction rules:
the caller's `tenancy.InTenantTx`, the actor's tenant must be the
transaction's, and `Source` is `user` only.

```go
func (p *Pipeline) AddComment(ctx context.Context, tx pgx.Tx, cmd CommentCommand) (Comment, error)
func (p *Pipeline) AddLink(ctx context.Context, tx pgx.Tx, cmd LinkCommand) (Link, error)
```

| # | Step | Comment | Link |
|---|---|---|---|
| 1 | Command and tenant | `Source` other than `user`, no actor, record or type: `ErrInvalidCommand`; an actor of another tenant: `authz.ErrForbidden` | same |
| 2 | Record exists, is of the named type and is readable | else `authz.ErrNotVisible` (the one 404) | the source; same |
| 3 | Op check (S12 D-3-23) | `public`: `read` is enough; `internal` (work note): `CanInternal`, else `authz.ErrForbidden` | `CanWrite` on the source, else `authz.ErrForbidden` |
| 4 | Validation | empty or over 65,536 characters, unknown visibility: `*ErrValidation` | self link, unknown link type: `*ErrValidation` |
| 5 | Target (link only) | | must exist, be of the named type and be readable, else `ErrLinkTargetNotFound` (the cases are not told apart) |
| 6 | `INSERT`, then exactly one `audit.Append` (subject `comment` / `record_link`) | | a duplicate in either direction: `*ErrLinkExists` |

Neither touches the record: no `version` bump, no `If-Match`, no
`EventSink` call (S12 D-3-24). Every statement failing fails the whole call,
and a refusal writes nothing (`TestAddCommentRefusalsWriteNothing`,
`TestAnyFailedStatementFailsTheWholeCommentOrLink`).

**Reads.** `store.ListComments(ctx, tx, tenantID, recordID, includeInternal, after, limit)`
pages oldest first by `(created_at, id)`; a work note is filtered **in the
query** when the caller lacks `internal`, so pages, cursors and sizes never
reveal one. `store.ListLinks(ctx, tx, tenantID, recordID)` returns links with the record at
either end, oldest first, in one `source = $1 OR target = $1` query (at most `MaxLinks`, 1,000); the handler (`readableLinks`) swaps to
the far end and drops every link whose far end the caller cannot read, so it
is neither shown nor counted. Record history adds the comment and link
entries the caller may see; see [Audit](../database/audit.md).

**HTTP** (`internal/server/records_comments.go`). Writes are mounted
`authn -> ratelimit -> idempotency` like every write, so a replayed
`Idempotency-Key` returns the first response byte for byte. Checks run in the
records order: authn, entity type, record and read (one 404), then the op,
then the body.

| Operation | Route | Success | Errors |
|---|---|---|---|
| `addRecordComment` | `POST /api/v1/records/{entity}/{id}/comments` `{visibility, body}` | `201` comment | `404 not_found`; `403 forbidden` (a work note without `internal`); `422 record_invalid` |
| `listRecordComments` | `GET .../comments?cursor&limit` (limit 1 to 200, default 50) | `200 {items, next_cursor}`, oldest first | `404 not_found`; `400 invalid_cursor` |
| `addRecordLink` | `POST /api/v1/records/{entity}/{id}/links` `{target_entity, target_id, link_type}` | `201` link | `404 not_found` (source); `403 forbidden` (no `write` on the source); `422 link_target_not_found` (also a `target_id` that is not a UUID); `409 link_exists`; `422 record_invalid` |
| `listRecordLinks` | `GET .../links` | `200`, both directions, each with `other: {entity, id, number}` | `404 not_found` |

A comment is `{id, record_id, visibility, body, author_id, author_label, created_at}`; a
link is `{id, link_type, other, created_by, created_at}`. The 404 on these
routes carries no `instance`, so another tenant's record, an unreadable one
and a made-up id answer byte for byte alike.

## Person ids and labels (S69)

Built by [S69](../stories/s69.md) (TICK-1514,
[ADR-017-E1](../adr/adr-017-e1.md) E1-7). A comment has `author_id` and
`author_label`; a history entry has `actor_id` and `actor_label`. All four are
always present and may be null.

| Who reads | Whose entry | Id | Label |
|---|---|---|---|
| Staff or an integration | anyone's | the id | null |
| An outside user | their own | their id | null |
| An outside user | the system's | null | null |
| An outside user | staff's or an integration's | null | the tenant's support name, else its display name, else `Support` |
| An outside user | another outside user's | null | `Another person` |
| An outside user | a guest's, such as on a ticket they claimed (S72) | null | `Guest` |

The support name and `Another person` came with [S70](../stories/s70.md)
(TICK-1537, `TestOutsideLabelsAfterATicketMoves`), and `Guest` with
[S72](../stories/s72.md). The console and the widget accept a null id but do not show the label; the
support page does.

**History for an outside user** (`server.outsideHistory`) keeps only fields they
may read. It also drops every field that **any** version of the type used for the
assignee or group, because an audit entry does not say which version it was
written under. A requester field shows only their own id. An entry with nothing
left is dropped **before** paging, so a short page never hints at hidden activity
(`TestExternalHistoryDropsInvisibleEntriesBeforePaging`).

## Transitions: the state-only update (S50)

Delivered by [S50](../stories/s50.md) (TICK-1405,
[ADR-007-A2](../adr/adr-007-a2.md) A2-6 and A2-8). Two routes let someone change
a record's state without being allowed to edit it, which is how a requester
reopens or cancels their own request.

| Operation | Route | Success |
|---|---|---|
| `listRecordTransitions` | `GET /api/v1/records/{entity}/{id}/transitions` | `200 [{to, label}]`: the moves the caller may make now, possibly none |
| `transitionRecord` | `POST` on the same path, `{to, comment?}` | `200 {record_id, state, version}` with an `ETag`, **never the record**: the caller may not be able to read it in its new state |

**One decision for both.** `pipeline.DecideTransition` (`transition.go`) answers
`GET` and `POST`, so the list and the write never disagree **about
permission**. The write can still refuse an offered move, because it checks the
whole record against the current schema (last row of the answers below). A
caller who can read the record may move it to `to` when all three hold:

1. the type's state model has that edge;
2. field masks let the caller read and write the state property;
3. the caller has `write` on the record before **and** after the move, **or** a
   [`transition` rule](core-acl.md#the-op-transition-s50) matches.

An authorizer that cannot check a rule or a mask grants less, never more.

**It is the ordinary update.** `POST` calls `pipeline.Write` with
`Command.Transition` set and a patch of the state alone. The decision replaces
the mask check (step 6) and the row write check (step 9). Every other step is
the same as for a `PATCH`: version, audit entry, outbox event (I6) and cascade
limits (I9). There is no second `UPDATE` path, and `patchRecord` is unchanged:
changing `state` there still needs `write`.

**The comment** is added in the same transaction, so either both are saved or
neither is. It is always public. It is written *before* the move, because
afterwards the caller may no longer be able to read the record.

**`POST` answers, in check order:**

| Check | Answer |
|---|---|
| the record does not exist, is another tenant's, or cannot be read | `404 not_found`, the same for all three |
| `If-Match` missing or `*` | `428 if_match_required` |
| `If-Match` is not the current version | `412 version_conflict` with the current `ETag` |
| a member other than `to` and `comment` | `400 unknown_field`, not echoed |
| `to` missing, or `to` or `comment` of the wrong type | `422 record_invalid` |
| the decision above | `403 forbidden` |
| the comment is empty or too long | `422 record_invalid` at `/comment` |
| the stored record does not meet the current schema, e.g. it was saved before a field became required | `422 record_invalid` at `/data/...` |

Every refusal writes nothing. `Idempotency-Key` is required, and a retry gets
the first answer again (I7).

**Labels.** A transition in the state model may carry `label`, such as
`{"en": "Reopen", "fr": "Rouvrir"}`: up to 16 languages, 1 to 60 characters
each. For each language in `Accept-Language`, best first, the exact one is tried
and then its base (`fr-CA`, then `fr`); then `en`; then the state's name. A label
is the tenant's own text, so a screen must show it as text, never as HTML.

## Categories (S59)

Built by [S59](../stories/s59.md) ([ADR-015](../adr/adr-015.md) D4, D5, D8; TICK-1464). Code: `internal/records/pipeline/category.go`. A ticket of a type with [categories](core-metadata.md#categories-s59) is checked against the shared fields plus its own category's.

```mermaid
flowchart TD
    M[mask check on the caller's own data] --> P{does the write change<br/>the category?}
    P -- yes --> L["store.ReadDormant: dormant_data<br/>at the row's version, no lock"]
    L --> V["set aside what the new category lacks,<br/>bring back what it set aside"]
    V --> D[defaults, immutable check]
    P -- no --> D
    D --> H["category changed: a required field the caller<br/>may not read and did not send counts as missing (D8)"]
    H --> C["Validate + required + category_retired:<br/>one sorted list, 422 record_invalid"]
    C --> R[the rest of the pipeline, unchanged]
    R --> U["UPDATE; on a category change also dormant_data"]
```

| Write | Required category fields checked | `dormant_data` |
|---|---|---|
| Create | all of its category's | never |
| Category change | all of the new category's | read and written |
| Any other update | only those this write removes | never |
| `OpMaterialize` (schema backfill) | none | never |

- **Another category's field** is refused, rule `not_in_category`; a missing required one, rule `required`. Both are `422 record_invalid`, one entry per field, and nothing is written.
- **Changing category (D5).** Leaving: each field the new category lacks moves from `data` into `records.dormant_data`, under the category left: `{"hardware": {"device_model": "X1"}}`. Entering: each field takes the value sent, else the current one, else that category's set-aside value; then the category's entry is cleared. `null` counts as sent: it neither sets a value aside nor brings one back. When two categories share a field, its value is set aside under the category the ticket last left, and returns only with that category.
- **The server makes the moves**, so write masks do not apply to them (accepted risk AR-TICK-1457-01; the control is a write mask on the selector).
- **No leak by error (D8).** On a category change, a required field the caller may not read and did not send counts as missing, wherever its value is: the 422 is the same whether a set-aside value exists or not. A user who can neither read nor write a required field cannot move a ticket into that category.
- **Retired category.** Entering one, on a create or a change, is `category_retired` at the selector. A ticket already in it can be edited.
- **Old tickets.** A ticket that already lacks a required field added by a later publish can still be edited, as long as the save does not remove it (ADR-015 R1).
- **System sources** (workflows, rules, the backfill) have no user, so D8 does not apply to them; D4 and D5 do. A workflow step that sets another category's field fails with a validation error.
- **Concurrency.** `dormant_data` is read without a row lock at the version the write read; the `UPDATE ... WHERE version = expected` makes a stale save `412 version_conflict`, so two overlapping category changes never lose a set-aside value (`TestConcurrentCategoryChanges`, `TestCategoryChangeAndPlainSaveInTheOtherLockOrder`).
- **Reads.** `dormant_data` is not in `store.Record`, not in any API body, and not in the list page's column list. A filter on a set-aside field does not find the ticket: the index trigger copies only `data` (`TestSetAsideValuesAreNotReturnedOrFound`).
- **The audit entry** has no marker for the moves: see [Audit log](../database/audit.md#a-category-change-in-a-record-entry-s59).

Proving tests: `TestCategoryFieldsOnCreate`, `TestCategoryFieldsOnPatch`, `TestCategoryChangeSetsAsideAndRestores`, `TestRequiredFieldAddedByPublish`, `TestRetiredCategory`, `TestWriteMaskDoesNotStopAMove`, `TestHiddenRequiredFieldLooksMissingWhereverItIs`, `TestNullForAHiddenRequiredField`, `TestCategoryChangeVersionReplayAndTenant`, `TestBackfillLeavesSetAsideValues`, `TestOnlyACategoryChangeSendsDormantData`, `TestWorkflowStepAndCategories`, `TestCategoryRecordsSaveChangeAndRefuse`.

## Named actions (S80)

Built by [S80](../stories/s80.md) ([ADR-019-A3](../adr/adr-019-a3.md); TICK-1646). `internal/records/actionrun` runs a [named action](../workflows/named-actions.md) (`runRecordAction`). It doesn't write records itself. In one transaction it:

1. checks the rights, the inputs and the conditions, in the [order given there](../workflows/named-actions.md#the-order-of-the-checks);
2. calls `pipeline.Write` once, with all edits as one update, source `user` and the person as actor. So access rules, masks, schema and state model apply as for a `PATCH` (`TestActionRunsInOneAuditedSave`);
3. starts the action's workflows ([cascade bounds](core-cascades.md#a-start-by-a-named-action-s80));
4. writes the `action_run` entry with `pipeline.AuditActionRun`.

The save happens also when no field changes, for example when the action only starts a workflow. A record that the person couldn't write *as it would become* is 403.

## Read and list

- **Get**: `pipeline.Get` answers a record created in the same transaction from
  the memo, otherwise `store.Get`. The handler then calls `ACL.CanRead`
  (unreadable is the same 404 as missing) and shapes the body with
  `authz.Shape`. `pipeline.QueueGet` puts the read in the GET's single batch.
- **List**: the handler builds the predicate with `authz.CompileRead` (or
  `authz.ReadBranches` for one index-ordered branch per subject) and checks
  every filter and sort field with `authz.CheckQueryFields`, before any SQL.
  `store.List` (`list.go`) counts (capped at `TotalCap`) and pages by keyset
  over a `listable` column; a data-property filter reads the field-index side
  tables, and its count runs under `CountBudget` (the JSONB scan and
  `DataFilterTimeout` are gone).
- **Effective value (S29, ADR-009 D11).** Every surface that returns a record
  body returns its effective value: the fixed columns mapped in, the type's
  **current** defaults applied, and then the field masks. The one place that
  applies defaults for a read is `pipeline.Effective` / `pipeline.EffectiveUnder`
  (`effective.go`). The single read, the list, the PATCH response and the
  workflow `RecordReader` use it; the reader used to return stored bytes. A
  masked field never shows its default (`TestAMaskedFieldNeverShowsItsDefault`).
  `TestApplyDefaultsOnlyInHelper` fails on any other `ApplyDefaults` call
  outside `internal/records/pipeline` and `internal/metadata`, so a new
  surface has to use the helper. Audit diffs and snapshots still show the
  stored bytes.
- **`updated_at`** is the last change to the record's effective content. A
  schema backfill moves `version` (and the ETag) but not `updated_at`.
- **Filters during a backfill (S29, ADR-009 D12).** A side-table filter on a
  field the newest job defaults also returns records that lack it, in an `OR`
  or `UNION ALL` shape. See [Records](../database/records.md#filters-while-a-default-is-being-backfilled-s29-story-branch).
- Proving tests: `TestCompileReadAgreesWithAllows`, `TestBranchedStatements`,
  `TestCountBudget`.

## Errors

Written by hand from the mapping in `handlers.recordError`
(`internal/server/records.go`) and the PATCH handler
(`internal/server/records_patch.go`), statuses from `api/errors.yaml`. Every
pipeline error raised after the definition was read is wrapped in
`*pipeline.ErrAtVersion`, so error pointers are built from the version the
write used.

| Pipeline result | HTTP | `code` |
|---|---|---|
| `ErrNotFound` (also an unreadable record on update) | 404 | `not_found` |
| `authz.ErrForbidden` | 403 | `forbidden` |
| `*authz.ErrFieldNotWritable` | 422 | `field_not_writable` |
| `*ErrValidation` (incl. rule `audit_secret_in_diff`; S59 rules `not_in_category`, `required`, `category_retired`) | 422 | `record_invalid` |
| `*ErrFieldImmutable` (S19) | 422 | `field_immutable`: one entry per property, pointer `/data/<key>`, rule `immutable`, never a value |
| `*ErrIllegalTransition` | 422 | `illegal_transition` |
| `ErrAssignmentGroupRemoved` (a removed group, or another tenant's) | 422 | `assignment_group_removed`. The workflow writer (`recordports`) maps it to a validation rejection, so the run fails at once without a retry (ADR-013-A2 A2-5, S76) |
| `*ErrUniqueViolation` | 409 | `unique_violation` (names the property only) |
| `ErrVersionConflict` | 412 | `version_conflict` (current `ETag` re-read) |
| `ErrRetryable` (deadlock, serialization failure, allocation timeout) | 503 | `retry_later` |
| `*ErrNumberSpaceExhausted` (`overflow: refuse`, the scope is full; S18) | 409 | `number_space_exhausted` (`errors` `/entity`, `scope:<scope key>`). The handler appends one audit entry after the create's transaction has ended: see [core-numbering](core-numbering.md) |
| `ErrLinkTargetNotFound` (link target missing, unreadable, of another type or tenant; S12) | 422 | `link_target_not_found` |
| `*ErrLinkExists` (S12) | 409 | `link_exists` |
| `jsondiff.ErrTooLarge`: over 200,000 changed values or 32 MiB, or nested too deep | 422 | `change_too_large` ([why](../database/audit.md#how-large-one-change-may-be)) |
| foreign-key `23503` on a fixed column | 422 | `record_invalid` (rule `reference`) |
| `ErrInvalidCommand`, `*ErrIdempotencyConflict`, `outbox.ErrCascadeTooDeep` | 500 | `internal_error`: the HTTP handlers never send a key or causation, so these are system-writer results only |

The HTTP request's own `Idempotency-Key` is a separate layer
(`idempotency_keys`, `409 idempotency_key_reuse` / `idempotency_in_flight`),
not `record_write_keys`.

## Notes

- The handbook generator has no error-table block (the TICK-720 gate was
  cancelled), so the table above is written by hand from the two files named;
  check it against them when either changes.
- The round-trip layout of a create is on [core-tenancy](core-tenancy.md).

## Links

- Tables: [database section](../database/index.md).
- What the event sink starts: [workflows section](../workflows/index.md);
  cascade bounds on [core-cascades](core-cascades.md).
