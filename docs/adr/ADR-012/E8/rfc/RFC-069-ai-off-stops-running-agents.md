---
type: rfc
id: RFC-069
title: "Switching AI off, or changing its region, also stops agents that are already running"
status: ARCHIVED (approved in round 1 without a revision)
date: 2027-01-01
issue: TICK-2004
becomes: ADR-012-E8 (erratum to ADR-012 D7)
---

# RFC-069: AI settings are checked before every model call

> **Archived.** Posted on TICK-2004 as "RFC-065", and renumbered because ADR-024-A2 uses that number. [ADR-012-E8](../../../ADR-012-E8-ai-settings-before-every-call.md) is the decision and wins where the two differ: a request ends after 120 s, not 130 s, and more tests were added.

**What changes:** when an administrator switches AI off, or changes the region where AI may run, agents that are already working send nothing more to the AI model.
**Why:** today both settings are checked only when an agent starts. It can wait up to 30 days for a person and then send ticket text again.
**What you'll see when it's done:** switch AI off while an agent works, and its next request is never sent. Its workflow takes the path for errors. A suggestion that already waits can still be accepted.
**Codes used below:** `opt_in` = AI on or off. `residency` = the one region allowed, empty = any. D7, D-13-21 = the decisions on models (ADR-012) and regions (plan). `on_error`, `next`, `on_rejected` = paths out of an AI step. `max_proposals` = how many actions an agent may suggest, 1 for triage. S40, S41, S43, S45 = the stories for triage, customers' own agents (two) and AI that acts by itself.

## Decisions

| # | Decision | Why |
|---|---|---|
| **R1 · `opt_in`: stop (A)** | Read before every model call, retries included. Off, or no settings row: no call, `on_error`, reason `not_opted_in` | "Off" must mean that no more text leaves |
| **R2 · `residency`: stop (A)** | Read in the same statement. If it is set and isn't exactly the region of the run's pinned model version: no call, `on_error`, reason `no_model`, as at the start. **The run never moves to another model** | Each call is a new transfer, so today's limit counts. Moving would break the pin (RFC-030 D16) |
| **R3 · waiting suggestions stay open** | People can still accept or reject, and an accepted action runs | Neither sends text, and a person decides |
| **R4 · switch during a call** | A call already sent isn't cancelled. Its reply and cost are stored, and a suggestion in it may wait for a person | Cancelling can't bring the text back |
| **R5 · off, then on** | Only the value at the moment of a call counts. An agent that made no call while AI was off **continues**. One that tried has ended and **doesn't come back**. Same for `residency` | The promise is "nothing leaves while it is off". Stop is for ending a run for good |
| **R6 · record** | Erratum **ADR-012-E8** (`.md`, `.html`). Its PR also updates D-13-21 and `accepted-risks.md` | D7 itself says "per run", and a plan can't change an ADR |

**What we promise (R4):** once the save has answered 200, no new check lets a call through. A call checked just before it can still go out and run until its attempt's limit, 130 s (`callTime + 2*blobTime`, `adkhost/workflow.go`). Closing that gap would mean locking the settings during the call, so switching off could wait that long. *Unverified: that the limit always cancels the HTTP request.*

**After a decision while AI is off (R3):**

| The agent | Accepted | Rejected |
|---|---|---|
| Has no suggestions left (always so for triage) | Action runs, `next` | `on_rejected`, or `next` if an earlier action ran |
| May suggest again, so a model call is due | Action runs, then `on_error` | `on_error` |

So a switch during triage's wait has no effect. It stops triage only in the turns before its suggestion.

## Build and tests

- `planSQL` (`internal/ai/agent/turns.go`) gets a `LEFT JOIN tenant_ai_settings`, and `build` refuses. **`readPlan` must not return it as an error:** `record` and `Answer` use it too, and must still store a late reply.
- No change to tables, grants or workflow code. The refusal is an activity result like `model_gone`, so replays aren't affected.
- Text: the API description of `putAISettings`, the handbook, and the settings page, which says before saving that running agents will stop.
- The rule also binds each call of the design assistant (ADR-012-A1) and, in S41 and S43, everything sent to a customer's agent except a cancel.

| Test (real PostgreSQL, requests counted at the fake model) | Expected |
|---|---|
| 1. Between two turns: off; settings row missing; `residency` set to another region; set while the model has none | 1 request, `on_error`, the reason above |
| 2. `residency` set to the model's region; emptied | Goes on |
| 3. Off after a failed attempt, before its retry | No second request |
| 4. Off during a call | Reply and cost stored, suggestion waits |
| 5. Off during a wait, for each cell of the table above | As in the table. An accepted action runs once |
| 6. Off and on again during a wait, `max_proposals` 2 | The next call is made |
| 7. Tenant B switches off | Tenant A's agent goes on |

Tests 1 and 3 must fail on today's code.

## Rejected

- **B, running agents finish:** text can leave up to 30 days after "off". For `residency` alone, it would go to a region the customer has just ruled out.
- **End all runs and suggestions at the switch:** needs a job across all runs and discards pending decisions, but protects no more text.
- **Pause until AI is on again:** the ticket's workflow could hang with no end.

## Accepted risks

| Risk | Owner | Look again when |
|---|---|---|
| The gap in R4 | Security & Multi-Tenancy Reviewer | A customer needs a hard cut-off |
| A region change ends every agent whose model is elsewhere, at its next call | Solution Architect | Customers report lost work |
| A host app may already switch AI off, and now stops running agents with it | Security & Multi-Tenancy Reviewer | Misuse is seen |

## Open

1. **Security & Multi-Tenancy Reviewer:** is the gap in R4 acceptable?
2. **Technical Architect:** does the 130 s limit hold for the HTTP request?
3. **S45 must settle before it opens:** may an action run **without** a person while AI is off? I would turn it into a suggestion.

**Invariants:** the project description is empty, so I used I1 to I9 in ADR-001 §1, which ADR-012 names as the source. None is weakened.
