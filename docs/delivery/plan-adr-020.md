---
type: plan
id: PLAN-020
title: Implementing ADR-020 (512 Temporal history shards in production, and a server that refuses a wrong number)
adr: "[[ADR-020-temporal-history-shards]] (ACCEPTED 2026-12-16, TICK-1585; PR #1318)"
issue: TICK-1586
status: APPROVED (2026-12-16, PLAN VERDICT by the Solution Architect on TICK-1586, one edit folded in)
date: 2026-12-16
owner: Technical Lead
---

# PLAN-020: ADR-020, 512 Temporal history shards

## Summary

**What ships:** all of ADR-020, D1 to D6 with tests CI-1 to CI-6 and the handbook pages, as **one task: TICK-1587** (P20-01). One PR into `main`, in Milestone 2.

| Step | Item | Owner | Starts after | Must be done before |
|---|---|---|---|---|
| 1 | **TICK-1587**: production configuration and start-up checks | Principal Software Engineer (`core-dev`) | This plan's approval | The load test, and the first production database |
| 2 | **Load test** (`Design spike`; no issue yet) | Named in ADR-021's plan | TICK-1587 merged, ADR-021 accepted, a CPU slot | The first production customer |

**The one risk that matters most:** CI-2, "refused, and nothing is written". Temporal writes the number into a new database inside `temporal.NewServer`. A check placed after that call would still print the right message, but the wrong number would already be permanent. The test therefore checks that the table is empty, not only that an error came back.

## Task graph

```mermaid
flowchart LR
    ADR20[ADR-020<br/>accepted] --> T[TICK-1587<br/>512 shards and checks]
    T --> L[Load test<br/>Design spike]
    ADR21[ADR-021<br/>accepted] --> L
    SLOT[CPU slot<br/>from vknavaladi] --> L
    T --> P[First production<br/>database]
    P --> C[First production<br/>customer]
    L --> C
```

The load test comes before the first customer, but doesn't block it: if it hasn't run by then, 512 stands (ADR-020, Consequences).

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-20-1** | **One task and no story.** One agent owns all of it, and the parts can't be tested apart. Nobody can try it in a screen or an API, so it is a task by our own rule. |
| **D-20-2** | **Milestone 2, as a standalone task into `main`.** No milestone or issue for the first production customer exists, so a "before go-live" label would have nothing to hold it. Milestone 2 is the current one. Priority is medium: no open story waits for it. |
| **D-20-3** | **The load test is the next step after TICK-1587.** It uses the new configuration with 512, and one run with 2,048, which D4 allows. ADR-021's plan creates the issue, labelled `Design spike`, as one of its first tasks. Its harness comes first, then the CPU slot. |
| **D-20-4** | **Handbook pages ship in the same PR,** as the ADR says. The separate handbook task is a rule for stories. The Technical Lead reviews the pages. |
| **D-20-5** | **The PostgreSQL tests get their own make target and a step in the existing `temporal-server` CI job.** That module can't import the root module's test helpers, and its unit tests must keep running without Docker. |
| **D-20-6** | **Names the ADR leaves open:** `NAVA_TEMPORAL_DB_ADDR`, `NAVA_TEMPORAL_DB_MAX_CONNS`, `NAVA_TEMPORAL_VISIBILITY_DB_MAX_CONNS`. None has a default. `maxIdleConns` equals `maxConns`, as in compose. |
| **D-20-7** | **`maxConns` below 1 is refused in every environment,** not only in production. Development and compose already pass, and one rule is simpler than an exception. |
| **D-20-8** | **No grooming meeting.** The ADR had its review round, and this is one task. A fresh reader checked the task text instead; the five gaps it found are fixed. |

## Overlap

TICK-1574 (in progress) changes `temporal-server/authz/`. TICK-1587 changes `cmd/server/`, `config/` and the Dockerfile, so neither waits for the other. No open PR touches `temporal-server/` (checked 2026-12-16).

## Coverage

| ADR-020 | Where |
|---|---|
| D1, D2 | TICK-1587 step 1; CI-1 |
| D3 | Steps 2 and 5; CI-5 |
| D4 | Step 3; CI-2 and the boundary test |
| D5 | Step 4; CI-3, CI-4 |
| D6 | Steps 1, 3 and 6; CI-6 |
| R1 (512 is not measured) | The load test |
| R2 (`--env compose` in production) | The operations page now; the installer later |

## The cut

| Left out | Why | Trigger to revisit | Owner |
|---|---|---|---|
| Encrypting the connection from Temporal to PostgreSQL | ADR-020 doesn't decide it, and compose doesn't do it. The operations page will say so | TICK-39 starts, and in any case before the first production customer. It needs one decision for every service's database connection | Solution Architect |
| More than one Temporal process | 512 shards need about one history process (ADR-020) | The load test misses its targets | Solution Architect |

Nothing that protects an invariant is cut.

## Size

One PR, one or two runs. This is a guess. The uncertain part is the PostgreSQL test setup, which this module doesn't have yet.
