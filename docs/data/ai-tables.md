# AI tables (S37, TICK-1348)

What the database keeps about AI in workflows: a customer's settings and
models, and for each agent run what the agent said, what it proposed and what
a person decided. Decisions: ADR-012 (D2, D7, D10), ADR-012-A3, E2, E4, E5, E6,
ADR-012-E9 (E9-3), ADR-024-E1, and D-13-18 to D-13-22 in `docs/delivery/plan-adr-012.md`.

Migrations: `20261231010000` to `20261231010700`, and `20270101064529`. **Not measured:** nothing here
has been timed at volume. A test on 2,000 runs, one in ten of which still has its
texts, checks that each purge statement *can* use its index. It switches full
reads off, so it doesn't show which plan PostgreSQL picks.

```mermaid
erDiagram
    principals ||--o{ ai_model_config : "created_by"
    ai_model_config ||--o{ agent_run : "model_config_id, version"
    agent_version ||--o{ agent_run : "agent_key, version"
    records ||--o{ agent_run : "subject_record_id"
    agent_run ||--o{ agent_turn : "run_id"
    agent_run ||--o{ agent_action : "run_id"
    agent_action ||--o| ai_suggestion : "run_id, call_no"
    agent_run ||--o| agent_run_key : "run_id"
    agent_run_key ||--o{ agent_payload : "run_id"
    principals ||--o{ ai_suggestion : "decided_by"
    tenant_ai_settings {
        uuid tenant_id PK
        boolean opt_in
        text residency "NULL = no restriction"
        int turn_text_retention_days "30; 0 = at once"
        bigint monthly_cost_cap_micros
    }
    ai_model_config {
        uuid tenant_id PK
        uuid id PK
        int version PK
        text role "the job; one active version each"
        text base_url "or installation_model, never both"
        text region "NULL = not known"
        bigint price_input_micros "NULL = unknown, not free"
        text state "active or superseded"
    }
    agent_version {
        uuid tenant_id PK
        text agent_key PK
        int version PK
        jsonb spec "never changes"
    }
    agent_run {
        uuid tenant_id PK
        uuid id PK
        text run_key UK
        text workflow_id "the parent's"
        text status
        text exit "the path taken"
        smallint applied_count
        text_array offered_actions "NULL = not asked yet"
        boolean actions_left_out
        bigint cost_micros "NULL = unknown"
        timestamptz closed_at "set = ended, for good"
        boolean is_retry "NULL = not recorded"
    }
    agent_turn {
        uuid tenant_id PK
        uuid run_id PK
        int turn_no PK
        jsonb content "purged"
        bytea content_hash "kept"
    }
    agent_action {
        uuid tenant_id PK
        uuid run_id PK
        int call_no PK
        jsonb target "purged"
        int input_round
        text status
    }
    ai_suggestion {
        uuid tenant_id PK
        uuid id PK
        jsonb payload "purged"
        text status
        timestamptz expires_at
    }
    agent_run_key {
        uuid tenant_id PK
        uuid run_id PK
        bytea key "nava_worker only; purged"
    }
    agent_payload {
        uuid tenant_id PK
        uuid run_id PK
        bytea mac PK
        bytea bytes "purged"
    }
```

## Who may do what

Every table has `ENABLE` and `FORCE ROW LEVEL SECURITY`, and every key and
foreign key starts with `tenant_id`.

| Table | `nava_app` | `nava_worker` | `nava_purge` (ended runs past retention only) |
| --- | --- | --- | --- |
| `tenant_ai_settings` | read, insert, update | read | reads the retention days of every tenant |
| `ai_model_config` | read, insert, update `state` | read | |
| `agent_version` | read, insert | read | |
| `agent_run` | read; stop an open run | read, insert, update the state, cost, chain head and offered actions | reads the ids |
| `agent_turn` | | read, insert | sets `content` to NULL |
| `agent_action` | | read, insert, update `status` | sets `target` to NULL |
| `ai_suggestion` | read all but `payload`; decide an open one | read, insert, update `status`, `decided_at` | sets `payload` to NULL |
| `agent_run_key` | | read; insert for an open run | deletes, never reads `key` |
| `agent_payload` | | read, insert | deletes, never reads `bytes` |

The AI run view (TICK-1357) needs more reads for `nava_app`. That task adds
their grants and policies, with a security review. `ai_suggestion.payload` comes
with TICK-1360, together with the check on who may read it.

## Rules the database keeps

