---
type: adr-erratum
id: ADR-012-E6
title: "Erratum E6 to ADR-012: the agent's text is stored under a hash with a secret key, one key per run"
status: ACCEPTED
date: 2026-12-26
accepted: 2026-12-26 (Solution Architect verdict, TICK-1348, PR #1486)
issue: TICK-1348
rfc: "none (Security's finding 3 on ADR-012-E4; the proposal is archived in docs/adr/ADR-012/E6/proposal.md)"
supersedes: none
amends: "[[ADR-012-ai-in-workflows]] D1a and D10; RFC-030 D26, D28, D37 (3), (4) and (5), §6 (agent_turn, agent_payload); [[ADR-012-E4-agent-plain-ids-and-adk-ceiling]] E4-1 and E4-2; [[ADR-024-E1-stop-ends-agent-run]] E1-6 and E1-7"
evidence: "docs/adr/ADR-012/E6/spikes/run-key/README.md; docs/adr/ADR-012/E6/spikes/missing-key/README.md; docs/adr/ADR-012/E6/spikes/replay-mark/README.md"
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer (round 1 APPROVE, on four changes; round 2 CHANGES, three text fixes; all included); Technical Architect (round 1 CHANGES, included; round 2 APPROVE, with four additions, included)"
---

# ADR-012 erratum E6: one key per agent run

**Status: ACCEPTED, 2026-12-26** by the Solution Architect, after the Technical Architect approved, Security's fixes went in with the same meaning, and the comprehension check.

**What changes:** our permanent records don't hold the text an AI agent worked with, only a fingerprint: a short code computed from that text. The code now also depends on a secret key, a random number that only our own programs can read. Each time an agent works on something, it gets a new key, and we delete that key right after the text.
**Why:** without a key, anyone who sees a fingerprint can guess short texts, such as "approved" or a known email address, and check each guess. That would work even after the text was deleted.
**What you'll see when it's done:** nothing yet, because the agent isn't built. Once it is, a test shows that the same text in two runs leaves two different fingerprints, and that a run's key is gone after its text is deleted.

**Codes used below:**
- **[ADR-012](ADR-012-ai-in-workflows.md)** = AI in workflows. **RFC D*n*** = its detailed decisions, in [RFC-030](ADR-012/rfc/RFC-030-ai-in-workflows.md): **D26** = the turn log, **D28** = audit and retention, **D37** = the converter. **[ADR-012-E4](ADR-012-E4-agent-plain-ids-and-adk-ceiling.md)** = how agent runs are addressed; **E4-1** = the three messages that may stay plain, **E4-2** = what the guard accepts, **E4-3** = how a run is created. **[ADR-024-E1](ADR-024-E1-stop-ends-agent-run.md)** = what a stop does to an agent run; **E1-6** = an agent that wakes after its run has ended, **E1-7** = the purge goes by the run's state. **S85** = the story that builds the secret store.
- **History** = the permanent record that Temporal, our workflow engine, keeps of a workflow. **Replay** = Temporal running the workflow code again against that record. **Continue-as-new** = its restart of a long workflow with a short history. **Worker's cache** = the workflows that a worker keeps in memory between two steps; one that falls out is replayed. **ADK** = the library that runs the agent's loop. **Interceptor** = our code around every workflow and activity. **Activity** = one piece of work outside the workflow code, such as a model call. **Future** = the pending result of an activity. **`nava.agent`** = the workflow that runs one agent step. **Converter** = our code that writes the agent's values to the table `agent_payload` and leaves a **reference** in the history. **Guard** = our check of what may enter a history. **Fails closed with the alert** = the work stops, nothing passes through, and an operator is told.
- **`agent_run`** = one row per agent run. It is **open** until `closed_at` is set, then **ended**. **`agent_turn`** = the turn log, one row per exchange with the model. Its rows form a **chain**: each `hash` includes the one before. **`chain_head`** = the last hash, also copied into the audit log. **Purge** = the job that deletes expired text, as role **`nava_purge`**. **Pass** = one run of that job. **`nava_worker`**, **`nava_app`** = the roles of our workers and of the API. **`nava.RunClosed`** = the error that says "this run has ended". **`nava.Opaque`** = the error the guard puts in place of one that may not enter a history.
- **Outside agent** = a customer's own agent, which we call; it has turns, but no `nava.agent` workflow. **Header tenant** = the customer id that travels, verified by our guard, with each workflow message. **`encoding`** = the SDK's name for how a value was turned into bytes, such as `json/plain`. **`reported`** = true for a turn that an outside agent told us about itself. **HMAC** = a hash made with a secret key. **JCS** = one fixed way to write JSON as bytes (RFC 8785). **‖** = joined together. **`0x00`** = a zero byte. **`42501`**, **`23503`** = PostgreSQL's errors for "not allowed" and "foreign key violated".
- **TICK-1348, 1353, 1354, 1357** = the tasks for the AI tables, the converter, the agent loop and the run view (the API that shows what an agent did).

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead. Tenant isolation (I1, I2): the new table has forced row security, and the tenant still comes only from the verified header. Retries have one effect (I7): kept, because a retry finds the same key and so the same reference. The others aren't touched.

## What was wrong

1. **References can be guessed.** RFC D37 (3) names a stored text by its plain SHA-256. Someone who can read histories, such as an operator, can hash likely texts and compare. The reference also stays in the history after the text is purged.
2. **`agent_turn` has the same flaw, for more people.** The planned run view returns `content_hash` to readers who may **not** see the text. And if `hash` is computed over the text itself, `hash`, `chain_head` and the audit entry leak in the same way.

## Decision

| # | Decision |
|---|---|
| **E6-1 · a key per run** | New tenant table `agent_run_key` with 32 random bytes from Go's `crypto/rand` per run. The activity that creates `agent_run` (E4-3) inserts the run first and the key in a second statement of the same transaction, both insert-or-get. **The key never changes.** This holds for outside agents' runs too, because they also have turns. |
| **E6-2 · references** (RFC D37 (3), (4); E4-2) | A reference is `{tenant, mac}`:<br/>`mac = HMAC-SHA-256(run key, "nava.agent_payload.v1" ‖ 0x00 ‖ encoding ‖ 0x00 ‖ bytes)`<br/>`agent_payload` belongs to one run: primary key `(tenant_id, run_id, mac)`, insert-or-get. The run id comes from the agent's own workflow id, never from the reference. On every load the converter checks that the reference's tenant is the header's, and that the HMAC of the loaded bytes is `mac`. |
| **E6-3 · the turn log** (RFC D26, D28) | `content_hash = HMAC-SHA-256(run key, "nava.agent_turn.v1" ‖ 0x00 ‖ turn_no ‖ 0x00 ‖ JCS(content))`, with `turn_no` in decimal digits. The number is there so that two equal turns don't show the same hash.<br/>`hash = SHA-256(prev_hash ‖ JCS(turn))`, where the turn holds `content_hash` **instead of** `content`. So the chain can be checked without the key, also after the text is purged.<br/>**The turn is exactly** `{tenant_id, run_id, turn_no, role, content_hash, tokens_in, tokens_out, latency_ms, cost_micros, reported, created_at}`, with the values that the row holds. Hashes and ids are lower-case text, hashes in hex. `created_at` is UTC in RFC 3339 with 6 decimals. The table is append-only, so the writer reads `now()` from the database first, in the same transaction, and inserts that same value. A repeated insert that finds its row already stored uses the **stored** `hash` and `created_at`, and the next turn continues from that hash. Integers stay below 2^53, the largest that JCS writes exactly. `prev_hash` goes in as its 32 raw bytes; for the first turn, these are zeros. A turn without content hashes JCS(`null`). |
| **E6-4 · no key for an ended run** | A restrictive INSERT policy for `nava_worker` on `agent_run_key` requires an open `agent_run` row. Without it, a late retry of the creating activity would make a new key after the purge. On an ended run the policy answers `42501`, even with `ON CONFLICT DO NOTHING`, so the activity checks first whether the run has ended and then returns `nava.RunClosed`. |
| **E6-5 · the purge** (E1-7) | Each pass looks for three things **separately, by the state of the run**: texts in `agent_payload`, `agent_turn.content` that isn't NULL, and keys. It never finds one through another. The purge policies on all three tables allow only runs that have ended and whose retention time is up.<br/>• Texts first, then keys in a later transaction. The key step skips runs that still have a text, and it deletes **one run per statement**, or with one savepoint per run.<br/>• If a text is being stored at that very moment, deleting the key fails with `23503`. That costs only this run, and the next pass removes both.<br/>• Once the key is gone, the foreign key refuses a late text. A late **turn** is still accepted, and the next pass clears it. |
| **E6-6 · who reads the key** | Only `nava_worker`. `nava_purge` can delete keys but not read them. **No API role can read `agent_run_key`.** If the run view needs to check stored text against `content_hash`, it uses a separate read-only role, and Security reviews that grant. |
| **E6-7 · a missing key** | The outcome is that of a missing text (E1-6): an ended run ends quietly, an open one fails closed with the alert. [Details below](#a-missing-key-e6-7), because the SDK panics when a value can't be encoded. |
| **E6-8 · the key in memory** | Held as `secret.Value`, which can't be printed or encoded. It never goes into a history, a log, a trace or an error.<br/>• **In the workflow:** when it starts, our interceptor puts a holder for the key into its context, and the converter finds it through `WithWorkflowContext`. The holder goes away with that execution, whether it completes or leaves the worker's cache. A `defer` clears the bytes as far as Go allows. There is no key cache for the whole worker.<br/>• **Cost:** the workflow reads the key at most once per execution. An activity that stores a text reads it once, in the same transaction. |

```sql
-- TICK-1348. Both tables: ENABLE and FORCE ROW LEVEL SECURITY, the usual tenant policies,
-- grants through db/grants.yaml, agent_run_key exempt in db/audited-tables.yaml.
CREATE TABLE agent_run_key (
  tenant_id uuid NOT NULL,
  run_id    uuid NOT NULL,
  key       bytea NOT NULL CHECK (octet_length(key) = 32),
  PRIMARY KEY (tenant_id, run_id),
  FOREIGN KEY (tenant_id, run_id) REFERENCES agent_run (tenant_id, id));

CREATE TABLE agent_payload (
  tenant_id  uuid NOT NULL,
  run_id     uuid NOT NULL,
  mac        bytea NOT NULL CHECK (octet_length(mac) = 32),
  encoding   text NOT NULL,
  bytes      bytea NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, run_id, mac),
  FOREIGN KEY (tenant_id, run_id) REFERENCES agent_run_key (tenant_id, run_id));

CREATE POLICY agent_run_key_open_run ON agent_run_key AS RESTRICTIVE FOR INSERT TO nava_worker
  WITH CHECK (EXISTS (SELECT 1 FROM agent_run r
    WHERE r.tenant_id = agent_run_key.tenant_id AND r.id = agent_run_key.run_id
      AND r.closed_at IS NULL));
```

### A missing key (E6-7)

In the Temporal SDK (v1.49.0, our pin), a converter that returns an error while it **encodes** causes a panic: for an activity's arguments, for the input of a continue-as-new, and for an error text. So "the converter returns an error" can't end an agent quietly. Three rules instead:

| When | Rule |
|---|---|
| **(a) Replay** | While `workflow.IsReplaying` is true, an encode in the workflow reads no key, computes no HMAC and writes no row. It returns a **mark** instead of a reference: one constant with no other content. The SDK doesn't use the value, because it compares a replayed command with its history by kind, name and id, never by input.<br/>• The converter reads `IsReplaying` at each encode and never remembers it. It never decodes a mark, not even during a replay.<br/>• The guard accepts a mark only during a replay.<br/>• The agent's code builds a continue-as-new and returns it in the same step, with no wait in between. When the workflow returns, the guard checks the input again: outside a replay, a mark is a denial with the alert. |
| **(b) A new write in the workflow** | Our outbound interceptor encodes first and hands the SDK the finished reference as `converter.RawValue`, which the SDK leaves unchanged. So nothing is encoded twice. The converter accepts a `RawValue` only if it is a reference in our own form, or a mark during a replay. Any other is a guard denial, because it would bypass "the Go type decides" (E4-1). A continue-as-new names the workflow type as a string, so that the SDK doesn't compare the `RawValue` with the function's parameters.<br/>If the key is missing, or the text is refused with `23503`, the interceptor looks at the run. **Ended:** it schedules nothing, returns a future that already holds `nava.RunClosed`, and marks the run as ended, so that our interceptor around the workflow ends it without an alert. A continue-as-new isn't sent in that case; the workflow ends instead. **Open:** a guard denial with the alert. |
| **(c) An error** | Error texts are stored in `agent_payload` too (RFC D37 (5)), so they also need the key. **Exactly two errors may go into the history plain: `nava.RunClosed` and `nava.Opaque`.** Each has one fixed text and no details, cause or stack trace. The failure converter builds them from constants, never passes on the error it was given, and never panics.<br/>• `nava.RunClosed` always goes in plain. Any other error that can't be stored is replaced: by `nava.RunClosed` if the run has ended, otherwise by `nava.Opaque`, with the alert. `nava.Opaque` keeps the original's retryable flag, so a short database outage doesn't fail an activity for good.<br/>• A guard denial raises its alert **before** its error is replaced, also when the run has ended.<br/>• **Which run:** the tenant and the run id come from the workflow id that the SDK passes in, never from the error or a reference. The guard already refuses any start or activity whose header tenant differs from that id (ADR-001, Annex A.2). If the id can't be read, the error becomes `nava.Opaque`, with the alert.<br/>• **A cancellation stays a cancellation, and a timeout a timeout.** Neither needs a third plain error: the SDK reports a cancelled activity or workflow in its own way, without the failure converter, and our interceptor removes the details. Activity timeouts are set by Temporal's server. |

Without (c), a stopped agent wouldn't end quietly. Its activity would answer `nava.RunClosed`, but the SDK would panic while encoding that, and the workflow would hear nothing until the activity's timeout ([check](ADR-012/E6/spikes/missing-key/README.md)). A **read** with a missing key follows E1-6: on an ended run, the converter reports "run ended" and the workflow ends without an alert; on an open run, it fails closed with the alert.

The purge policies and column grants that passed the check are in [the check's schema](ADR-012/E6/spikes/run-key/README.md#schema).

```mermaid
sequenceDiagram
  participant W as Worker
  participant DB as Database
  participant H as History
  participant P as Purge
  W->>DB: create the run, then its key
  W->>DB: store a text under its HMAC
  W->>H: reference only
  Note over DB: the run ends and its retention time passes
  P->>DB: delete the texts
  P->>DB: delete the key
  Note over H: the reference stays, but a guess can't be checked
```

**Why a key in the database is enough.** The people we protect against see the history, the run view or the audit log, but not our tables. Someone who can read the key table as the worker or the superuser can read the text too. After the purge, the live database holds no key to find; backups are E6-R3.

**What a key change does to replays:** nothing, because a key never changes. A replay, a retry and a continue-as-new all belong to the same run. A replay needs the key only to check the texts it loads (E6-7 (a)).

## Evidence

[Thirteen checks](ADR-012/E6/spikes/run-key/README.md) on PostgreSQL 16.10 with simplified tables, all as expected. They cover the grants, the policy of E6-4, the order of the purge, late texts and late turns, and an open run that a `DELETE` without `WHERE` doesn't touch. [Security](ADR-012/E6/critique/security-round1.md) also ran a late text and the key's deletion at the same time, in both orders: no text was left without a key.

[The missing-key check](ADR-012/E6/spikes/missing-key/README.md), on Temporal's dev server: with the key gone, an encoded error never reached the workflow, and a plain `nava.RunClosed` did. [Security's replay check](ADR-012/E6/spikes/replay-mark/README.md): marks stayed out of the history, except for a continue-as-new built before a wait. Rule (a) forbids that case; test 14 has to prove it. The Technical Architect showed in the SDK's source that a replay doesn't compare inputs, and [ran](ADR-012/E6/critique/technical-architect-round1.md) the policy of E6-4 on an ended run that still has its key.

**Not verified:** the real tables, converter and guard, rules (a) and (b), whether ADK passes `nava.RunClosed` on (test 8), one key deletion per run in E6-5, and how long a purge pass takes on large tables.

## Tests

| # | Test | Where |
|---|---|---|
| 1 | The same text in two runs gives two different references. The same content in two turns of one run gives two different `content_hash` values | TICK-1353; turns: TICK-1354 |
| 2 | A run can't store a text or a key under another tenant's run. `nava_app` and `nava_purge` can't read a key | TICK-1348, isolation suite |
| 3 | End a run, purge, repeat its creation: no key row. The same before the purge: `42501`, and the key is unchanged. Repeated while the run is open: the key stays the same | TICK-1348 |
| 4 | A text stored after the stop, before the key is gone: deleted in the next pass. After that: refused | TICK-1348 |
| 5 | A turn stored after the key is gone is cleared in the next pass | TICK-1348 |
| 6 | A pass that stops between the texts and the keys is finished by the next one. With two connections, a late text and the deletion of several keys **at the same time**: the other runs' keys are deleted, the late run's key goes in the next pass | TICK-1348 |
| 7 | `nava_purge` can't delete a key or a text of an open run, even with a `DELETE` without `WHERE` | TICK-1348 |
| 8 | The key is missing on an **ended** run: after a full replay, from the worker's cache, and for a new write. Each time the workflow completes, with no failed workflow task, panic, alert, model call or new `agent_payload` row. An activity that returns `nava.RunClosed` is heard at once, not after its timeout. One that is cancelled during the stop is seen as cancelled, not as an application error. With the pinned ADK, which must pass the error on without retrying it.<br/>On an **open** run: fails closed with the alert, for a read, a write and an error text | TICK-1353 |
| 9 | A reference from another run of the same tenant fails closed with the alert | TICK-1353 |
| 10 | The key, as raw bytes, hex or base64, appears in no history, log, trace or error | TICK-1353 |
| 11 | In a replay, the workflow reads the key at most once, however many turns there are. An activity that stores a text reads it once | TICK-1353 |
| 12 | The creating activity, repeated on an ended run, returns `nava.RunClosed`, because it looks before it inserts (test 3 is the bare insert) | TICK-1354 |
| 13 | The chain verifies before and after the text is purged, without the key. It fails when any chained column is changed, `reported` and `created_at` included.<br/>A turn's insert is repeated after its first attempt was committed: `chain_head` is the last stored `hash`, and the chain verifies | TICK-1357; the writer and the repeated insert: TICK-1354 |
| 14 | The guard refuses, with the alert: a mark outside a replay; a `RawValue` that isn't one of our references; a plain `nava.RunClosed` or `nava.Opaque` with another text, a cause, a stack trace or details, also if the detail is a UUID.<br/>A continue-as-new built before a wait and returned after it, with the worker's cache off: denied with the alert, and no mark is in the history | TICK-1353 |
| 15 | A reference with the wrong tenant on an ended run whose key is gone still raises the alert | TICK-1353 |
| 16 | Tenant A's header with a workflow id of tenant B: denied with the alert, and no row of either tenant is read or written | TICK-1353 |

No API operation is added or changed. The tables don't exist yet, so nothing is migrated.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| E6-R1 | Equal texts in one run share a reference, so a reader of the history can see **that** two values are equal, not what they are. If they already know one of them, they know the other | Security & Multi-Tenancy Reviewer | A run holds short texts about more than one person |
| E6-R2 | `chain_verified` in the run view won't notice a change to `content` alone, because the API can't read the key | Security & Multi-Tenancy Reviewer | An auditor or a customer needs proof of the text itself |
| E6-R3 | A backup made before the purge still holds both the text and its key, until that backup expires | Technical Lead | The backup period or the erasure rules change |

Texts are no longer shared between runs, which costs some storage. We have no figure for it.

## Rejected options

| Option | Why |
|---|---|
| Plain SHA-256 | Short texts can be guessed, even after they are deleted |
| One key per tenant (Security's first suggestion) | It outlives the text, so deleted text could still be guessed. Changing it means keeping old keys until the last run that uses them has ended |
| One key in a file, or in S85's secret store | The same, plus a key for operators to manage. The AI tables would have to wait for S85 |
| Random references instead of a hash | A retried step would store its text again under a new reference, and a load couldn't check that the bytes are the right ones |
| Let `nava_app` read the key for the run view | It serves every request, also for users who may not see the text. One mistake in a response would hand them the key |
| Return an error from the converter when the key is missing | The SDK panics, and the workflow task fails again and again |
| Keep the key until the workflow has ended in Temporal | Same as in ADR-024-E1: a stopped agent can sleep there for 30 days, and the key would outlive the text |

**Dissent:** none so far.

## Response, round 1

| Finding ([Security](ADR-012/E6/critique/security-round1.md)) | Answer |
|---|---|
| 1. Equal turns show the same `content_hash` | **Accepted** in E6-3, with test 1 |
| 2. A key can come back after the purge | **Accepted** in E6-4, with tests 3 and 12 |
| 3. The purge must not depend on the key | **Accepted** in E6-5, with tests 5 to 7. Added: the key step skips runs that still have a text, so that one late text doesn't hold up the other keys |
| 4. No API role reads the key | **Accepted** in E6-6. The effect on TICK-1357 is test 13 and E6-R2 |
| Missing key on write, key in memory, leak test | **Accepted** in E6-7 and E6-8, with tests 8 and 10 |

| Finding ([Technical Architect](ADR-012/E6/critique/technical-architect-round1.md)) | Answer |
|---|---|
| 1. An encode error panics, so a write can't end quietly (blocking) | **Accepted**: rules (a) and (b) of E6-7. **Extended** by (c): the same panic hits error texts, `nava.RunClosed` included |
| 3, 4. Key in memory, and what it costs | **Accepted** in E6-8 and test 11 |
| 5. Pin down the turn's fields | **Accepted** in E6-3, with three changes. `run_id` and `reported` are added, so that nobody can move a chain to another run, or change who reported a turn, without a trace. `created_at` is read **before** the insert, because the table is append-only. The first `prev_hash` is fixed |
| 6. One late text costs a whole batch of keys | **Accepted** in E6-5 and test 6 |
| 7. `42501` also before the purge | **Accepted** in test 3 |

**Comprehension check**, two fresh readers: no blocker, and both read the decision correctly. Changed because of their questions: the plain header, five terms, how `prev_hash` is joined, what a continue-as-new and a read do without a key, and several lines of the explainer.

## Response, round 2

| Finding | Answer |
|---|---|
| [Security](ADR-012/E6/critique/security-round2.md) 1: a mark can reach the history through a continue-as-new | **Accepted** in (a), with test 14 |
| Security 2: `nava.Opaque` is plain too, and a denial must not lose its alert | **Accepted** in (c), with tests 14 and 15 |
| Security 3: which tenant the failure converter uses | **Accepted** in (c), with test 16 |
| [Technical Architect](ADR-012/E6/critique/technical-architect-round2.md) A: `RawValue`; C: a repeated turn insert; D: `tenant_id` in the turn | **Accepted** in (b) and E6-3, with tests 13 and 14 |
| Technical Architect B: a replacement keeps the kind of failure | **Accepted, without more plain errors.** Security allows exactly two. In the SDK (v1.49.0), a cancelled activity is answered without the failure converter (`internal/internal_task_pollers.go`, `RespondActivityTaskCanceledRequest`), so its kind is kept anyway. Test 8 checks it |

## Competitive Gate (ADR-008)

**Result:** N/A. Internal mechanics of a feature that isn't built. Parity: I1–I9 unchanged.
