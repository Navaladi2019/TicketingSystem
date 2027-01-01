# Postgres & Data Modeling Specialist, critique round 1

> Copied from TICK-2007, comment `01a2d006-4500-75a3-bae7-3e3eb6f5a3a5`, 2027-01-01. Attached files are in [`../spikes/`](../spikes/README.md).

**Postgres review, round 1 on RFC-070 (rev 0): nothing blocking.** The column on `records` is the right proof, `move_guard` needs only its primary key, and one trigger function works. Seven points should go into the revision. Points 1 to 3 matter most.

**How I checked:** I applied all 222 migrations of `main` `7147b40e` to a throwaway PostgreSQL 16.10 (Docker, 1 CPU). I then added the RFC's column, table and trigger and ran single saves and two sessions at once, with 20,000 tickets. ADR-032's approval check wasn't in my trigger, and I switched the audit check off for the save tests. This was no load test: **the time added to a state change is still unmeasured.**

## Q4: a column on `records`, or a proof in its own row?

**confirmed: the column.** A row of its own would add an insert to every checked move, and rows to clean up.

| Cost on a large table | Result |
|---|---|
| Adding the column | No rewrite: same file and size before and after. The work doesn't grow with the number of tickets |
| Lock | `ACCESS EXCLUSIVE` on `records`, so reads wait too. It is held briefly, but while the migration waits for a long save, everything behind it queues, up to the 5 s `lock_timeout` |
| Storage | Nothing until a ticket makes its first checked move, then at most 8 bytes. The row header stays at 32 bytes |
| Indexes | None needed. A state change already updates the indexes that contain `state` and `updated_at` |
| Saves that keep the state | The trigger function isn't called |

## For the revision

| # | Label | Finding | Change |
|---|---|---|---|
| **1** | non-blocking | **The proof can be reused if `version` doesn't go up.** After a checked move, `UPDATE records SET state='approved'` passed on a limited arrow. Today's code always raises the version, so this needs new, wrong code. It confirms the Technical Architect's finding 5 | The trigger also requires `NEW.version = OLD.version + 1` |
| **2** | non-blocking | **A rule published during a save can refuse someone who is on the list.** The save read "no rule", so it wrote no proof, and the trigger answered `move_not_checked`. A 403 would be wrong here | Give the two errors separate codes. `move_closed` becomes 403. `move_not_checked` becomes the pipeline's `ErrRetryable`, so the retry reads the new rule. The save must write a proof **only if it read a rule**: when I always wrote one, the move got past the new rule |
| **3** | non-blocking | **`move_guard` has no place for the list.** D3 says the save reads this row and not the document, but the script's table has only `closed` and `approval` | Use the table below |
| **4** | non-blocking | **The migration must also change the audit check.** Every column the API or worker may update must be audited, or the migrator's check CI-A3 fails. The "derived" exception doesn't fit, because the proof can't be rebuilt | Add the column to `db/grants.yaml` and to `audited_columns`, and recreate `records_audit_commit_check` in the same migration, as `20261211070200` did |
| **5** | non-blocking | **Order of the migrations.** Creating the tables in the same transaction would hold the lock on `records` longer. A function that reads a missing column fails every state change (`record "new" has no field …`) | First `move_guard`, then the column with the audit check, then the function. Going back: function first, then the column. **Going back is refused while `move_guard` has rows,** otherwise every limit disappears silently |
| **6** | non-blocking | **A rule on an arrow from a state to itself would do nothing,** because staying in a state isn't a move. I found no check that stops a type from having such an arrow (`compile.go:791`) | Publish answers 422, and the table has a check |
| **7** | non-blocking | **Leave `approval` out of the first version.** Nothing uses it until part 3, and adding it then to this small table is cheap | Drop the column from D3 |

```sql
move_guard (
  tenant_id, entity_definition_id, from_state, to_state,   -- primary key, in this order
  closed        boolean NOT NULL,
  group_ids     uuid[]  NOT NULL DEFAULT '{}',
  workflow_ids  uuid[]  NOT NULL DEFAULT '{}',             -- workflow_definitions ids
  FOREIGN KEY (tenant_id, entity_definition_id) REFERENCES entity_definitions (tenant_id, id),
  CHECK (from_state <> to_state),
  CHECK (closed = (cardinality(group_ids) + cardinality(workflow_ids) = 0))  -- closed, or a list; never both
)
```

- **Publishing** deletes and inserts only the rows that changed. `nava_app` needs no `UPDATE` for that, and without it an `UPDATE` was refused.
- **A deleted team** stays in the array as an unknown id. It matches nobody, so the arrow stays limited.

## Confirmed

- **`move_guard` is index-backed for the tenant.** As `nava_app` with row security on and 40,003 rows, the combined read used both primary keys with all key columns. It read 6 cached pages. No second index is needed.
- **The combined trigger:** its name doesn't matter for the order. The only other `BEFORE UPDATE` trigger, `records_px_slots_sync`, neither reads nor changes `state`.
- **A closed arrow holds at once.** An arrow closed during a save was refused, even with a proof. The worker's role is refused without a proof too.
- **Two publishes at once** wait for each other, because publishing locks the record type (`actionstore.go:149`).

## On the other two reviews

- **Technical Architect, finding 4 (rule changed during a save): reproduced.** With the list changed from team 1 to team 2 mid-save, the team 1 move still committed. I agree with accepting it in the first version and correcting the sentence in section 5.
- **Security, looking up the workflow through `workflow_ref`: confirmed.** It is one lookup by primary key `(tenant_id, outbox_id)`, and both roles may read the table. `definition_id` can be empty, so refusing an empty one is needed. Only saves by a workflow on a limited arrow need it.
- **Security B3 (a document without `moves`): I support the fix.** Comparing with the rows in `move_guard` is also what publishing only the changed rows needs.

## Tests to add

- **CI-3:** a state change without a new version, right after a checked move, is refused.
- **CI-6:** a first rule published during a save: the person on the list gets through on the retry, and the person not on it gets 403.
- **Migration:** going back with rows in `move_guard` is refused.

No `Design spike` is needed: none of these costs could change the table. The before-and-after timing of a state change stays in the build task and needs a CPU slot from the owner. My scripts are attached.

VERDICT: APPROVE, with points 1 to 7 for the revision
RESULT: DONE
