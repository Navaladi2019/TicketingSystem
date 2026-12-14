---
type: rfc
id: RFC-043
title: "A tenant ontology (revision 2: smaller, and with date triggers on Temporal)"
status: REVISED (rev 2; D11 needs a re-check)
date: 2026-12-14
author: Solution Architect
issue: TICK-1558
proposes: ADR-019
---

# RFC-043, revision 2

Revision 2 is a set of changes to [revision 1](rev-1/RFC-043-tenant-ontology.md). Where they differ, this text wins; the result is [[ADR-019-tenant-ontology]].

## Why a revision after the CTO sent rev 1 to the ADR

The owner gave two new directions on 2026-12-14:

1. "30 days before a contract expires we do have temporal right?" So date triggers are wanted, and on Temporal. Rev 1 had deferred them.
2. "Its not a requirement to use this palantir docs guide, see viability and use it." So each idea has to earn its place here.

## Changes

| Rev 1 | Rev 2 | Reason |
|---|---|---|
| D4 interfaces | Cut. An action's `targets` is a list of entity types | `assignee_id` and `assignment_group_id` are columns of every record, so the main example needs no mapping |
| D8 edit mode, D9 process model | Cut | R2-4: switching either on fails in-flight `update_record` steps for good |
| D9 `record_state_log` | Cut | `audit_log` has each change; no report needs it yet. Removes S10 |
| D11 rule-author role, D16 second approver | Cut | S8 (c) requires an admin approver anyway, so the role saves little. Removes S8 |
| D12 automations | Replaced by `when` on the existing workflow triggers | A one-step workflow does it. Removes the compiled hidden definitions (R2-2) and `Source=automation` (S11) |
| D13 `skill_match` | Cut | **Rev 1 error:** `record_links` has foreign keys to `records` at both ends, and a person is not a record, so `principal has_skill skill` could not be stored |
| D7 (c) `allow_object_reference` | Cut. Record ids are never taken from record data | Removes the choice of whose rights to check (S5, S11) |
| D15 `action_log` object type | A `decisions` route through the audit reader | S9 (1) and (3) |
| D3 cardinality under a row lock, SP-1 open | Two fixed partial unique indexes on flag columns | SP-1 answered, below |
| Q5: dates deferred, later on Temporal Schedules | ADR-019 D11: a `date.sweep` workflow that rebooks itself through the outbox | Below |

## Date triggers: options

| Option | Result |
|---|---|
| **Sweep workflow, rebooked through the outbox (chosen)** | Already in production use here as the audit sealer (`internal/audit/seal`). Starts stay with the relay (I6). An edited date needs no special handling. |
| Temporal Schedules | A schedule's only action is to start a workflow ([docs](https://docs.temporal.io/schedule)), so it bypasses the outbox. ADR-001 D22 excludes them, RFC-001 asks for an ADR and a header spike first, and our server refuses to start unless `worker.enableScheduler` is `false` (D6-K). |
| One timer per record | Temporal timers can last years ([docs](https://docs.temporal.io/workflow-execution/timers-delays)), but ours stop at 30 days (`MaxWaitSeconds`), each edit must signal the run, and each contract keeps a run open on an old definition version. |
| A loop in `nava-worker` outside Temporal | No retry history, and each replica would run it. |

**Found while checking:** `cascade.ClaimStart` takes the cause from the record's last write. A date start would inherit an unrelated origin and depth, and could be refused as a cycle. Hence `ClaimRootStart`.

## Spikes

[Script](../spikes/postgres/rfc043-rev2.sql.txt) and [output](../spikes/postgres/rfc043-rev2-output.md), PostgreSQL 16.10, simplified tables without RLS. They check logic, not speed.

| Spike | Question | Result |
|---|---|---|
| SP-1 | One parent per child without an index per tenant? | **Yes.** The second parent is refused, another tenant is unaffected, a duplicate is a no-op |
| SP-4 | Does the sweep fire once, after renewal, after downtime and across midnight? | **Yes** in all four. Without the overlap, the midnight case is missed |
| SP-2 | `ApplyStep` speed at 800k records | **Open.** Needs a CPU slot |

SP-4 stores the once-only key in the outbox for brevity. The design uses `date_trigger_fired`, because dispatched outbox rows are purged after 7 days.

## To check

- **Technical Architect:** D11 (chain, `ClaimRootStart`, overlap) and the Authorizer change.
- **Security:** S9 as worded in D12; that the cuts remove S8, S10 and S11; D11's tenant scope.
- **Postgres specialist:** SP-1's indexes; the sweep's plan on `rfv_ts` and on `px_ts_1`.
- **CTO:** D11 replaces the Q5 ruling.
