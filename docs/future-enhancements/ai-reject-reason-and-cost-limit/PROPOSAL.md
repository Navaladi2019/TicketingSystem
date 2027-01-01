# Proposal: a reason for a rejected AI suggestion, and a monthly AI cost limit

**Status: future enhancement, decision not taken (2027-01-01).** A draft by the Solution Architect for TICK-2016, [G1](../../product/genai-comparison/README.md#g1-we-dont-keep-why-a-person-rejected-a-suggestion) and [G3](../../product/genai-comparison/README.md#g3-the-monthly-limit-on-ai-cost-doesnt-work). Nobody has reviewed it, and nothing is planned from it. If the owner wants it, it becomes an amendment to ADR-012 and goes through the normal reviews. The two parts don't depend on each other.

**What would change:** a person who rejects a suggestion of the AI can pick a reason from a short list. An administrator can set the most that AI may cost in a month, and sees how much of it is used.
**Why:** without reasons, we and our customers can't learn what the AI gets wrong, and the reasons for suggestions decided before this exists are lost. Without a monthly limit, only each single AI step is limited, so many tickets together can still run up a large bill.
**What you would see:** press Reject and pick "The suggested values are wrong"; an administrator who may see everything finds that reason beside the suggestion. Set a limit of 50 a month: once the next request could go over it, AI agents send nothing more until the next month or a higher limit, and their tickets go on by the path the administrator drew for errors.
**Codes used below:** **[ADR-012](../../adr/ADR-012-ai-in-workflows.md)** = the decision on AI in workflows; **[A3](../../adr/ADR-012-A3-one-exit-from-an-ai-step.md)**, **[E8](../../adr/ADR-012-E8-ai-settings-before-every-call.md)**, **[E10](../../adr/ADR-012-E10-hidden-ai-step-no-decider.md)** = changes to it. **RFC-030** = the proposal behind it. **Tenant** = one customer. **Run** = one agent at work on one ticket. **Decider** = a person who may accept or reject a suggestion. **Level 3** = a reader from whom no field is hidden. **Micros** = millionths of the installation's currency. **Reserve** = count the most that a call can cost before it is sent. **`on_error`** = the path out of an AI step for failures. **S40, S41, S45, S56** = the stories for AI triage, customers' own agents, AI that acts by itself, and the AI design assistant.

> **Invariants source.** The project description is empty, so the check against its invariants is **incomplete**. Checked against [ADR-001](../../adr/ADR-001-platform-blueprint.md) I1 to I9 instead: [below](#invariants-adr-001).

## Part 1: why a suggestion was rejected

| # | Proposed | Why |
|---|---|---|
| **F1 · one column** | `ai_suggestion.reject_reason text NULL`, with a check: empty, or `status = 'rejected'` and a value of the list below. `nava_app` may read it, and write it with the decision. The trigger `ai_suggestion_decide_once` covers it too, so it can't change afterwards | One fact about one decision |
| **F2 · a fixed list, optional** | `POST /api/v1/ai/suggestions/{id}:reject` takes `{"reason": …}`. No body, no member or `null` means "not given". Another value is 422 `reject_reason_invalid`, checked before the suggestion is looked up, so the answer is the same for every id. **No free text** | Text could carry a value that other readers may not see. A required reason would be picked at random |
| **F3 · who sees it** | Level 3 only: in the list of suggestions and in the AI run view, beside who decided. It stays when the run's texts are deleted, as that does | A decided suggestion is shown only to them already, so there is no new rule |
| **F4 · nothing acts on it** | The agent is told only "rejected", as today. No threshold, alarm or learning reads the reason. S45 decides on its use | Otherwise a person's click would change what the AI does |

| Value | On the screen |
|---|---|
| `wrong_values` | The suggested values are wrong |
| `not_needed` | This change isn't needed |
| `not_enough_information` | The ticket says too little |
| `looks_manipulated` | The ticket tries to trick the AI |
| `other` | Another reason |

The list has no "wrong category" or "wrong priority": actions belong to the customer and can have any inputs.

## Part 2: the monthly limit

`tenant_ai_settings.monthly_cost_cap_micros` exists, but nothing sets or checks it.

| # | Proposed | Why |
|---|---|---|
| **F5 · a counter, reserved before the call** | New table `ai_spend_month`, one row per tenant and month. Before each model call, one statement adds the most that the call can cost, **only if the sum stays within the limit**. If not, nothing is sent and the step takes `on_error`, reason `monthly_cost_limit`. The limit is read in that statement, so a change applies from the next call, as in E8 | Adding up past calls lets agents that ask at the same moment all pass: in the [test](test/README.md), 1,800 was spent of 1,000. With the counter, 990 |
| **F6 · corrected after the call** | When the reply is stored, the counter changes by the same amount as the run's own `limit_micros + open_micros` in `agent_run.usage`, in the same transaction. If a worker dies, its reservation stays counted. It is never corrected below 0 | One rule for both sums, and it errs on the side of spending less |
| **F7 · always counted** | The counter also runs without a limit. **A month is a calendar month in UTC.** A call belongs to the month in which it was reserved | An administrator who sets a limit mid-month starts from the true sum |
| **F8 · a model without a price** | With a limit set, its calls are refused: `unknown_price`, as for the limit per step. Without one, they are allowed and counted in `unpriced_calls`. For a free model, enter the price 0 | A limit that silently leaves calls out isn't one |
| **F9 · set and see** | `PUT /api/v1/ai/settings` gets a fourth member, required like the others: `monthly_cost_cap_micros`, 0 or more, or `null` for no limit. Through a host app it can't be changed. New: `GET /api/v1/ai/usage`, for the callers of `listAIModels` | The used amount isn't part of the settings: it changes all the time, and their ETag must not |
| **F10 · before AI steps open** | The check is in `main` before customers can publish AI steps: one more publishing gate in TICK-1362 | The first customer would have no limit |

```sql
CREATE TABLE ai_spend_month (
  tenant_id      uuid   NOT NULL REFERENCES tenants (id),
  month          date   NOT NULL CHECK (extract(day FROM month) = 1),
  spent_micros   bigint NOT NULL DEFAULT 0 CHECK (spent_micros >= 0),
  unpriced_calls bigint NOT NULL DEFAULT 0 CHECK (unpriced_calls >= 0),
  PRIMARY KEY (tenant_id, month)
);
-- ENABLE and FORCE row security. nava_worker: SELECT, INSERT, UPDATE (spent_micros, unpriced_calls).
-- nava_app: SELECT. Nobody: DELETE. Each policy tests the tenant.
```

The reserving statement is in [reserve.sql.txt](test/reserve.sql.txt).

- **Where:** in `prepare` (`internal/ai/agent/turns.go`, PR #1693), after E8's check and the step's own limits, and before the usage is saved. A refused call reserves nothing.
- **Locks:** the run's row first, then the counter, which is always the last. The counter is held until that short transaction ends, never during the model call. So calls of **one** tenant wait for each other for that long, and other tenants don't.
- **`GET /api/v1/ai/usage`:** `{"month": "2027-01", "spent_micros": …, "monthly_cost_cap_micros": … or null, "unpriced_calls": …, "unpriced_roles": [...]}`. `unpriced_roles` lists the jobs whose active model has no price, so the screen can warn before a limit is saved that these agents would stop.
- **What a person is told:** the settings screen says that the limit uses the prices entered with the model and isn't the provider's bill, that agents stop and don't come back when a new month starts, and that suggestions already waiting can still be decided.
- **Not counted:** customers' own agents (S41), whose cost we never see. The design assistant (S56) must use the same check.

## Invariants (ADR-001)

| Rule | Effect |
|---|---|
| I1, I2 tenant wall | Kept. The new key leads with `tenant_id`, with forced row security. Tested: tenant B's worker can't read or write A's row |
| I3 least rights | Two roles get only what is listed above |
| I6 deterministic path, I7 nothing twice | Kept. The refusal is an activity's result. A repeated call reserves again and is counted again |
| I8 AI within set limits | Strengthened |
| I4, I5, I9 | Not touched |

## Tests

| # | Must show |
|---|---|
| **T1** | Each reason is stored with the decision, and none is allowed. With another value: 422, still waiting, no signal. Directly in the database: no reason on an accepted or waiting suggestion, and no change after the decision |
| **T2** | A reader below level 3 gets the reason in no answer. Level 3 still gets it after the run's texts are deleted |
| **T3** | Many runs of one tenant at once: the sum never passes the limit. **Red first** with a check that adds up past calls |
| **T4** | At the limit: no request at the fake model, `on_error`, `monthly_cost_limit`. Limit raised: the next run works. Lowered during a run: its next call is refused |
| **T5** | After a reply, a timeout, a dead worker and a stop during a call, the counter equals the sum of `limit_micros + open_micros` over the tenant's runs |
| **T6** | A call reserved in the last second of a month and answered in the next one: the correction goes to the old month |
| **T7** | A model without a price: refused with a limit, counted without one. Price 0: allowed, also with limit 0 |
| **T8** | Tenant A is at its limit, tenant B's agent goes on. Neither role can touch another tenant's row |

**API test scenarios**

| Operation | Scenarios |
|---|---|
| `POST /ai/suggestions/{id}:reject` | Gains: 200 with and without a reason; 422 `reject_reason_invalid`, nothing written, the same for an unknown id; a replay writes once. All others as in A3 and E10 |
| `PUT /ai/settings` | Gains: 200 with a number, 0 and `null`, one audit entry; 422 `ai_settings_invalid` if missing, negative or not a whole number; 403 through a host app that changes it. Nothing is written on a refusal |
| `GET /ai/usage` | 200, also without any call yet (0); 401; 403 as for `listAIModels`; 429, 500 and 501 as for its neighbours. Never another tenant's sum |

## Consequences

- **S40 would get a little bigger, and no story is added.** TICK-1360: F1 to F4. TICK-1362, beside the limit on parallel runs: F5 to F10. TICK-1872: the list at Reject, the field for the limit and the amount used; the UX Design Lead adds them to the drawings first.
- **Two migrations:** a nullable column on `ai_suggestion`, which is empty until S40, and a new table. Nothing is moved.
- **The new member of `PUT /ai/settings` is required,** so a script written for S37 gets 422 until it sends it. There is no screen yet. It goes into `api/CHANGELOG.md`.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **R1** | The bill can differ from our sum: the prices are typed in, and a provider can count more tokens than we estimated. One call can then pass the limit by that difference | Solution Architect | A customer's bill is more than 10 % above our sum |
| **R2** | Nobody gets a message when the limit is near or reached. The administrator sees it on the settings screen, and staff see tickets on the path for errors | Product Manager | The first customer who is surprised by it |
| **R3** | One tenant's calls queue at one row. Not measured; at most 50 agent calls run at once per worker | Postgres & Data Modeling Specialist | Waiting for this row shows in traces |
| **R4** | If the operator changes the installation's currency mid-month, that month's sum mixes two | Technical Lead | An operator changes it |

## Rejected options

| Option | Why |
|---|---|
| Free text beside the reason | It could carry a hidden value, and would need the rules for AI texts |
| Also store which inputs were wrong, or what would have been right | The ticket shows what the person set afterwards. Accepting with a correction is a design of its own: S45 |
| Add up `agent_run` or `agent_turn` before each call | Doesn't hold for parallel calls. A run can span two months, and a failed attempt has no turn |
| Warn only, as Salesforce and ServiceNow do | The bill still grows |
| Pause agents until the next month | Tickets could wait for weeks |
| A limit for each workflow or agent | The limit per step exists. Nobody has asked for more |
