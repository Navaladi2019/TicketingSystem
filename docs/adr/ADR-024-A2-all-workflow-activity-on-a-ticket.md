---
type: adr-amendment
id: ADR-024-A2
title: "Amendment A2 to ADR-024: one page with all workflow activity on a ticket, and the workflow's name in the ticket's history"
status: ACCEPTED
date: 2027-01-01
accepted: 2027-01-01 (Solution Architect verdict, TICK-1994)
issue: TICK-1994
rfc: "RFC-065 revision 1 (docs/adr/ADR-024/A2/rfc/RFC-065-all-workflow-activity-on-a-ticket.md; revision 0 in rfc/rev-0/)"
supersedes: none
amends: "[[ADR-024-workflow-builder-and-run-view]] D6 (what is stored) and D8 (who sees what: one new rule for links, and a stricter rule for policy tests); how long we keep what a run changed"
builds: "S121 (TICK-1993)"
evidence: "docs/adr/ADR-024/A2/spikes/README.md; docs/adr/ADR-024/A2/critique/"
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES, nothing blocking, all points taken in except one that the CTO ruled on); Security & Multi-Tenancy Reviewer (round 1 CHANGES on S1 and S2, re-check APPROVE); Postgres & Data Modeling Specialist (round 1 CHANGES on P1, re-check APPROVE); CTO (rulings on the history filter, the insert, the CHECK, the lock timeout and A2-R7)"
---

# ADR-024 amendment A2: all workflow activity on a ticket

