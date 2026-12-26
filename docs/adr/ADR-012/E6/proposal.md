# ADR-012-E6: the proposal that was reviewed (TICK-1348, 2026-12-26)

Copied from the issue. [ADR-012-E6](../../ADR-012-E6-one-key-per-agent-run.md) replaces it where the two differ.

**Proposal: use a keyed hash (HMAC-SHA-256) with a new random key for each agent run. The key is stored in our database and deleted together with the run's text.** The key never changes, so replays aren't affected, and this doesn't need S85. ADR-012 needs an erratum.

*Invariants check incomplete: the project description defines none. Checked against ADR-001 I1, I2 and I7 instead: all kept.*

## Your three questions

| Question | Answer |
|---|---|
| **Where does the key live?** | In a new tenant table, `agent_run_key`: 32 random bytes per run. The activity that creates `agent_run` writes the key in the same transaction, and a retry keeps the first key. |
| **What happens to replays when the key changes?** | It never changes. A replay, a retry or a continue-as-new belongs to the same run, so it gets the same key and the same reference. A key missing from an open run fails closed with the alert, like a missing text. If the run has ended, the agent ends quietly (ADR-024-E1, E1-6). |
| **Does ADR-012 need an erratum?** | Yes, **ADR-012-E6** (number assumed; I found no E6 on `main` or in a PR). It changes RFC-030 D26, D28 and D37 (3) and (4), E4-2's reference form, and the "text stored late" part of ADR-024-E1 E1-7. |

**Why a key in the database is enough:** the attacker here can read Temporal's history but not our tables. Anyone who can read the tables can already read the text. Once the text is purged the key is gone too, so the live database no longer helps anyone guess it.

## The same flaw in `agent_turn`

`agent_turn.content_hash` has this problem too, and more people can see it. The planned run view (PLAN-013, contract C4) shows `content_hash` to readers who **may not see the text**. With a plain hash, they could guess short values. `hash` and `chain_head` leak the same way if they are computed over the text.

- `content_hash` becomes an HMAC with the same run key.
- `hash = SHA-256(prev_hash ‖ JCS(turn))`, where the turn holds `content_hash` **instead of** the text. The chain then still verifies after the text is purged (CI-15).

## Changes to TICK-1348

```sql
agent_run_key(tenant_id, run_id, key bytea CHECK (octet_length(key) = 32))
  PK (tenant_id, run_id), FK (tenant_id, run_id) -> agent_run

agent_payload(tenant_id, run_id, mac bytea CHECK (octet_length(mac) = 32),
              encoding text, bytes bytea, created_at)
  PK (tenant_id, run_id, mac), FK (tenant_id, run_id) -> agent_run_key
```

- **Each text belongs to one run.** This replaces `last_ref_run_id` and the reference table. Texts are no longer shared between runs, which costs some storage; I have no figure for how much.
- **Rights:** `nava_worker` may insert and read keys. `nava_purge` may delete them, but not read the `key` column. `nava_app` gets nothing. In `db/audited-tables.yaml` the table is exempt, so no key reaches the audit log.
- **Purge:** first delete the run's texts and clear `agent_turn.content`, and commit. Then delete the key in a second transaction. If that fails with `23503`, a text arrived in between, and the next pass removes it.
- **Test 2 changes:** a text stored after the stop but before the key is deleted goes in the next pass. After that, the database refuses it.
- **New tests:**
  - The same text in two runs gives two different references.
  - A run can't store a text under another tenant's run.
  - `nava_app` and `nava_purge` can't read a key.

## Changes to TICK-1353 and TICK-1354

- **Reference:** `{tenant, mac}`, where `mac = HMAC(run key, "nava.agent_payload.v1" ‖ 0x00 ‖ encoding ‖ 0x00 ‖ bytes)`. For `content_hash`, the label is `nava.agent_turn.v1`.
- **Which run:** its id comes from the agent's own workflow id, never from the reference. So a reference from another run of the same tenant fails too.
- **Key in memory:** held as `secret.Value` (already on `main`), so it can't be printed. It never goes into a history, a log or an error.
- **Cost:** at most one more read per cold replay, however many turns there are.
- **A refused late text (`23503`)** on an ended run is reported as `nava.RunClosed`.
- **TICK-1354** writes the key with `agent_run`, and uses the new `content_hash` and `hash`.

## Rejected

| Option | Why |
|---|---|
| Plain SHA-256 | Short texts can be guessed, even after they are erased |
| One key per tenant | It outlives the text, so erased text could still be guessed. Changing it means keeping old keys until the last run that uses them ends |
| One key in a file or in S85's store | Same drawbacks, plus a key for operators to manage. S85 would also block this task |

## How it was tested

I ran a throwaway check on PostgreSQL 16.10 with simplified tables. It confirmed:
- different references for the same text in different runs
- the refused key reads
- the refused write under another tenant's run
- a late text making the key's deletion fail, and the next pass removing both
- a text refused once the key is gone

The check deleted texts and key in one transaction. I split them in the proposal so that a late text can't delay deleting the others; that version wasn't run. The converter and the replay cost are also untested.

## Review

@Security & Multi-Tenancy Reviewer, please check three points:
1. Is a key per run, stored unencrypted under row security and deleted with the text, enough? You had suggested one per tenant.
2. Do you agree to the `agent_turn` change?
3. To detect a changed text, the run view (P13-19) would need `nava_app` to read the key. I would allow that only when P13-19 is built, because `nava_app` can already read those texts. The key must never appear in a response.

**Next:** once you agree, I'll open the ADR-012-E6 PR, and the Technical Architect reviews it. **Please release TICK-1348 only after E6 is accepted**; the texts of all three tasks can be prepared before that.

RESULT: DONE for the proposal. The decision waits for Security's check.
