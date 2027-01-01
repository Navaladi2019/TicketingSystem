---
type: rfc
id: RFC-065
title: "One page with all workflow activity on a ticket"
status: ARCHIVED (revision 0, superseded by revision 1)
date: 2027-01-01
author: Solution Architect
issue: TICK-1994
proposes: "ADR-024-A2 (amendment; lowest free number on main and on the open design branches)"
amends: "ADR-024 D6 (what is stored), D8 (who sees what: one added rule), the retention of what a run changed"
builds: TICK-1993
checked_against: "main @ 347af55ba6; S88's branch TICK-1680/s88-board-and-retry @ b04344f953 (PR #1669, open)"
---

# RFC-065: one page with all workflow activity on a ticket

> **Archived.** Superseded by [revision 1](../RFC-065-all-workflow-activity-on-a-ticket.md) and by [ADR-024-A2](../../../../ADR-024-A2-all-workflow-activity-on-a-ticket.md).

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against [ADR-001](../../../../ADR-001-platform-blueprint.md) I1–I9 instead: all hold ([section 7](#7-invariants)).

> **Effort: 6 tasks, one normal story.** No new service, table or vendor. **All five points can be shown**, with four limits:
> 1. What a run changed is known only for changes made after this ships.
> 2. 30 days after a run ends, its steps are gone. What it changed stays.
> 3. An administrator with a hidden field sees less: for a workflow that decides on that field, the page doesn't say what it changed or started.
> 4. A ticket with more than 500 history entries shows runs and steps, but no changes. Its history has the same limit today.

**What changes:** a ticket gets one page with everything that workflows (series of automatic steps) did on it. The ticket's history also names the workflow that made a change.
**Why:** an administrator can open each run of a workflow, but only one at a time. Nobody can see how several workflows on one ticket fit together, and the history says only that "a workflow" changed a field.
**What you'll see when it's done:** open a ticket, choose "See all activity" on its Workflows card, and read on one page which workflows ran, their steps with times, what each one changed, which one started which, and what is running, waiting or failed now, with Stop and Retry.

**Codes used below:**
- **ADR-024** = the workflow builder and run view. **D6** = its step log, **D8** = who sees what. **E4** = its erratum on failed and retried runs. **A2-n** = a decision here, **A2-Rn** = a risk, **A2-Tn** = a test. **AR-…** = a row in our accepted-risks register.
- **S38, S40** = AI steps and AI triage. **S88** = board, Retry and run diagram (built, not merged). **S89** = the Workflows card and the run page (delivered).
- **Run** = one execution of a workflow for one ticket. **Definition** = the workflow as drawn; each publish makes a **version**. **Starters** = the runs that led to a run, topmost first.
- **Mask** = the fields a reader may not see. **Hidden choice** = a step or trigger that depends on such a field. **Hidden run** = one that D8 leaves out completely.
- **`workflow_ref`** = our table with one row per run. **`workflow_walk_log`** = its steps and times. **Write key** = a row in `record_write_keys` that stops the same change from being saved twice. **Audit entry** = a row of `audit_log`, from which the ticket's history is built.

## 1. Summary

- **Store the link from a change to its run from now on,** in five new columns on the write key. It is never purged. The audit log stays as it is.
- **Store which run started a run,** in one new column on `workflow_ref`.
- **One new visibility rule:** what a run changed or started is shown only to readers from whom nothing in that workflow is hidden.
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
| **The link on the write key (proposed)** | Which workflow and step made each change, and when. No state, no other steps | **125 bytes more per workflow change,** 400 with the most starters (7) |
| Keep runs and logs for a year | Everything, for a year | 1.4 kB per run with four walks, kept 12 times as long |

For a tenant mix with 26,605 runs a day (the rate in SP-3's purge test) and one change each, the link adds about **1.2 GB a year**, and keeps growing. Keeping runs for a year means about **13.6 GB** at any time, against 1.1 GB for 30 days. The second needs no design: `NAVA_PURGE_WORKFLOW_REF_RETENTION` already sets it, for the whole installation. I don't propose it: nobody has asked for the steps of old runs.

*Measured on PostgreSQL 16.10 with 20,000 rows, in a hand-made copy of the tables without foreign keys or row security (`rfc065-size.sql`, attached). Sizes only, no times. The yearly figures are multiplied from it.*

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
| **A2-1 · link to the change** | `record_write_keys` gains `run_id`, `run_step_id`, `run_version_id`, `starter_version_ids`, `starter_step_ids`, all nullable. A workflow's write fills them in the insert it already makes, from its own `workflow_ref` row, which it holds locked. [Detail](#the-stored-link-a2-1) | The link is saved with the change or not at all. It names the run that really wrote, and keeps what D8 needs after the run is gone |
| **A2-2 · link to the starter** | `workflow_ref` gains `starter_run_id`, nullable, written when the run is booked. For a retried run it stays empty: `retry_of` says where it comes from | Tells two runs of the same workflow apart |
| **A2-3 · who sees links** | [One rule](#who-sees-what-a2-3): a link is shown only if nothing in the definition of the run **that acted** is hidden from the reader | A list of changes would otherwise show which way a hidden choice went |
| **A2-4 · the history names the workflow** | For all staff, by the same rule. Admins and auditors also get the step and the run. The person who raised the ticket and outside users get nothing new | It is where people look first. Entries from before, and those the rule hides, stay "a workflow" |
| **A2-5 · who opens the page** | Tenant admins and auditors who can read the ticket, as for the run page | Staff see no steps under D8. They keep the card, and gain the name in the history |
| **A2-6 · API** | `GET /records/{entity}/{id}/runs` gains `detail=steps`. `GET /records/{entity}/{id}/history` gains `source=workflow` and the field `workflow`. [Detail](#api-a2-6) | Paging, hiding and masking stay in the code that does them today |
| **A2-7 · retention** | Runs: 30 days, as now. Links: as long as the ticket | See above |
| **A2-8 · refresh** | Every 30 seconds while a run **shown** is open, and when the window gets the focus. No push | The console's existing rule (`LIVE`, `console/src/shared/raise/data.ts`). The pace depends on nothing hidden |
| **A2-9 · a new page** | `/admin/records/{entity}/{id}/workflow-activity`, linked from the card. The run page stays, for one run with its diagram | The card is too small for steps, and the run page is about one run |

### The stored link (A2-1)

```sql
ALTER TABLE record_write_keys
  ADD COLUMN run_id uuid, ADD COLUMN run_step_id uuid, ADD COLUMN run_version_id uuid,
  ADD COLUMN starter_version_ids uuid[], ADD COLUMN starter_step_ids uuid[],
  ADD CONSTRAINT record_write_keys_run_check CHECK (
    num_nulls(run_id, run_step_id, run_version_id) IN (0, 3)
    AND (starter_version_ids IS NULL) = (starter_step_ids IS NULL)
    AND (starter_version_ids IS NULL OR (run_id IS NOT NULL
         AND cardinality(starter_version_ids) = cardinality(starter_step_ids)))) NOT VALID;
-- own file, no transaction:
CREATE INDEX CONCURRENTLY record_write_keys_record_run
  ON record_write_keys (tenant_id, record_id) WHERE run_id IS NOT NULL;
```

- **Who writes it:** only the workflow's writer. `pipeline.Command` already carries the run (`WorkflowRef`) and gains the step. The insert selects version and starters `FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = <run>`. No extra round trip. Writes by people and the API keep today's statement, so saving a ticket doesn't change.
- **Starters not known** → both arrays NULL → the link is stored, and hidden from everyone, as D8 does with such a run.
- **A step that changed nothing** (`no_write`) gets no link.
- **No foreign keys** to the run (purged first). Rights and row security stay as they are: insert and read only, own tenant only.
- **No backfill.** A change from before the release stays "a workflow".
- **Order:** the migration first, then the workers. A change saved by an old worker during the upgrade has no link.

### Who sees what (A2-3)

D8 and E4 decide, unchanged, which runs, steps, results, times and failures a reader sees. This amendment adds **links**: run → change, and run → run it started.

> **The rule.** Let R be the run that made the change, or that started the other run. A link is shown to a reader only if all three hold:
> 1. the reader is staff who can read the ticket, and either didn't raise it or is a tenant admin or auditor;
> 2. R isn't hidden from them (trigger and starters, as in D8);
> 3. **no choice anywhere in R's definition is hidden from them.**
>
> Otherwise the field is `null`, **with no reason given**. A change or a start from before the release gives the same `null`.

In code, 2 and 3 are `!RunHidden && !AnyHiddenChoice` of `visibility.Of`, called with the stored version and starters. It becomes one function there, used by the history and by both run calls. It reads the definition, the masks and the starters, **never where the run went**. So its answer can't differ between two ways the run could have taken. E4-7 rests on the same idea.

**Why not show a link if only its own step is visible?** Take a workflow that changes the priority, then decides on the salary, then changes the category. The priority change would be linked and the category change not. The missing link says "this came after the hidden decision", and so which way it went. With the rule, neither is linked.

What each channel gives away:

| Channel | Rule |
|---|---|
| **Gaps** | A hidden run is left out without a trace. The page has one fixed sentence **for every reader and ticket**: "The ticket's history lists every change, also those without a workflow's name." It never says that something is missing here. "Further steps hidden" stays where D8 and E4 show it |
| **Order** | By start time, then run id, newest first. Both are visible on each run's own page. Position numbers are never given |
| **Counts** | No total, no "3 of 5", no number of unlinked changes, in the API or on screen |
| **Paging** | A page is filled with visible runs, and `next_cursor` comes only if another visible one follows (as `Reader.List` does now). The cursor holds the last **visible** run |
| **Times** | Only times that the run's own page gives. No end time if any choice is hidden. The screen draws no bar with an end for such a run, and computes no duration |
| **Live state** | "Waiting" shows as "Running", as in D8. The refresh depends only on the state of the runs shown |
| **Errors** | A run or ticket that can't be seen: the 404 of an unknown one |
| **Started by** | If the rule hides the link, `started_by` is `workflow` with no name, as today |

**What is left** (A2-R1): a reader can compare the history with the page. An entry "a workflow" says that the change came from before the release, or from a run with something hidden. They can nearly tell that today, because the history already marks each change as made by a workflow, and admins can read every definition. It doesn't say which run or which way. **Security, please rule on this.**

### API (A2-6)

**`GET /records/{entity}/{id}/runs?detail=steps`** (tenant admins and auditors)
- Each item gains `run`: the same object as `GET /workflow-runs/{id}`, built by the same function. Without the parameter nothing changes.
- `limit` with `detail=steps`: 20 by default, 50 at most (400 above). The logs of a page are read in one query.
- Check order: 404 unreadable ticket, then 403 for anyone who is neither admin nor auditor.
- The run object gains `started_by_run`: `null`, or `{id, workflow: {key, name}, step: {key, label}}`. `id` is null once that run is purged. This also shows on the run page.

**`GET /records/{entity}/{id}/history?source=workflow`** (everyone who can read the ticket)
- `source=workflow` keeps only changes made by workflows, before paging. Each entry already says its `source`, so the filter tells nothing new.
- Each entry gains `workflow`: `null`, or `{key, name, step, run_id}`. `step` and `run_id` are null for staff who aren't admin or auditor; `run_id` is null once the run is purged. For outside users it is always null.
- Masks, the 500-entry limit and 422 `history_too_long` stay as they are.

**The page** loads 20 runs, and the workflow changes back to the start of the oldest run shown, and puts each change under its run by `run_id`. On the last page, linked changes whose run is gone follow under "Older changes".

```mermaid
sequenceDiagram
  participant P as Activity page
  participant A as API (nava-core)
  participant D as PostgreSQL
  P->>A: GET runs with detail=steps
  A->>D: runs, versions, step logs
  A-->>P: visible runs with steps
  P->>A: GET history with source=workflow
  A->>D: audit entries, links, versions
  A-->>P: changes, named where the rule allows
  P->>P: put each change under its run
```

**Budget** (server time, p95, on a worst-case ticket: 1,000 runs, half of them hidden from the reader, 50 runs a page with 10 steps each, 500 history entries):

| Call | Budget | Known so far |
|---|---|---|
| runs with `detail=steps` | 150 ms | One run's page 1.4 ms and a ticket's runs 1.2 ms, PostgreSQL only (SP-3). The Go part isn't measured |
| history with links | 200 ms | The replay isn't measured. Links add one index read per page of history |

**No design spike is needed.** Every read is by ticket or run on an index, and both calls are bounded. A miss would be fixed by a smaller page or a better query, not by another table or API. So it is **`Performance pending`**, not run here, and waits for the owner's CPU slot:
- **What:** a Go test through the real handlers, 1 and 8 clients, 3 repeats of 20 s for each call, as an admin with no hidden field and as one with one.
- **Data:** 200,000 tickets and runs, plus the worst-case ticket. **Expected:** 4 cores, about 30 minutes.

### Special cases

| Case | What the page shows |
|---|---|
| **Retried run** | Both runs, the newer one with "Retry of the run from {time}", as on S88's card. A change that the failed run saved stays under the failed run; one that the retry saved is under the retry. Readers with a hidden choice see both runs, without steps or links for the retry (E4-7) |
| **Stopped run** | "Stopped", its steps so far and its changes, which stay. Who stopped it is in the audit log |
| **Starters not known** (runs from before S89) | Not shown, as on the card. They are purged 30 days after they end |
| **Starter purged, run still there** | The name and step of the starter, without a link |
| **AI step (S38)** | A step like any other. It reads every field, so anyone with a hidden field gets no links for that workflow |
| **AI suggestion (S40)** | Room for it: the five columns aren't tied to `source=workflow`. S40 decides whether an accepted suggestion fills them. Until then such a change shows in the history as it is saved |
| **App called by a step (ADR-024-A1)** | The same. Its amendment decides, because an app writes under its own name |

## 4. For the UX Design Lead

**Page "Workflow activity":** ticket number and title with a link back. Then one card per run, newest first: workflow name, state and result, start time, what started it (with a link to that run on the page), steps with times, changes ("Priority: Low → High") under the step that made them, Stop or Retry, and "Open run". Runs that one run started are marked as such; whether by indenting or by a line is a design choice, but the order stays by time.

| State | Shown |
|---|---|
| Loading · failed to load | Skeleton · error with "Try again" |
| No runs, no older changes | "No workflow has run on this ticket in the last 30 days." Also if all are hidden |
| No runs, older changes | The same sentence, then "Older changes" |
| More than 500 history entries | Runs and steps, with "This ticket has too many changes to show them here." |
| Run with a hidden choice | As its run page. Nothing about missing changes |
| Something is open | Refreshes every 30 seconds, keeps the scroll position and focus, and announces a changed state to screen readers |
| 403, 404 | The console's usual pages |

Below the list, always: the fixed sentence and "Runs are kept for 30 days after they end."

**History entry:** "Workflow *Escalate network incidents* changed Priority". Without a name, today's text.

## 5. Options considered

| Option | Why it lost |
|---|---|
| **Store run and step in the audit entry** (`source_ref` is free for workflows) | The audit list and export show `source_ref` and aren't filtered by D8. ADR-024 D11 keeps the workflow out of audit entries for that reason. Its advantage, that the link is sealed against tampering, is real |
| **Derive it from today's write key** | Wrong for retries, and nothing to show after 30 days ([table](#is-the-write-key-enough)) |
| **A new table of links** | The same rows with the same life as the write key, plus a second insert per change, policies, grants and isolation tests |
| **Show a link whenever its own step is visible** | Leaks by what is missing (A2-3) |
| **A new call that returns everything at once** | Repeats the history's masking and its 500-entry limit, and one long ticket would fail the whole page |
| **The page asks for each run on its own** | 21 requests for 20 runs |
| **Extend the card, or the run page** | See A2-9 |
| **Staff open the page with less detail** | Under D8 they get name, state and result. That is the card |
| **Keep runs longer** | Cost without a request. One setting changes it later |

## 6. Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **A2-R1** | A history entry without a name says that the change is old, or came from a workflow with something hidden from the reader. Low | Security & Multi-Tenancy Reviewer | A customer treats the existence of a hidden workflow as confidential |
| **A2-R2** | With many hidden runs, the list reads further to fill a page, so a slow answer can hint at them. Already so for the card. Low | Security & Multi-Tenancy Reviewer | The timed run shows a difference that one request can tell |
| **A2-R3** | An administrator with one hidden field sees no changes for many workflows: every one with an AI step, and every one with an update that can be refused (`on_rejected`). Info | Solution Architect | A customer reports it |
| **A2-R4** | The link isn't part of the sealed audit chain. It is insert-only, and no runtime role can change it | Solution Architect | An auditor needs proof of which workflow acted |
| **A2-R5** | Names come from the version that ran. A workflow renamed since then shows its old name on old changes | UX Design Lead | Users are confused |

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
| **A2-T1** | A workflow's change has its link, in the same transaction. A repeat changes nothing. A person's change has none |
| **A2-T2** | Retry: the failed run hadn't saved → the change is linked to the retry. It had → to the failed run |
| **A2-T3** | **The differential test.** Two tickets alike except for the hidden field, so the workflow goes different ways. For a reader with that mask, every `workflow` and `started_by_run` is null in both, and the set of runs is the same. For a reader with no mask they differ. Once each with the hidden choice before, after and beside the changing step, in a retried run, and in the starter |
| **A2-T4** | Adding a hidden run to a ticket leaves the answer of `runs?detail=steps` byte for byte the same: items, order, page limits and cursor presence. At 0, 1, 20 and 101 hidden runs, and with `limit` 1 and 20 |
| **A2-T5** | The run in `detail=steps` equals `GET /workflow-runs/{id}`, for every state |
| **A2-T6** | After the purge: the history still names the workflow, `run_id` is null, and a hidden one stays hidden |
| **A2-T7** | Requester and outside user: `workflow` is null. Staff: name only. Admin who raised the ticket: everything |
| **A2-T8** | A starts B twice: each B names the right A. Starters NULL → no name |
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
| 2 | Migrations, and the writes of both links (A2-T1, T2, T8, T9) | Backend | S88 and S38 merged |
| 3 | The rule and both API calls (A2-T3 to T7) | Backend | 2 |
| 4 | The page and the history entry (A2-T10) | Frontend | 1, and the API contract of 3 |
| 5 | Acceptance kit, with the timed run in the owner's slot | QA | 3, 4 |
| 6 | Handbook update | Technical Lead | 5 |

**Could ship earlier:** task 2 on its own. Links exist only from the day it ships, so each week it ships sooner is a week more that the page can show. It touches the same files as S88 (`internal/outbox/outbox.go`), so not before S88.

## 10. Open questions

| # | Question | Who |
|---|---|---|
| Q1 | Is the rule in A2-3 tight enough, and is A2-R1 acceptable? | Security |
| Q2 | May all staff see the workflow's name on a history entry? It adds a time to a name they already see on the card | Security |
| Q3 | Five columns on `record_write_keys`, or something leaner? Is the partial index right, and the growth of about 1.2 GB a year at SP-3's rate? | Postgres & Data Modeling Specialist |
| Q4 | Can the run's row be read inside the key's insert without changing the lock order? It is the third lock taken today (ticket, run, key), and the insert only reads it | Technical Architect |

**Not verified:** all times; the two statements against the real schema with row security; S88 as merged (I read its branch); S40's way of saving an accepted suggestion.
