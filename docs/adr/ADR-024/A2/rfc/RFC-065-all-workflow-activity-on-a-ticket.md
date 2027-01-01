---
type: rfc
id: RFC-065
title: "One page with all workflow activity on a ticket"
status: ARCHIVED (revision 1, final)
date: 2027-01-01
author: Solution Architect
issue: TICK-1994
proposes: "ADR-024-A2 (amendment; lowest free number on main and on the open design branches)"
amends: "ADR-024 D6 (what is stored), D8 (who sees what: one added rule), the retention of what a run changed"
builds: TICK-1993
checked_against: "main @ 347af55ba6 and fe750b6393; S88's branch TICK-1680/s88-board-and-retry @ b04344f953 (PR #1669, open)"
---

# RFC-065: one page with all workflow activity on a ticket

> **Archived.** The decision is [ADR-024-A2](../../../ADR-024-A2-all-workflow-activity-on-a-ticket.md). Where the two differ, the ADR wins.

> **Revision 1.** All three reviewers accept the design. Their three blocking items are resolved: **S1** and **S2** (two ways to learn about a hidden field) and **P1** (a migration that could stall ticket saves). [Section 11](#11-response-round-1) answers every point.

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against [ADR-001](../../../ADR-001-platform-blueprint.md) I1–I9 instead: all hold ([section 7](#7-invariants)).

> **Effort: 6 tasks, one normal story.** No new service, table or vendor. **All five points can be shown**, with four limits:
> 1. What a run changed is known only for changes made after this ships.
> 2. 30 days after a run ends, its steps are gone. What it changed stays.
> 3. An administrator with a hidden field sees less: for a workflow that may depend on that field, the page doesn't say what it changed or started. A change of only hidden fields is never named.
> 4. A ticket with more than 500 history entries shows runs and steps, but no changes. Its history has the same limit today.

**What changes:** a ticket gets one page with everything that workflows (series of automatic steps) did on it. The ticket's history also names the workflow that made a change.
**Why:** an administrator can open each run of a workflow, but only one at a time. Nobody can see how several workflows on one ticket fit together, and the history says only that "a workflow" changed a field.
**What you'll see when it's done:** open a ticket, choose "See all activity" on its Workflows card, and read on one page which workflows ran, their steps with times, what each one changed, which one started which, and what is running, waiting or failed now, with Stop and Retry.

**Codes used below:**
- **ADR-024** = the workflow builder and run view. **D6** = its step log, **D8** = who sees what. **E4** = its erratum on failed and retried runs. **A2-n** = a decision here, **A2-Rn** = a risk, **A2-Tn** = a test. **AR-…** = a row in our accepted-risks register.
- **S121** = the story that builds this page (TICK-1993). **S38, S40** = AI steps and AI triage. **S88** = board, Retry and run diagram (built, not merged). **S89** = the Workflows card and the run page (delivered).
- **Run** = one execution of a workflow for one ticket. **Definition** = the workflow as drawn; each publish makes a **version**. **Starters** = the runs that led to a run, topmost first.
- **Mask** = the fields a reader may not see. **Policy test** = a workflow decision that asks one of the customer's access rules, such as "may the requester edit this ticket?". **Hidden choice** = a step or trigger that depends on such a field. **Hidden run** = one that D8 leaves out completely.
- **`workflow_ref`** = our table with one row per run. **`workflow_walk_log`** = its steps and times. **Write key** = a row in `record_write_keys` that stops the same change from being saved twice. **Audit entry** = a row of `audit_log`, from which the ticket's history is built.

## 1. Summary

- **Store the link from a change to its run from now on,** in five new columns on the write key. It is never purged. The audit log stays as it is.
- **Store which run started a run,** in one new column on `workflow_ref`.
- **One new visibility rule:** what a run changed or started is shown only to readers from whom nothing in that workflow is hidden. A change is also left unnamed if the reader can't see any of it.
- **One existing rule gets stricter,** also on the run page: a policy test is hidden from everyone who has any hidden field.
- **Two existing API calls grow; no new one:** the ticket's list of runs can include steps, and its history names the workflow.
- **A new page,** for tenant admins and auditors, built from the parts of the run page. All staff get the workflow's name in the history.
- **Main trade-off:** an administrator with one hidden field loses the links for every workflow that depends on it, in return for a rule that Security can test in one place.

## 2. Analysis

### The five points

| # | The owner wants | Verdict | Evidence |
|---|---|---|---|
| 1 | Every run, on one timeline | **Stored** | One row per run with its start and end: `workflow_ref`, read per ticket by `Reader.List` (`internal/workflowruns/workflowruns.go:143`) through the index `workflow_ref_record` (`db/migrations/00002_platform_tables.sql:156`) |
| 2 | The steps of each run, and when each began | **Stored**, for runs since S89 | `workflow_walk_log` (`db/migrations/20261230020100_workflow_walk_log.sql:28`). One time per walk: steps passed in one go share it. The API gives steps for one run at a time |
| 3 | What each run changed | **Can be derived today, with a gap. No API shows it** | The write key holds the run and step in its text (`internal/workflow/interp/interp.go:194`) and the audit entry's id (`internal/records/pipeline/pipeline.go:1328`). The gap is [below](#is-the-write-key-enough). The audit entry itself names no run (`internal/records/pipeline/audit.go:86`: `SourceRef` is empty for workflows) |
| 4 | Which run started which | **Partly stored.** The starter's workflow and step are; **which run it was is missing** | `starter_version_ids`, `starter_step_ids` (`db/migrations/20261230020000_workflow_ref_stop_starters.sql:39`). The run's id is at hand when the row is written, as `$6`, and is thrown away (`internal/outbox/outbox.go:216`). For retries, `retry_of` is stored |
| 5 | What is running, waiting or failed, with Stop and Retry | **Stored** | State: `internal/workflowruns/view.go` (`State`). Stop: `internal/server/workflowruns.go` (`StopWorkflowRun`). Retry: `retryWorkflowRun` on S88's branch |

A workflow can only start another one on the ticket that it changed (`EnqueueStart` refuses any other record). So the whole chain is always on the same page.

### Is the write key enough?

Nearly. I considered using it as it is, with no schema change:

| Case | Key as it is | With a stored link |
|---|---|---|
| Ordinary change | Right | Right |
| The first change of a **retried** run | **Wrong:** it uses the failed run's key on purpose (`recordports.go`, `borrowKey`), so the change would show under the failed run | Right: the writing run is known (`recordports.go:356`) |
| The run is purged | Run and step ids are still in the key, but not the version or the starters. Without those D8 can't decide, so **it must be hidden** | Right |
| Finding a ticket's changes | No index by ticket | New partial index |

### Retention

`nava-purge` deletes a run 30 days after it ends, and its log with it (`internal/purge/purge.go:154`, `internal/platform/config/purge.go:16`). Write keys and audit entries aren't purged.

| Option | Older ticket shows | Cost |
|---|---|---|
| Nothing stored | Changes by "a workflow" | 0 |
| **The link on the write key (proposed)** | Which workflow and step made each change, and when. No state, no other steps | **About 117 bytes more per workflow change,** about 400 with the most starters (7) |
| Keep runs and logs for a year | Everything, for a year | 1.4 kB per run with four walks, kept 12 times as long |

At 26,605 runs a day with one change each, the link adds **1.1 GB a year**, or 1.5 GB if each run has one starter. That rate comes from SP-3's generated data, not from a customer. **The link is the smaller part:** a workflow's write key already takes 494 bytes and is never purged. Keys grow by about 4.8 GB a year today, and by 5.9 GB with the link.

Keeping runs for a year would mean about 13.6 GB at any time, against 1.1 GB for 30 days. It needs no design: `NAVA_PURGE_WORKFLOW_REF_RETENTION` already sets it, for the whole installation. I don't propose it: nobody has asked for the steps of old runs.

*Link and key sizes: the Postgres specialist, on PostgreSQL 16.10 with all 218 migrations of `main` and 100,000 workflow changes. Run sizes and the 400 bytes: my simplified copy with 20,000 rows. Yearly figures are multiplied from these.*

### How others do it

| Product | One view per ticket | Names the rule on a change | Keeps runs |
|---|---|---|---|
| **Jira** | Yes: an Automation pane on the issue lists [recently run rules](https://confluence.atlassian.com/jirakb/how-to-display-the-recently-executed-list-of-automations-against-an-individual-jira-issue-1333827808.html) | [Requested for its server edition](https://jira.atlassian.com/browse/JIRAAUTOSERVER-1123), so apparently not there | Not found |
| **Zendesk** | Yes: the ticket's [events](https://support.zendesk.com/hc/en-us/articles/4408829602970-Viewing-all-events-for-ticket-updates) include the triggers that fired | The trigger has its own entry. Whether each change names it: not confirmed | With the ticket's events |
| **ServiceNow** | Not found. [Details are per flow](https://www.servicenow.com/docs/r/build-workflows/workflow-studio/flow-execution-details.html), and a special role is needed to see values | Not found | [About 2 weeks if completed, 6 if failed or cancelled](https://www.servicenow.com/docs/r/zurich/build-workflows/workflow-studio/flow-reporting.html) |

From search extracts; I didn't test the products. What I take from it: a view per ticket is expected, 30 days is within the usual range, and few say which rule changed a field.

## 3. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **A2-1 · link to the change** | `record_write_keys` gains `run_id`, `run_step_id`, `run_version_id`, `starter_version_ids`, `starter_step_ids`, all nullable. A workflow's write fills them in the insert it already makes. The run and step come from the running activity, **never from the text of the key**; version and starters come from the run's `workflow_ref` row, which is held locked. [Detail](#the-stored-link-a2-1) | The link is saved with the change or not at all. It names the run that really wrote, and keeps what D8 needs after the run is gone |
| **A2-2 · link to the starter** | `workflow_ref` gains `starter_run_id`, nullable, written when the run is booked, in `insertRefSQL`. **A retry copies it** from the failed run, in the statement that already copies the starters | Tells two runs of the same workflow apart. Without the copy, a retry would lose its starter as soon as the failed run is purged |
| **A2-3 · who sees links** | [One rule](#who-sees-what-a2-3): a link is shown only if nothing in the definition of the run **that acted** is hidden from the reader, and, for a change, only if they can see some of it | A list of changes would otherwise show which way a hidden choice went |
| **A2-3b · policy tests** | A policy test is a hidden choice for everyone with **any** hidden field, [everywhere](#policy-tests-a2-3b): links, run page, card, board, Retry and `draft:check`. Amends D8 | Access rules can be edited after the run. Judging an old run by today's rule can open what was hidden (S1) |
| **A2-4 · the history names the workflow** | For all staff, by the same rule. Admins and auditors also get the step and the run. The person who raised the ticket and outside users get nothing new | It is where people look first. Entries from before, and those the rule hides, stay "a workflow" |
| **A2-5 · who opens the page** | Tenant admins and auditors who can read the ticket, as for the run page | Staff see no steps under D8. They keep the card, and gain the name in the history |
| **A2-6 · API** | `GET /records/{entity}/{id}/runs` gains `detail=steps`. `GET /records/{entity}/{id}/history` gains the filter `source` and the field `workflow`. [Detail](#api-a2-6) | Paging, hiding and masking stay in the code that does them today |
| **A2-7 · retention** | Runs: 30 days, as now. Links: as long as the ticket | See above |
| **A2-8 · refresh** | Every 30 seconds while a run **shown** is open, and when the window gets the focus. No push | The console's existing rule (`LIVE`, `console/src/shared/raise/data.ts`). The pace depends on nothing hidden |
| **A2-9 · a new page** | `/admin/records/{entity}/{id}/workflow-activity`, linked from the card. The run page stays, for one run with its diagram | The card is too small for steps, and the run page is about one run |

### The stored link (A2-1)

```sql
ALTER TABLE record_write_keys
  ADD COLUMN run_id uuid, ADD COLUMN run_step_id uuid, ADD COLUMN run_version_id uuid,
  ADD COLUMN starter_version_ids uuid[], ADD COLUMN starter_step_ids uuid[],
  ADD CONSTRAINT record_write_keys_run_check CHECK (
    num_nulls(run_id, run_step_id) IN (0, 2)
    AND (run_id IS NOT NULL OR num_nulls(run_version_id, starter_version_ids, starter_step_ids) = 3)
    AND CASE WHEN starter_version_ids IS NULL OR starter_step_ids IS NULL   -- as workflow_ref_starters_check
             THEN starter_version_ids IS NULL AND starter_step_ids IS NULL
             ELSE cardinality(starter_version_ids) = cardinality(starter_step_ids)
                  AND coalesce(array_ndims(starter_version_ids), 1) = 1
                  AND coalesce(array_ndims(starter_step_ids), 1) = 1
                  AND num_nulls(VARIADIC starter_version_ids) = 0
                  AND num_nulls(VARIADIC starter_step_ids) = 0 END) NOT VALID;
```

**The insert of a workflow's key** (the other columns as today):

```sql
INSERT INTO record_write_keys (tenant_id, idempotency_key, …, run_id, run_step_id,
       run_version_id, starter_version_ids, starter_step_ids)
SELECT k.tenant_id, k.idempotency_key, …, k.run_id, k.run_step_id,
       r.definition_version_id, r.starter_version_ids, r.starter_step_ids
FROM (VALUES ($1::uuid, $2::text, …)) k (tenant_id, idempotency_key, …, run_id, run_step_id)
LEFT JOIN workflow_ref r ON r.tenant_id = k.tenant_id AND r.outbox_id = k.run_id;
```

- **The key is always written.** If the run's row is missing, the join gives NULLs, and the link is hidden. A change saved without its key could be saved twice. So `InsertWriteKey` also fails unless exactly one row was inserted, and the change is then rolled back.
- **Guard:** `Command.validate` refuses a command that names a run (`WorkflowRef`) without a step, an idempotency key or the `AfterLock` check. It refuses a run on a batch write, which has an insert of its own.
- **`run_id` is the run that writes** (`RunRef`, from the activity's own workflow id). A retry uses the failed run's key text on purpose, so that text may name another run.
- **A version or starters that aren't recorded** stay NULL. The link is stored and hidden from everyone. The `CHECK` allows it, because a refusal would make the run fail again and again over a display feature.
- **Writes by people and the API** keep today's statement, so saving a ticket doesn't change. **A step that changed nothing** (`no_write`) gets no link.
- **Locks:** record, run, key, as today. The join reads the run's row and locks nothing.
- **No foreign keys** to the run (purged first). Rights and row security stay: insert and read only, own tenant only. `nava_audit_reader` gets no right on this table.
- **No backfill.** A change from before the release stays "a workflow", and so does one saved by an old worker during the upgrade.

**AI writes (S40 builds this; the contract is set here).** An AI step runs as its own workflow, so its activity isn't the run. An AI write fills the same five columns from its `agent_run` row, in the same transaction: the run from the `workflow_id` kept there, plus the step, version and starters. S40 then opens the guard for `source=ai`. If S40 saves an accepted suggestion under another `source`, it must extend the history filter too.

### Migrations

| File | Does | Lock |
|---|---|---|
| 1 | Columns and `CHECK … NOT VALID` on `record_write_keys` | Exclusive, no rewrite. `SET LOCAL lock_timeout = '1s'` |
| 2 | `starter_run_id` on `workflow_ref` | The same |
| 3 | `VALIDATE CONSTRAINT` | Saves go on |
| 4, no transaction | Drops an invalid `record_write_keys_record_run`, then `CREATE INDEX CONCURRENTLY IF NOT EXISTS … ON record_write_keys (tenant_id, record_id) WHERE run_id IS NOT NULL`. 1 s for the drop, then `RESET` | Saves go on |

- **One file per table, each its own transaction.** Both tables in one transaction caused a deadlock that cancelled a workflow's write (Postgres specialist, P1).
- **With 1 s,** a ticket save waits at most about 1 s behind each try, and not for as long as someone else's transaction stays open.
- **Who retries: `nava-db migrate` does, by itself.** On a lock timeout it runs the pending migrations again, up to 10 times, waiting 1 s, then twice as long each time up to 30 s: about 3 minutes in all (`internal/db/migrate/migrate.go:50`, `:238`). After that it ends with an error. Files already applied stay, the failed one left nothing behind, and **whoever runs the upgrade starts `nava-db migrate` again**, at a quieter time. No new code is needed.
- **Order:** the migrations first, then the workers. Their timestamps come after S38's last one.

### Who sees what (A2-3)

D8 and E4 decide, unchanged, which runs, steps, results, times and failures a reader sees. This amendment adds **links**: run → change, and run → run it started.

> **The rule.** Let R be the run that made the change, or that started the other run. A link is shown to a reader only if all of these hold:
> 1. the reader is staff who can read the ticket, and either didn't raise it or is a tenant admin or auditor;
> 2. R isn't hidden from them (trigger and starters, as in D8);
> 3. **no choice anywhere in R's definition is hidden from them;**
> 4. for a change: **its `changed` list isn't empty for this reader.** If they see part of the change, it is named, and nothing says that there is more.
>
> Otherwise the field is `null`, **with no reason given**. A change or a start from before the release gives the same `null`.

In code, 2 and 3 are `!RunHidden && !AnyHiddenChoice` of `visibility.Of`, called with the stored version and starters. It becomes one function there, used by the history and by both run calls. It reads the definition, the masks and the starters, **never where the run went, and no access rule except the masks**. Point 4 is checked in the history, after masking. So its answer can't differ between two ways the run could have taken. E4-7 rests on the same idea.

**Why not show a link if only its own step is visible?** Take a workflow that changes the priority, then decides on the salary, then changes the category. The priority change would be linked and the category change not. The missing link says "this came after the hidden decision", and so which way it went. With the rule, neither is linked.

**Why point 4?** A workflow "Flag for legal review" that sets a hidden field is no hidden choice. Without point 4, all staff would read its name on an entry that shows them no change (S2).

Point 4 isn't needed for run → run. Only admins and auditors see that link, and the starter's own page already shows them that the step ran.

#### Policy tests (A2-3b)

Today the code looks up which fields a policy reads in the **current** access rules. If an admin later edits the policy so that it no longer reads a hidden field, old runs open up. So in `internal/workflow/visibility/mask.go`, `Mask.policy` becomes `m.anything()`: a policy test counts as reading every field, as AI steps and `on_rejected` do already. The same holds for starters, which are judged by the same function.

- **The answer no longer depends on the policy at all.** So deleting one doesn't remove names from old tickets either. Today a deleted policy hides the run's further steps from everybody, also from readers with no hidden field. Those readers now see them: nothing is hidden from them that could leak.
- **Tried out:** with this change, Security's S1 test passes, and so do the tests of `workflowruns` and `workflowdefs`. In `visibility_test.go`, five cases expect the old rule and must be rewritten: a field that the policy doesn't read, the assignee when it asks about another person, a policy that is gone, one that can't be resolved, and one of another record type.

**Does it apply to the run page? Yes, and it can wait for S121.** It is the same function, so one change covers the run page, the card, the board, Retry and `draft:check`. I don't ask for a separate bug, because:
- it stays within one customer, and the leak ends when the run is purged, 30 days after it ended. Only the links would make it permanent, and they ship together with the fix;
- it takes a workflow with a policy test, a reader with a hidden field, and an admin who edits that policy in those 30 days;
- I know of no customer in production.

**If a customer goes live before S121 ships, it can't wait:** then it becomes a bug of its own, about ten lines and the five test cases. Until then it is A2-R7 in the register.

What each channel gives away:

| Channel | Rule |
|---|---|
| **Gaps** | A hidden run is left out without a trace. The page has one fixed sentence **for every reader and ticket**: "The ticket's history lists every change, also those without a workflow's name." It never says that something is missing here. "Further steps hidden" stays where D8 and E4 show it |
| **Order** | By start time, then run id, newest first. Both are visible on each run's own page. Position numbers are never given |
| **Filter** | `source` filters by what each entry already shows. Never by the stored link: that would return hidden links without a name and leave out old changes |
| **Counts** | No total, no "3 of 5", no number of unlinked changes, in the API or on screen |
| **Paging** | A page is filled with visible runs, and `next_cursor` comes only if another visible one follows (as `Reader.List` does now). The cursor holds the last **visible** run |
| **Times** | Only times that the run's own page gives. No end time if any choice is hidden. The screen draws no bar with an end for such a run, and computes no duration |
| **Live state** | "Waiting" shows as "Running", as in D8. The refresh depends only on the state of the runs shown |
| **Errors** | A run or ticket that can't be seen: the 404 of an unknown one |
| **Started by** | If the rule hides the link, `started_by` is `workflow` with no name, as today |

**What is left** (A2-R1, accepted by Security as Low): on a ticket created after the release, a workflow's change without a name nearly always means that something is hidden from the reader. It can also point to a run: if only one listed run has a hidden choice, the change is probably its own, and an admin can read that definition. Most of this can be worked out today, because the history already marks each change as made by a workflow. It doesn't say which way the hidden decision went, beyond what the visible change itself says.

**If something changes after the run:** a workflow's edit doesn't matter, because the version that acted is judged. If a field becomes hidden, links disappear; if it becomes visible, they appear, as its old values do. An edited access policy no longer matters (A2-3b).

### API (A2-6)

**`GET /records/{entity}/{id}/runs?detail=steps`** (tenant admins and auditors)
- Each item gains `run`: the same object as `GET /workflow-runs/{id}`, built by the same function. Without the parameter nothing changes.
- `limit` with `detail=steps`: 20 by default, 50 at most (400 above). The logs of a page are read in one query.
- Check order: 404 unreadable ticket, then 403 for anyone who is neither admin nor auditor.
- The run object gains `started_by_run`: `null`, or `{id, workflow: {key, name}, step: {key, label}}`. `id` is null once that run is purged. This also shows on the run page.

**`GET /records/{entity}/{id}/history?source=workflow&source=ai`** (everyone who can read the ticket)
- `source` may be given more than once. Allowed: `workflow` and `ai`. It is applied **after** the filter for outside users (`outsideHistory`) and before paging, so a cursor never points to an entry they can't see. The cursor is bound to the filter.
- Each entry gains `workflow`: `null`, or `{key, name, step, run_id}`. `step` and `run_id` are null for staff who aren't admin or auditor; `run_id` is null once the run is purged. For outside users it is always null.
- **Order of reads:** (1) the ticket, the access check and the masks, as `nava_app`; (2) the audit entries with the 500-entry check, as `nava_audit_reader`; (3) the links of the page's entries, their versions, and which runs still exist, as `nava_app`. Links come after the entries, so a change saved in between isn't shown without its name. They are judged with the masks from (1), the same that shape the entries.
- Masks, the 500-entry limit and 422 `history_too_long` stay as they are. Each version is loaded once per request.

**The page** loads 20 runs, and the workflow changes back to the start of the oldest run shown, and puts each change under its run by `run_id`. On the last page, linked changes whose run is gone follow under "Older changes".

```mermaid
sequenceDiagram
  participant P as Activity page
  participant A as API (nava-core)
  participant D as PostgreSQL
  P->>A: GET runs with detail=steps
  A->>D: runs, versions, step logs
  A-->>P: visible runs with steps
  P->>A: GET history with source workflow and ai
  A->>D: audit entries, then links and versions
  A-->>P: changes, named where the rule allows
  P->>P: put each change under its run
```

**Budget** (server time, p95, on a worst-case ticket: 1,000 runs, half of them hidden from the reader, 50 runs a page with 10 steps each, 500 history entries):

| Call | Budget | Known so far |
|---|---|---|
| runs with `detail=steps` | 150 ms | One run's page 1.4 ms and a ticket's runs 1.2 ms, PostgreSQL only (SP-3). The Go part isn't measured |
| history with links | 200 ms | The replay isn't measured. Links add one index read for the ticket (28 pages for 501 links, 5 for an ordinary ticket), each version named on the page with its definition, those of the starters, and a lookup of which runs exist |

**No design spike is needed.** Every read is by ticket or run on an index, and both calls are bounded. A miss would be fixed by a smaller page or a better query, not by another table or API. So it is **`Performance pending`**, not run here, and waits for the owner's CPU slot:
- **What:** a Go test through the real handlers, 1 and 8 clients, 3 repeats of 20 s for each call, as an admin with no hidden field and as one with one.
- **Data:** 200,000 tickets and runs, plus the worst-case ticket, whose runs use **50 different versions, and up to 7 starters each**. **Expected:** 4 cores, about 30 minutes.

### Special cases

| Case | What the page shows |
|---|---|
| **Retried run** | Both runs, the newer one with "Retry of the run from {time}", as on S88's card. A change that the failed run saved stays under the failed run; one that the retry saved is under the retry. What started the failed run is shown for the retry too. Readers with a hidden choice see both runs, without steps or links for the retry (E4-7) |
| **Stopped run** | "Stopped", its steps so far and its changes, which stay. Who stopped it is in the audit log |
| **Starters not known** (runs from before S89) | Not shown, as on the card. They are purged 30 days after they end |
| **Starter purged, run still there** | The name and step of the starter, without a link |
| **AI step (S38)** | A step like any other. It reads every field, so anyone with a hidden field gets no links for that workflow |
| **AI change or suggestion (S40)** | Under its step, once S40 fills the link from `agent_run` ([contract](#the-stored-link-a2-1)). Until then the history shows it without a workflow |
| **App called by a step (ADR-024-A1)** | The same. Its amendment decides, because an app writes under its own name |

## 4. For the UX Design Lead

**Page "Workflow activity":** ticket number and title with a link back. Then one card per run, newest first: workflow name, state and result, start time, what started it (with a link to that run on the page), steps with times, changes ("Priority: Low → High") under the step that made them, Stop or Retry, and "Open run". Runs that one run started are marked as such; whether by indenting or by a line is a design choice, but the order stays by time.

| State | Shown |
|---|---|
| Loading · failed to load | Skeleton · error with "Try again" |
| No runs, no older changes | "No workflow has run on this ticket in the last 30 days." Also if all are hidden |
| No runs, older changes | The same sentence, then "Older changes" |
| More than 500 history entries | Runs and steps, with "This ticket has too many changes to show them here." |
| Run with a hidden choice, or a step that changed only hidden fields | As its run page. Nothing about missing changes |
| Something is open | Refreshes every 30 seconds, keeps the scroll position and focus, and announces a changed state to screen readers |
| 403, 404 | The console's usual pages |

Below the list, always: the fixed sentence and "Runs are kept for 30 days after they end."

**History entry:** "Workflow *Escalate network incidents* changed Priority". Without a name, today's text.

## 5. Options considered

| Option | Why it lost |
|---|---|
| **Store run and step in the audit entry** (`source_ref` is free for workflows) | The audit list and export show `source_ref` and aren't filtered by D8. ADR-024 D11 keeps the workflow out of audit entries for that reason. Its advantage, that the link is sealed against tampering, is real |
| **A `CHECK` that requires the version** | A run row without one would make the change fail on every retry |
| **Derive it from today's write key** | Wrong for retries, and nothing to show after 30 days ([table](#is-the-write-key-enough)) |
| **A new table of links** | About twice the size (246 bytes per change against 117), plus a second insert, policies, grants and isolation tests |
| **Show a link whenever its own step is visible** | Leaks by what is missing (A2-3) |
| **A new call that returns everything at once** | Repeats the history's masking and its 500-entry limit, and one long ticket would fail the whole page |
| **The page asks for each run on its own** | 21 requests for 20 runs |
| **Extend the card, or the run page** | See A2-9 |
| **Staff open the page with less detail** | Under D8 they get name, state and result. That is the card |
| **Keep runs longer** | Cost without a request. One setting changes it later |

## 6. Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **A2-R1** | On a ticket created after the release, a workflow's change without a name nearly always means that something is hidden from the reader, and it can point to the run. Low | Security & Multi-Tenancy Reviewer | A customer treats the existence of a hidden workflow as confidential |
| **A2-R2** | With many hidden runs, the list reads further to fill a page, so a slow answer can hint at them. Already so for the card. Low | Security & Multi-Tenancy Reviewer | The timed run shows a difference that one request can tell |
| **A2-R3** | An administrator with one hidden field sees no changes for many workflows: every one with an AI step, a policy test, or an update that can be refused (`on_rejected`). With a policy test they also see fewer steps on the run page than today. Info | Solution Architect | A customer reports it |
| **A2-R4** | The link isn't part of the sealed audit chain. It is insert-only, and no runtime role can change it | Solution Architect | An auditor needs proof of which workflow acted |
| **A2-R5** | Names come from the version that ran, and stay on old tickets for good. A name that gave something away can't be withdrawn by renaming the workflow. Low | Security & Multi-Tenancy Reviewer | A customer asks to withdraw a name |
| **A2-R6** | Write keys become history. Old keys could be purged today once no retry can use them; a workflow's keys must now stay as long as the ticket | Postgres & Data Modeling Specialist | Someone wants to purge write keys. The links can then be copied to a table of their own |
| **A2-R7** | Until S121 ships, editing an access policy can open up to 30 days of run pages and results that a policy test had hidden. Low | Solution Architect | **A customer goes live before S121 ships:** then it is fixed at once, as a bug |

The ADR's pull request adds A2-R1 to A2-R7 to `docs/security/accepted-risks.md`. S121 deletes the row of A2-R7.

## 7. Invariants

| | |
|---|---|
| **I1** tenant wall | New columns on two tables that have forced row security and tenant-led keys. Every new read names the tenant as well |
| **I4** one write pipeline | The link is written inside it, in the same transaction |
| **I5** one access check | One function in `internal/workflow/visibility` |
| **I6** replay-safe | No change to workflow code. The write is in an activity |
| **I7** nothing twice | A repeat finds its key and writes nothing, so the first link stands |
| **I2, I3, I8, I9** | Not touched. No new role or grant |

## 8. Tests

| # | Must show |
|---|---|
| **A2-T1** | A workflow's change has its link, in the same transaction. A repeat changes nothing. A person's change has none. **A run row with a NULL version, and a missing one: the change and its key are still saved.** An insert of 0 rows fails the write. `validate` refuses a run without a step, key or `AfterLock`, and on a batch. The `CHECK` refuses each bad shape |
| **A2-T1b** | Migrations: behind an open transaction, a save waits about 1 s and the migration is tried again and succeeds. An interrupted index build is repaired by the next try |
| **A2-T2** | Retry: the failed run hadn't saved → the change is linked to the retry. It had → to the failed run. **A retry of a retry: both cases again** |
| **A2-T3** | **The differential test.** Two tickets alike except for the hidden field, so the workflow goes different ways. For a reader with that mask, every `workflow` and `started_by_run` is null in both, and the set of runs is the same. For a reader with no mask they differ. Once each with the hidden choice before, after and beside the changing step, in a retried run, and in the starter. **With a policy test as the hidden choice, in the run and in a starter, and again after the policy was edited and after it was deleted.** Security's S1 test is the unit test |
| **A2-T4** | Adding a hidden run to a ticket leaves the answer of `runs?detail=steps` byte for byte the same: items, order, page limits and cursor presence. At 0, 1, 20 and 101 hidden runs, and with `limit` 1 and 20 |
| **A2-T5** | The run in `detail=steps` equals `GET /workflow-runs/{id}`, for every state |
| **A2-T6** | After the purge: the history still names the workflow, `run_id` is null, and a hidden one stays hidden, **also after its policy was edited** |
| **A2-T7** | Requester and outside user: `workflow` is null. Staff: name only. Admin who raised the ticket: everything. **A change of only hidden fields: null for that reader, named for one who sees the field. A partly hidden one keeps its name** |
| **A2-T8** | A starts B twice: each B names the right A. Starters NULL → no name. **A retry keeps A, also after the failed run is purged** |
| **A2-T8b** | History with `source`: an outside user gets the same answer and the same cursor presence, whether or not workflow changes exist that they can't see. An unnamed old change and an unnamed hidden one are both returned. A change saved between the reads has its name, or isn't in the answer |
| **A2-T9** | Isolation suite: tenant A never reads or writes tenant B's link, also if a run id of B is put into A's row. `nava_app` and `nava_worker` can't update a link |
| **A2-T10** | Screen: no count, and the fixed sentence in every state. An old answer never covers a newer one |

**API test scenarios**

| Operation | Scenarios |
|---|---|
| `GET …/runs?detail=steps` | 200; 400 unknown `detail`, `limit` over 50, or a cursor from another query; 401; 403 staff, requester; 404 unreadable or unknown ticket, and another tenant's (same body) |
| `GET …/runs` | Unchanged |
| `GET …/history` with `source` | 200 with and without; 400 another value, or a cursor from another filter; 401; 404; 422 over 500 entries, also with the filter |
| `GET /workflow-runs/{id}` | 200 with `started_by_run`; the rest unchanged |

All are reads: nothing to replay or to refuse without writing.

## 9. Effort

| # | Task | Role | After |
|---|---|---|---|
| 1 | Stitch design: page, history entry, link on the card | UX Design Lead | – |
| 2 | Four migrations, and the writes of both links (A2-T1, T1b, T2, T8, T9) | Backend | S88 and S38 merged |
| 3 | The rule, the stricter policy tests (A2-3b) and both API calls (A2-T3 to T7, T8b) | Backend | 2 |
| 4 | The page and the history entry (A2-T10) | Frontend | 1, and the API contract of 3 |
| 5 | Acceptance kit, with the timed run in the owner's slot | QA | 3, 4 |
| 6 | Handbook update | Technical Lead | 5 |

**Still six tasks.** The revision adds no task. Task 2 gains two small migration files and the guards, task 3 about ten lines in `visibility` and five rewritten test cases.

**Could ship earlier:** task 2 on its own. Links exist only from the day it ships, so each week it ships sooner is a week more that the page can show. It touches the same files as S88 (`internal/outbox/outbox.go`), so not before S88.

## 10. Open questions

None. Q1 to Q4 of revision 0 are answered: the rule is tight enough with S1 and S2 (Security). All staff may see the name (Security). Five columns and the partial index stay (Postgres). The insert may read the run's row (Technical Architect).

**Not verified:** all times; the insert and the `CHECK` against the real schema with row security (I ran them on a cut-down copy: a normal run, no version, another tenant's run, an unknown run and no run each insert one row, and six bad shapes are refused); S88 and S38 as merged; S40's way of saving.

## 11. Response, round 1

| Item | Answer |
|---|---|
| **S1** · edited access rules open old links · *blocking* | **Accepted.** A2-3b, for the run page too. It waits for S121 unless a customer goes live first (A2-R7) |
| **S2** · a name on a change the reader can't see · *blocking* | **Accepted.** Point 4 of the rule |
| **P1** · the migration can stall saves · *blocking* | **Accepted,** all four parts: 1 s, one file per table, repair of an invalid index, `VALIDATE` in its own file. `nava-db migrate` retries |
| F1, F3, F8, F10 | Confirmed by the reviewer. Nothing to change |
| F2 · the run never comes from the key's text | Accepted. A2-1 |
| F4, P4 · a missing run must not drop the key | Accepted as the CTO ruled: one `LEFT JOIN`, the row count, the guard |
| F5, P5 · the `CHECK` | Accepted, both, as the CTO ruled. **Added:** no version or starters without a run |
| F6 · AI writes | Accepted: the link comes from `agent_run`. **Rejected:** filtering the history by the link, as the CTO ruled, for S3's reason |
| F7 · a retry loses its starter | Accepted. A2-2 |
| F9 · batch writes | Accepted. The guard refuses a run there |
| S3 · filter by `source`, with `ai` | Accepted. Both values are allowed from the start, so that S40 doesn't change the API |
| S4 · A2-R1 says too little | Accepted. New text, and a row in the register |
| S5 · order in the history call | Accepted. A2-6 |
| P2 · what 1.2 GB covers | Accepted. Corrected to 1.1 to 1.5 GB, with the rate's source and the size of the keys themselves |
| P3 · keys become history | Accepted. A2-R6 |
| P6 · read links after the entries | Accepted. A2-6 |
| P7 · more than one index read | Accepted. Budget table, and the timed run's data |