| Rule | How |
| --- | --- |
| A run starts open and ends at `now()`, for every role | Policy `agent_run_insert` and trigger `agent_run_ends_now` (`42501`). Another time would delete the texts too early or never, or stop the purge for every tenant |
| The end of a run is final | Trigger `agent_run_final`: `status`, `exit`, `applied_count` and `closed_at` of an ended run don't change (`42501`). A late turn's cost still counts |
| The API can only stop a run, at `now()` | Policy `agent_run_app_stop`. **Never add a second update policy for `nava_app`**: PostgreSQL joins them with OR |
| A suggestion is decided once, by a person, before it expires | Policy `ai_suggestion_app_decide` and trigger `ai_suggestion_decide_once`, which also raises `row_version` |
| The worker inserts only open suggestions | Policy `ai_suggestion_insert` (`42501`), so it can't write a decision in a person's name |
| One open suggestion per run | Unique index `ai_suggestion_one_open` (`23505`) |
| No key for an ended run | Policy `agent_run_key_open_run`, our only `RESTRICTIVE` one, so it narrows the insert policy (`42501`) |
| No text without a key | The foreign key from `agent_payload` to `agent_run_key` (`23503`) |
| Whether a run is a retry (`is_retry`) is said once, by the insert | Column grants: no role can update it. NULL is "not recorded", and the AI run view then hides the run from everyone (ADR-012-E9) |
| A model's version is fixed | Column grants: only `state` can be updated. A change makes a new version |
| A published agent version is fixed | Trigger, for every role |
| No change of configuration without an audit entry | `audit_commit_check` on the three configuration tables |

## The purge

The purge (`internal/purge/agent.go`) deletes texts and keys and never a run.
Without its row, Retry would think that no agent was ever started.

1. **Which runs are due** is decided by one policy, `agent_run_purge_select`:
   ended, and `closed_at` plus the tenant's retention has passed (30 days
   without a settings row). Every other purge policy asks for such a run, so
   even a `DELETE` without `WHERE` can't touch an open one.
2. **Texts first:** it deletes `agent_payload` rows and sets the three text
   columns to NULL.
3. **Keys last,** up to 50 per transaction, each under its own savepoint. If a
   text is stored at that moment, the foreign key refuses that key only
   (`23503`), and the next pass deletes both.

`nava_purge` can't read the texts, so its statement can't ask which rows are
already empty. `FOR NO KEY UPDATE` in the inner `SELECT` makes PostgreSQL apply
the `UPDATE` policy there too, and that policy shows only rows with a text.

`turn_text_retention_days` stops at 36,500 (100 years). A much larger number
would overflow the date in that policy, and the purge would fail for every
tenant. `closed_at` can't do that either, because a run ends only at `now()`.

## Indexes

Besides the keys there are five. Each is partial, so it holds only the rows
that still need work.

| Index | For |
| --- | --- |
| `agent_run_open (tenant_id, workflow_id) WHERE closed_at IS NULL` | Stopping a workflow's open agents |
| `ai_suggestion_one_open (tenant_id, run_id) WHERE status = 'pending'` | The rule above |
| `agent_turn_purge_content (tenant_id, run_id) WHERE content IS NOT NULL` | The purge finds the turns that still have a text. Without it, each batch would have to read all of `agent_turn`, which only grows |
| `agent_action_purge_target (tenant_id, run_id) WHERE target IS NOT NULL` | The same |
| `ai_suggestion_purge_payload (tenant_id, run_id) WHERE payload IS NOT NULL` | The same |

Cost: each turn, action and suggestion writes one more index entry, and its
purge removes it.

**Known limits of the purge:**

- **It can read all of `agent_run`,** which is never purged, for each batch. The
  partial indexes don't prevent that: they find the texts, and PostgreSQL chooses
  how to find each text's run. In the review of PR #1634 (PostgreSQL 16.10, plans
  only, not a benchmark), a batch of texts read the whole table once and a batch
  of turns twice at 120,200 runs. At 1,020,200 runs, both used the primary key.
  Keys used it at both sizes.
- **It reads and skips the entries of open runs,** and of runs whose retention
  isn't over, in each pass. With long retention times that is most of the index.

Trigger to change either: the purge's log shows a pass that takes minutes.

There is no index on `agent_run.subject_record_id`: records are never deleted by
a runtime role, and no query looks up runs by record yet.

## Migrations

| Migration | Lock on an older table |
| --- | --- |
| `…010000_ai_audit_checks` | `audit_log`: new subject types, `NOT VALID`, no scan |
| `…010100_ai_settings_agent_version` | none beyond the foreign key to `tenants` |
| `…010200_ai_model_config` | `principals`: writes wait while the foreign key is added |
| `…010300_agent_run` | `records`: the same |
| `…010400_ai_suggestion` | `principals`: the same |
| `…010500_workflow_ref_ai_applied` | `workflow_ref`: a catalogue change, no rewrite |
| `…010600`, `…010700` | Validate the two checks; reads and writes go on |
| `20270102043000_agent_run_offered_actions`, `20270102043100` (TICK-1354) | `agent_run`: a catalogue change, then its check is validated |

Each file locks one older table, with `lock_timeout` 5 s. Each down refuses
(`55006`) while there is data to lose.

`20270101064529_agent_run_is_retry` (TICK-1357) adds `is_retry` to `agent_run`:
a catalogue change under `ACCESS EXCLUSIVE`, no rewrite and no scan, so the
size of the table doesn't matter. It has no index, because nothing looks runs up
by it. TICK-1354 writes the value.