**Status: ACCEPTED, 2027-01-01,** by the Solution Architect, after one revision, the reviewers' approval, the CTO's rulings and the comprehension check. Nothing is built; story S121 builds it.

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9 instead: all hold ([below](#invariants)).

**What changes:** a ticket gets one page with what workflows (series of automatic steps) did on it, as far as the reader may see it. The ticket's history also names the workflow that made a change.
**Why:** today an administrator has to open each workflow run on its own. Nothing shows how several workflows on one ticket fit together, and the history says only that "a workflow" changed a field.
**What you'll see when it's done:** as an administrator, open a ticket, choose "See all activity" on its Workflows card, and read on one page which workflows ran, their steps with times, what each one changed, which one started which, and what is running, waiting or failed now, with Stop and Retry.

**Codes used below:**
- **[ADR-024](ADR-024-workflow-builder-and-run-view.md)** = the workflow builder and run view. **D6** = its step log, **D8** = who sees what, **D11** = what the audit log leaves out. **[E4](ADR-024-E4-a-failed-run-hides-the-choice.md)** = its erratum on failed and retried runs; **E4-7** = what a retried run shows. **[ADR-019-E3](ADR-019-E3-refused-action-and-rules-reads.md)** = the erratum that says which fields `action` and `rules` steps read. **A2-*n*** = a decision here, **A2-R*n*** a risk, **A2-T*n*** a test. **AR-…** = a row in the [accepted-risks register](../security/accepted-risks.md).
- **S121** = the story that builds this. **S38**, **S40** = AI steps and AI triage. **S88** = the board, Retry and the run diagram (delivered 2027-01-01). **S89** = the Workflows card and the run page (delivered). **SP-3** = the storage test of ADR-024.
- **Run** = one execution of a workflow for one ticket. **Definition** = the workflow as drawn; each publish makes a **version**. **Starters** = the runs that led to a run, topmost first. **Retry** = a new run that goes on where a failed one stopped.
- **Mask** = the fields a reader may not see. **Policy test** = a workflow decision that asks one of the customer's access rules, such as "may the requester edit this ticket?". **Hidden choice** = a step or trigger that depends on a field hidden from the reader. **Hidden run** = one that D8 leaves out completely.
- **`action` step** = a step that runs one of the customer's named actions, such as "Assign to person"; **`rules` step** = one that picks such an action from a table of rules. **`on_rejected`** = the path a step takes when its change is refused. All three depend on the whole ticket.
- **`workflow_ref`** = the table with one row per run; its key `outbox_id` is the run's id. **`AfterLock`** = the check, inside the save, that the run is still open; it locks the run's row. **Write key** = a row in `record_write_keys` that stops the same change from being saved twice. **Link** = what we add to it: which run and step made the change. **Audit entry** = a row of `audit_log`, from which the ticket's history is built.

## Decision

| # | Decision | Why |
|---|---|---|
| **A2-1 · link a change to its run** | Five new, nullable columns on `record_write_keys`: `run_id`, `run_step_id`, `run_version_id`, `starter_version_ids`, `starter_step_ids`. A workflow's change fills them in the insert it already makes. [Detail](#the-stored-link-a2-1) | The link is saved with the change or not at all, and holds what D8 needs after the run is deleted |
| **A2-2 · link a run to its starter** | New nullable column `workflow_ref.starter_run_id`, written when the run is booked (`insertRefSQL`). A retry copies it from the failed run, with the starters | Tells two runs of the same workflow apart. Without the copy, a retry would lose its starter once the failed run is deleted |
| **A2-3 · who sees a link** | [One rule](#who-sees-a-link-a2-3): only readers from whom nothing in the acting run's workflow is hidden, and, for a change, only if they can see some of it | A list of changes would otherwise show which way a hidden choice went |
| **A2-3b · policy tests** (amends D8) | A policy test is a hidden choice for everyone with **any** hidden field, [everywhere](#policy-tests-a2-3b): links, run page, card, board, Retry and `draft:check` | Access rules can be edited after the run. Judging an old run by today's rules can open what was hidden |
| **A2-4 · the history names the workflow** | For all staff, by the same rule. Tenant admins and auditors also get the step and the run. The person who raised the ticket (unless they are an admin or auditor) and outside users (people outside the customer's company) get nothing new | It is where people look first |
| **A2-5 · who opens the page** | Tenant admins and auditors who can read the ticket, as for the run page | Under D8 other staff see no steps. They keep the card |
| **A2-6 · API** | Two existing calls get a new parameter, and a run's own page one new field; no new call. [Detail](#api-a2-6) | Paging, hiding and masking stay in the code that does them today |
| **A2-7 · how long** | Runs and their steps: 30 days after they end, as now. Links: as long as the ticket | [Cost](#what-it-costs) |
| **A2-8 · refresh** | Every 30 seconds while a run **shown** is open, and when the window gets the focus. No push | The console's existing rule. The pace depends on nothing hidden |
| **A2-9 · a new page** | `/admin/records/{entity}/{id}/workflow-activity`, linked from the card. The run page stays | The card is too small for steps; the run page is about one run |

**Four limits:**
1. What a run changed is known only for changes made after the release. Older ones stay "a workflow".
2. 30 days after a run ends, its steps are gone. What it changed stays.
3. An administrator with a hidden field sees less (A2-R3).
4. A ticket with more than 500 history entries shows runs and steps, but no changes. Its history has the same limit today.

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

-- the insert of a workflow's key; the other columns as today
INSERT INTO record_write_keys (tenant_id, idempotency_key, …, run_id, run_step_id,
       run_version_id, starter_version_ids, starter_step_ids)
SELECT k.tenant_id, k.idempotency_key, …, k.run_id, k.run_step_id,
       r.definition_version_id, r.starter_version_ids, r.starter_step_ids
FROM (VALUES ($1::uuid, $2::text, …)) k (tenant_id, idempotency_key, …, run_id, run_step_id)
LEFT JOIN workflow_ref r ON r.tenant_id = k.tenant_id AND r.outbox_id = k.run_id;
```

- **The run and step come from the running activity** (`RunRef`), **never from the text of the key.** A retry uses the failed run's key text on purpose, so that text may name another run.
- **The key is always written.** If the run's row is missing, the join gives NULLs. A change saved without its key could be saved twice, so `InsertWriteKey` fails unless exactly one row was inserted, and the change is rolled back.
- **Guard:** `Command.validate` refuses a command that names a run (`WorkflowRef`) without a step, an idempotency key or the `AfterLock` check, or on a batch write.
- **A version or starters that aren't recorded** stay NULL, and the link is hidden from everyone. The `CHECK` allows it: a refusal would make the run fail again and again over a display feature.
- **Unchanged:** the insert for people and the API; a step that changed nothing (`no_write`) gets no link; the lock order record, run, key. The join locks nothing, and the transaction already holds the run's row.
- **No foreign key** to the run, which is deleted first. Row security and rights stay: the app roles insert and read, in their own tenant only. `nava_audit_reader` gets no right on this table.
- **No backfill.** A change saved by an old worker during the upgrade has no link either.

**AI changes (built by S40; the contract is set here).** An AI step runs as its own workflow, so its activity isn't the run. An AI change fills the same columns from its `agent_run` row, in the same transaction: the run from the `workflow_id` kept there, plus step, version and starters. S40 then opens the guard for `source=ai`. If it saves an accepted suggestion under another `source`, it also extends the history filter.

### Migrations

| File | Does | Lock |
|---|---|---|
| 1 | The columns and the `CHECK … NOT VALID` on `record_write_keys` | Exclusive, no rewrite. `SET LOCAL lock_timeout = '1s'` |
| 2 | `starter_run_id` on `workflow_ref` | The same |
| 3 | `VALIDATE CONSTRAINT` | Saves go on |
| 4, no transaction | Drops an invalid `record_write_keys_record_run`, then `CREATE INDEX CONCURRENTLY IF NOT EXISTS … ON record_write_keys (tenant_id, record_id) WHERE run_id IS NOT NULL`. `lock_timeout` 1 s for the drop, then `RESET` | Saves go on |

- **One file per table.** Both tables in one transaction caused a deadlock that cancelled a workflow's change.
- **A ticket save waits about 1 to 2 s behind each try** (2.0 s was the longest measured), not as long as someone else's transaction stays open.
- **`nava-db migrate` tries again by itself:** up to 10 times, over about 3 minutes (`internal/db/migrate/migrate.go:238`). After that it ends with an error, and **whoever runs the upgrade starts it again** at a quieter time. That is safe.
- **After a failure:** files 1 to 3 leave nothing behind. A failed file 4 leaves an invalid index. Reads ignore it, and the next try removes it.
- **Order:** migrations first, then the workers. Their timestamps come after S38's last one.

### Who sees a link (A2-3)

D8 and E4 decide, unchanged except for A2-3b, which runs, steps, results, times and failures a reader sees. **In short:** a run is left out completely if its trigger, or a step of a run above it, is hidden or is itself a hidden choice. Otherwise the run is listed, and only the steps and the result behind a hidden choice are hidden. A failed run's page ends before that choice, and a retried run shows no steps. Links follow this rule:

> Let R be the run that made the change, or that started the other run. The link is shown to a reader only if all of these hold:
> 1. the reader is staff who can read the ticket, and either didn't raise it or is a tenant admin or auditor;
> 2. R isn't hidden from them (trigger and starters, as in D8);
> 3. **no choice anywhere in R's definition is hidden from them;**
> 4. for a change: **its `changed` list isn't empty for this reader.** If they see only part of the change, it is named, and nothing says that there is more.
>
> Otherwise the field is `null`, **with no reason given**. So is a link from before the release.

- **In code,** 2 and 3 are `!RunHidden && !AnyHiddenChoice` of `visibility.Of`, called with the stored version and starters. It becomes one function there, for the history and both run calls. It reads the definition, the masks and the starters, **never where the run went, and no access rule except the masks**. Point 4 is checked in the history, after masking.
- **Why judge the whole workflow, and not only the step?** Take a workflow that changes the priority, then decides on the salary, and changes the category only if it is over a limit. Judged by step, the priority change would be linked and the category change not. The missing link says "this came after the hidden decision", and so which way it went. With the rule, neither is linked.
- **Why point 4?** A workflow "Flag for legal review" that only sets a hidden field has no hidden choice. Without point 4, all staff would read its name on an entry that shows them no change. Run → run doesn't need it: only admins and auditors see that link, and the starter's page already shows them the step.
- **Changed after the run:** a workflow's edit doesn't matter, because the version that acted is judged. If a field becomes hidden, links disappear. If it becomes visible, they appear, as its old values do.

#### Policy tests (A2-3b)

Today the code looks up which fields a policy reads in the **current** access rules. If an admin later edits the policy so that it no longer reads a hidden field, old runs open up. So `Mask.policy` in `internal/workflow/visibility/mask.go` becomes `m.anything()`: a policy test counts as reading every field, as AI steps and `on_rejected` already do, and `rules` and `action` steps will (ADR-019-E3). Starters are judged by the same function.

The answer then no longer depends on the policy. So if a policy is deleted, readers with nothing hidden keep seeing those runs in full; today everybody loses the steps behind it. Security tested this and found it safe. Five cases in `visibility_test.go` expect the old rule and must be rewritten.

**The run page has this flaw today. It can wait for S121,** as the CTO ruled, under the two conditions in [A2-R7](#risks-and-residuals).

#### What each channel gives away

| Channel | Rule |
|---|---|
| **Gaps** | A hidden run is left out without a trace. The page has one fixed sentence **for every reader and ticket**: "The ticket's history lists every change, also those without a workflow's name." It never says that something is missing here. "Further steps hidden" stays where D8 and E4 show it |
| **Order** | By start time, then run id, newest first. No position numbers |
| **Filter** | `source` filters by what each entry already shows, never by the stored link. That would return hidden links without a name |
| **Counts** | No total, no "3 of 5", no number of unnamed changes, in the API or on screen |
| **Paging** | A page is filled with visible runs. `next_cursor` comes only if another visible one follows, and holds the last **visible** run |
| **Times** | Only those on the run's own page. If any choice is hidden: no end time, no bar with an end, no duration |
| **Live state** | "Waiting" shows as "Running", as in D8. The refresh depends only on the runs shown |
| **Errors** | A ticket or run that can't be seen: the 404 of an unknown one |
| **Started by** | If the rule hides the link: "Another workflow", as today |

### API (A2-6)

**`GET /records/{entity}/{id}/runs?detail=steps`**, for tenant admins and auditors
- Each item gains `run`: the same object as `GET /workflow-runs/{id}`, built by the same function. Without the parameter the answer stays as it is.
- `limit` with `detail=steps`: 20 by default, 50 at most. The step logs of a page are read in one query.
- Checks in this order: 404 for a ticket that can't be read, then 403 for anyone who is neither admin nor auditor.
- The run object, also on the run page, gains `started_by_run`: `null`, or `{id, workflow: {key, name}, step: {key, label}}`. `id` is null once that run is deleted.

**`GET /records/{entity}/{id}/history?source=workflow&source=ai`**, for everyone who can read the ticket
- `source` may be repeated. Allowed: `workflow` and `ai`. It is applied **after** the filter for outside users (`outsideHistory`) and before paging, and the cursor is bound to it. So a cursor never points to an entry that they can't see.
- Each entry gains `workflow`: `null`, or `{key, name, step, run_id}`. `step` and `run_id` are null for staff who aren't admin or auditor. `run_id` is null once the run is deleted. For outside users `workflow` is always null.
- **Order of reads:** (1) the ticket, the access check and the masks, as `nava_app`; (2) the audit entries with the 500-entry check, as `nava_audit_reader`; (3) the links of the page's entries, their versions, and which runs still exist, as `nava_app`. Links come last, so a change saved in between isn't shown without its name. They are judged with the masks from (1). Each version is loaded once per request.
- 422 `history_too_long` stays as it is.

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
  P->>P: put each change under its run and step
```

## The page, for the UX Design Lead

This section is enough to start the Stitch design. Reuse the parts of the run page and the Workflows card (`console/src/runs/`): state pill, step list, times, and the Stop and Retry dialogs. Texts in quotes are proposals unless marked *(exists)*; the meaning is fixed, the wording is yours.

**Who and why:** a tenant admin or auditor who asks "what did automation do on this ticket, and is anything stuck?". An auditor sees the same without Stop and Retry. The page should answer in this order: is something failed or open, what changed, which workflow led to which.

**Layout, top to bottom**

| Part | Content |
|---|---|
| **Header** | Link back to the ticket, its number and title, page title "Workflow activity" |
| **Runs** | One card per run, **newest start first**. 20 at a time, then "Show more" if the API says there are more. Never a total |
| **Older changes** | After the last run: changes whose run was deleted, newest first, each with time, workflow, step and change. Only once all runs are loaded, and only if there are any |
| **Footer, always** | "The ticket's history lists every change, also those without a workflow's name." with a link to the history, and "Runs are kept for 30 days after they end." |

**One run's card**

| Element | Content |
|---|---|
| **Name and state** | Workflow name; state pill *(exists)*: Running, Waiting, Finished, "Finished: {result}", Failed, Stopped, Needs attention, Status unknown, "Ended, result not recorded". Failed and Needs attention must stand out without relying on colour |
| **Times** | Started; Ended only if the API gives it. Duration only if both are there |
| **Started by** | What the run page shows *(exists)*: "{type} created", "{type} updated", "A date on the record", "Retry", "Another workflow". **New:** if `started_by_run` is given, "Started by {workflow}, step {step}". It links to that run's card, or to its run page if the card isn't loaded yet. Plain text if that run was deleted |
| **Steps** | In order, with time, type and way out, as on the run page *(exists)*. Steps passed in one go have the same time |
| **Changes** | Under the step that made them: "Priority: Low → High", one line per field, in the history's format. If the card has no such step, as in a run from before steps were recorded: at its end, under "Other changes by this run" |
| **Runs it started** | Under the step that started them: "Started {workflow}", linking up to that card. Only runs that are on the page and name this run |
| **Failure** | Step and reason, or "It failed at a step you can't see." *(exists)* |
| **Actions** | "Stop run" on an open run and "Retry" on a failed one, where the API allows it, with the existing dialogs. "Open run" leads to the run page with its diagram |

**Grouping.** The order stays by start time. Runs that belong together (started or retried) are marked, for example by a line or a label. Don't nest them: chains can be 8 runs long, and a phone has no room. A started run is always newer, so it stands **above** its starter.

**Loading the changes.** The page reads the history, newest first, page by page, back to the start of the oldest run shown. Cards appear at once; their changes follow. "Show more" reads on. On the last page of runs it reads the rest, for "Older changes". A change whose run isn't loaded yet isn't shown until it is.

**Retries.** Two cards. The new one says "Retry of the run from {time}"; the failed one says "It was retried on {time}." with "View the retry" *(exists)*. A change that the failed run saved stays on its card.

**States**

| State | Shown |
|---|---|
| Loading | Skeleton cards; "Loading the workflow activity" for screen readers |
| Runs fail to load | "We couldn't load the workflow activity." and "Try again" |
| Only the changes fail to load | Runs and steps stay, with one line above them: "We couldn't load what these workflows changed." and "Try again" |
| "Show more" fails | The cards stay; the error and "Try again" are in the button's place |
| A refresh fails | What is shown stays, with "We couldn't refresh this page. Last updated {time}." |
| No runs, no older changes | "No workflow runs to show." Also if all runs are hidden, so nothing else may be said |
| No runs, older changes | The same sentence, then "Older changes" |
| Over 500 history entries | Runs and steps, and above them "This ticket has too many changes to show them here. Use the audit log." with a link to it. The history says the same today. No "Older changes" |
| Hidden steps in a run | "Further steps hidden. They depend on information you can't see." *(exists)*. **Nothing about missing changes or links**, on the card or elsewhere |
| A step that changed only hidden fields | The step alone, like a step that changed nothing |
| A run from before steps were recorded | "Earlier steps not recorded." *(exists)* |
| A retry that has just started | "The new run is starting. Its steps appear here in a few seconds." *(exists)* |
| Needs attention, or on hold | The run page's notices *(exist)* |
| No access, or no such ticket | The console's usual 403 and 404 pages, also if access ends while the page is open |

**Refresh.** Every 30 seconds while a shown run is open. Scroll position, focus and opened parts stay. New runs appear at the top without moving what the reader is looking at. A changed state is announced to screen readers, once and politely.

**Accessibility and small screens.** Each card is a heading with a list, and the whole page works by keyboard. Touch targets are 44 px. Every link and button names its run ("Stop run: Escalate network incidents"). At 360 px there is one column, and long names wrap. Light and dark.

**Also to design**
- **On the Workflows card:** the link "See all activity", for admins and auditors only, also when the card is empty. Nothing changes for other staff.
- **In the ticket's history:** "Workflow *Escalate network incidents* changed Priority: Low → High". For admins and auditors the name links to the run while it exists, and the step is added. Without a name: today's text. Never a hint that a name is missing.

**Never show:** a count, a position number, a note that something was left out (except the existing "Further steps hidden"), or an end or duration that the API doesn't give.

**Sample:** *INC-1042, VPN down*. 09:00 "Triage new incidents" starts because the ticket was created, sets Category: none → Network, and starts "Escalate network incidents". That one sets Priority: Low → High, waits two days, then fails at "Assign to on-call" and is retried.

## What it costs

| | |
|---|---|
| **The link** | About 117 bytes per workflow change, about 400 with the most starters (7). **1.1 GB a year** at 26,605 runs a day with one change each, 1.5 GB with one starter each. That rate is SP-3's generated data, not a customer's |
| **Write keys altogether** | They are never deleted. They grow by about 4.8 GB a year today, and by 5.9 GB with the link |
| **Keeping runs for a year instead** | About 13.6 GB at any time, against 1.1 GB for 30 days. Not proposed; `NAVA_PURGE_WORKFLOW_REF_RETENTION` can set it later |

**Budgets, not measured yet** (server time for 95 of 100 requests, on a worst-case ticket: 1,000 runs, half of them hidden, 50 runs a page with 10 steps each, 500 history entries, 50 versions, up to 7 starters per run):

| Call | Budget |
|---|---|
| Runs with `detail=steps` | 150 ms |
| History with links | 200 ms |

The timed run is `Performance pending` and waits for the owner's CPU slot: about 30 minutes on 4 cores, 200,000 tickets and runs. A miss would be fixed by a smaller page or a better query, not by another table or API, so it isn't a design spike.

## Tests

| # | Must show |
|---|---|
| **A2-T1** | A workflow's change has its link, in the same transaction. A repeat changes nothing. A person's change has none. A run row with a NULL version, and a missing one: the change and its key are still saved. An insert of 0 rows fails the write. `validate` refuses each case of the guard, and the `CHECK` each bad shape |
| **A2-T1b** | Behind an open transaction, a save waits about 1 to 2 s, and the migration is tried again and succeeds. An interrupted index build is repaired by the next try |
| **A2-T2** | Retry: if the failed run hadn't saved the change, it is linked to the retry; if it had, to the failed run. Both again for a retry of a retry |
| **A2-T3** | **The main test.** Two tickets are alike except for the hidden field, so the workflow goes different ways. For a reader with that mask, every `workflow` and `started_by_run` is null in both, and the set of runs is the same. For a reader without a mask they differ. With the hidden choice before, after and beside the changing step, in a retried run, and in a starter. **With a policy test as the hidden choice, in the run and in a starter, and again after the policy was edited and after it was deleted.** [Security's test](ADR-024/A2/spikes/security/rfc065_s1_recheck_test.go.txt) is the unit test |
| **A2-T4** | Adding hidden runs (0, 1, 20, 101) leaves the answer of `runs?detail=steps` the same byte for byte, with `limit` 1 and 20 |
| **A2-T5** | The run in `detail=steps` equals `GET /workflow-runs/{id}`, for every state |
| **A2-T6** | After the run is deleted, the history still names the workflow and `run_id` is null. A hidden one stays hidden, also after its policy was edited |
| **A2-T7** | **Proves point 4 of the rule, which nothing has tested yet.** A change of only hidden fields: `workflow` is null for that reader, and named for one who sees the field. A partly hidden one keeps its name. Requester and outside user: null. Staff: name only. An admin who raised the ticket: everything |
| **A2-T8** | A starts B twice: each B names the right A. Starters NULL: no name. A retry keeps A, also after the failed run is deleted |
| **A2-T8b** | With `source`, an outside user gets the same answer and the same cursor presence, whether or not workflow changes exist that they can't see. An unnamed old change and an unnamed hidden one are both returned. A change saved between the reads has its name, or isn't in the answer |
| **A2-T9** | Tenant A never reads or writes tenant B's link, also if a run id of B is put into A's row. `nava_app` and `nava_worker` can't update a link |
| **A2-T10** | Screen: every state above, the footer in each, no count. An old answer never covers a newer one |

**API test scenarios**

| Operation | Scenarios |
|---|---|
| `GET …/runs?detail=steps` | 200; 400 unknown `detail`, `limit` over 50, or a cursor from another query; 401; 403 other staff, and the requester; 404 unreadable or unknown ticket, and another tenant's (same body) |
| `GET …/runs` | Unchanged |
| `GET …/history` with `source` | 200 with and without; 400 another value, or a cursor from another filter; 401; 404; 422 over 500 entries, also with the filter |
| `GET /workflow-runs/{id}` | 200 with `started_by_run`; the rest unchanged |

All are reads: nothing to replay, and nothing to refuse without writing.

### Tested so far, and not

**Tested** ([evidence](ADR-024/A2/spikes/README.md)): A2-3b as a trial on `main` at `fe750b6393`: Security's test of the edited policy failed before and passes with it. The insert and the `CHECK` on a cut-down copy. The four migration files through the real `nava-db migrate`, behind a 12 s transaction with saves going on: both sets worked on the 4th try, and no save failed. Sizes and query plans on the full schema.

**Not tested yet:**
- **Point 4 of the rule** (a change of only hidden fields stays unnamed). Its API doesn't exist yet. A2-T7 has to prove it.
- **Both budgets,** 150 ms and 200 ms.
- The new insert on the full schema with row security, and everything together with S88 and S38 as merged (S88 changed nothing in `internal/workflow/visibility`).

## Sequence

| # | Task in S121 | Role | After |
|---|---|---|---|
| 1 | Stitch design: page, history entry, link on the card | UX Design Lead | – |
| 2 | **The stricter policy tests (A2-3b), first.** Then the four migrations and the writes of both links (A2-T1, T1b, T2, T8, T9, and the unit test of A2-T3) | Backend | S38 merged (S88 is) |
| 3 | The rule and both API calls (A2-T3 to T7, T8b) | Backend | 2 |
| 4 | The page and the history entry (A2-T10) | Frontend | 1, and the API contract of 3 |
| 5 | Acceptance kit, with the timed run in the owner's slot | QA | 3, 4 |
| 6 | Handbook update | Technical Lead | 5 |

Task 2 could ship ahead of the rest. Links exist only from the day it ships, so each week earlier is a week more that the page can show.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **A2-R1** | On a ticket created after the release, a workflow's change without a name nearly always means that something is hidden from the reader. It can also point to the run: if only one listed run has a hidden choice, the change is probably its own, and an admin can read that workflow. It doesn't say which way the hidden decision went, beyond what the visible change says. Low | Security & Multi-Tenancy Reviewer | A customer treats the existence of a hidden workflow as confidential |
| **A2-R2** | With many hidden runs, the list reads further to fill a page, so a slow answer can hint at them. Already so for the card. Low | Security & Multi-Tenancy Reviewer | The timed run shows a difference that one request can tell |
| **A2-R3** | An administrator with one hidden field sees no links for many workflows: every one with an AI step, an `action` or `rules` step, a policy test, or an update that can be refused (`on_rejected`). With a policy test they also see fewer steps on the run page than today. Info | Solution Architect | A customer reports it |
| **A2-R4** | The link isn't part of the sealed audit chain. It can only be inserted, and no runtime role can change it. Low | Solution Architect | An auditor needs proof of which workflow acted |
| **A2-R5** | Names come from the version that ran and stay on old tickets for good. A name that gave something away can't be withdrawn by renaming the workflow. Low | Security & Multi-Tenancy Reviewer | A customer asks to withdraw a name |
| **A2-R6** | Write keys become history. Old keys could be deleted today once no retry can use them; a workflow's keys must now stay as long as the ticket. Info | Postgres & Data Modeling Specialist | Someone wants to delete write keys. The links can then move to a table of their own |
| **A2-R7** | Until S121 ships, editing an access policy can open run pages and results that a policy test had hidden, for up to 30 days after the run ended. It stays within one customer. **Two conditions (CTO):** (1) the stricter rule is in S121's **first code task** (task 2 above); (2) **if a customer goes live before S121 ships, the fix ships on its own before that, as a bug**: about ten lines and five test cases. The Solution Architect knows of no live customer; nobody has checked this separately. Low | Solution Architect | **A customer's go-live date is set before S121 has shipped.** S121 deletes this row |

They are in the [register](../security/accepted-risks.md) as AR-TICK-1994-01 to -07.

## Invariants

| | |
|---|---|
| **I1** tenant wall | New columns on two tables with forced row security and tenant-led keys. Every new read also names the tenant |
| **I4** one write pipeline · **I7** nothing twice | The link is written inside the pipeline, in the same transaction. A repeat finds its key and writes nothing |
| **I5** one access check | One function in `internal/workflow/visibility` |
| **I6** replay-safe | No change to workflow code. The write is in an activity |
| **I2, I3, I8, I9** | Not touched. No new role or grant |

## Rejected options

| Option | Why it lost |
|---|---|
| **Store run and step in the audit entry** | The audit list and export show it and aren't filtered by D8, which is why D11 keeps the workflow out of them. Its advantage, a link sealed against tampering, is real (A2-R4) |
| **Derive the link from today's write key** | Wrong for retries, and without version and starters it must be hidden once the run is deleted |
| **A new table of links** | About twice the size (246 bytes per change against 117), plus a second insert, policies, grants and isolation tests |
| **Show a link whenever its own step is visible** | Leaks by what is missing (A2-3) |
| **Filter the history by the stored link** | Returns hidden links without a name, so "no name" would always mean "hidden from you" |
| **A `CHECK` that requires the version** | A run row without one would make the change fail on every retry |
| **One new call that returns everything** | Repeats the history's masking and its 500-entry limit, and one long ticket would fail the whole page |
| **The page asks for each run on its own** | 21 requests for 20 runs |
| **Other staff open the page with less detail** | Under D8 they get name, state and result. That is the card |
| **Keep runs longer** | Cost without a request. One setting changes it later |

**Dissent:** none left. The Technical Architect proposed filtering the history by the stored link; the CTO ruled for Security's `source` filter.

**Different from RFC-065 revision 1:** A2-3b moves from task 3 to the first code task (the CTO's condition); the two wording fixes on migrations; A2-R3 also names `action` and `rules` steps, which ADR-019-E3 makes hidden choices (S81 builds them) for anyone with a hidden field; the page section is longer, and its empty state no longer says that no workflow has run, because hidden ones may have.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) asks of every decision whether it makes us measurably better than Salesforce, ServiceNow or Freshworks, and whether it repeats one of their known problems. "None" is a valid pass.

**Result:** PASS
1. **Axis moved:** none. A view per ticket is usual elsewhere ([comparison in the RFC](ADR-024/A2/rfc/RFC-065-all-workflow-activity-on-a-ticket.md#how-others-do-it)).
2. **Pain points:** avoids none in the register, and risks repeating none.
3. **Measured by:** not applicable, because no claim is made.
4. **Parity:** I1 to I9 unchanged.
