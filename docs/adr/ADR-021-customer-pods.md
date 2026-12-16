---
type: adr
id: ADR-021
title: "Customer pods: several copies of the platform, and moving a customer between them in minutes"
status: PROPOSED
date: 2026-12-16
issue: TICK-1585
rfc: RFC-044 rev 2 (docs/adr/ADR-021/rfc/RFC-044-tenant-pods.md)
supersedes: none
amends: "ADR-001 A.2 and A.3 (one Temporal namespace per pod; a restart kind; new roles and policies); ADR-004 R10 and ADR-004-A1 A1-9 (import and export roles, during an open move only); ADR-011 D1, D3, D11 (labelled addresses); ADR-012 D11 (a unique index) and its agent stories (restart conditions); ADR-016 D3, D6 (state changes during a move; the hold)"
---

# ADR-021: customer pods

**Status: PROPOSED, 2026-12-16.** Security and Postgres approved with conditions, and the Technical Architect asked for three text fixes. The CTO closed the debate and ruled on signal order. Every condition is included ("Conditions", below).

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead.

**What changes:** customers can be spread over several separate copies of the platform, and one customer can be moved to another copy while its running work continues there.
**Why:** today there is one copy. A fault or a very busy customer can affect everyone, and nobody has measured how many customers one copy can carry.
**What you'll see when it's done:** first, addresses and saved positions that make a later move possible. Later, an operator picks a customer and a target copy. The customer keeps working while its data is copied, sees "being moved, try again shortly" for a few minutes, and then finds every ticket, timer and approval where it was.

**Codes used below:**
- **Tenant** = one customer. **Pod** = one full copy of the platform for a group of tenants; not a Kubernetes pod. **Old pod**, **new pod** = where a moving tenant leaves and arrives.
- **Temporal** = the engine that runs our workflows. A **run** = one running workflow. **Interpreter** = the workflow that carries out a tenant's own workflow definition. A **signal** = a message to a run, such as an approval. **Keycloak** = our login server.
- **Outbox** = the table where a saved change also books workflow starts and signals. **Relay** = the process that sends them. **Purge** = the process that deletes expired rows. **Group sync** = the process that copies group members from Keycloak. **`workflow_ref`** = the table with one row per run. **`NextStep`** = the interpreter's activity that decides the next step.
- **Directory** = a small database that says which pod a tenant is in. **Router** = the server in front of all pods that reads it. **Label** = a random, permanent name for a tenant in an address.
- **Fence** = the check at the start of every tenant transaction (D7). **Phase** = how far a tenant's move is. **Epoch** = how many times a tenant has moved.
- **I1–I9** = the ground rules in [ADR-001](ADR-001-platform-blueprint.md). **RFC §n** = a section of the [archived RFC](ADR-021/rfc/RFC-044-tenant-pods.md). **SP-M…, CI-…** = its spikes and tests.
- **TICK-38** = deleting a tenant. **TICK-1345** = numbering signals ([ADR-012](ADR-012-ai-in-workflows.md) D11). **TICK-1490** = holding the workflows of a suspended tenant ([ADR-016](ADR-016-operator-tenant-management.md) D6). None is built.

## Decision

RFC §3.2, §4, §5, §6, §9 and §10 (revision 2) are the normative detail. Where they differ from this page, this page wins. D4, the shard count, is [ADR-020](ADR-020-temporal-history-shards.md).

| # | Decision |
|---|---|
| **D1 · pod** | Each pod has its own PostgreSQL, Temporal, services, certificates and passwords. Keycloak, the directory, the router, the mail server and monitoring are shared. Pods never connect to each other. |
| **D2 · directory** | It maps organizations, domains, portal hosts and labels to pod **ids**. Pod addresses are only in the router's deployed configuration, and the router checks each pod's certificate. Each pod still finds the tenant in its own database, so **the directory only routes (I2)**. Each pod has its own login, for its own tenants' rows only. |
| **D3 · move** | The job `nava-move` copies while the tenant works, then pauses it for **at most 5 minutes** and undoes the move if the checks haven't passed after 4. **Both numbers are unverified** until SP-M3 and SP-M5 run. The steps are below. |
| **D5 · pod size** | Unverified. A `Design spike` (RFC §6) measures it; plan for 70% of the largest size that passes. |
| **D6 · addresses** | No address a customer stores may name a pod. Webhooks use `{label}.in.<domain>`, and mailboxes use `{mailbox}@{label}.in.<domain>`. Labels and portal hosts are never given to another tenant. |
| **D7 · write stop** | Every tenant transaction takes a shared lock for its tenant, then reads the phase. To stop writes, the job commits the new phase and waits, 30 s at most, only for transactions that already hold the lock. Nothing takes the lock exclusively. |

### How a move works (D3)

| Step | What happens | Going back |
|---|---|---|
| **1 · open** | The operator route in the old pod records the move in the directory, with an expiry. The **new pod's own** onboarding service finds it there and creates the tenant's rows. The job can't open a move | Cancel |
| **2 · copy** | Rows are copied in key order. Triggers log the key of every row changed meanwhile, in the same transaction. The job then copies or **deletes** each logged row as it is now | Delete the partial copy |
| **3 · full checks** | Every row, reference and the audit chain are compared while the tenant works | As 2 |
| **4 · pause** | A running group sync ends first, then writes stop. Needs at least 1 hour before the expiry (proposed) | Automatic, back to copying |
| **5 · finish** | Last changes, restarts booked, short checks. Last, proof that the job can still write to the directory and the new pod | Automatic after 4 minutes: one update, because no run was stopped |
| **6, 7, 8** | Close the old pod, switch the directory, open the new pod | 6 and 7: by the job. **After 8, only a new move** |

- **The phase is `tenants.move_phase`,** apart from `state`. Relay and purge act only on tenants they can **see** in an allowed phase. If they can't see one, they do nothing.
- **Any change of `state` while copying cancels the move.** In the pause it gets `409`. In a pod where the tenant is closed or arriving it gets `409` with the pod to use. An always-on trigger enforces this. A legal erasure also cancels a copy.
- **Runs are held in the pause, and until step 8 in the old pod.** They are cancelled there only after step 8, so an undo finds them unharmed. This needs TICK-1490.
- **No automatic undo after step 6,** because it could open both pods. The operator can renew the expiry, so the move can always be finished.
- **An expired copy cancels itself.**
- **The move's own way past the fence** is a second function, `tenant_fence_move`. Only the move roles and `nava_onboard` have `EXECUTE` on it.

### Saving workflow positions (part of D3, built first)

This may ship before the first customer, so it is specified here in full.

| Rule | Detail |
|---|---|
| **Position** | Each time `NextStep` returns a step, it also writes to the run's `workflow_ref` row: the step, its cause, when the wait ends, `definition_version_id` and `signal_taken_seq`. The database sets the time. `position_tracked` marks rows that have this |
| **Definition version** | Today it is only in the start row, which purge deletes after 7 days |
| **Last signal taken** | `signal_taken_seq` is the number of the last signal the run **used or dropped**. A continue-as-new (a long run starting again under the same id) keeps it |
| **Every signal has its own number** | TICK-1345 numbers them from `workflow_ref.signal_seq`, and a start is 0. **New here:** a unique index on `outbox (tenant_id, target_key, target_seq)` for rows that target an interpreter run, so the database refuses a repeated number |
| **Restart** | Signals with a higher number are sent again in the new pod. All others count as sent. The restart row has number minus `epoch`, so it goes first, and the run keeps its workflow id. Only the move role may book one |
| **Purge** | It deletes a sent signal only if it can see that the run has closed or has taken it. `nava_purge` gets the columns and policies for that, and its query plan is checked again |

## When it is built

| Part | When | Estimate |
|---|---|---|
| **Address rule:** the amendment to [ADR-011](ADR-011-inbound-caller-identity.md) | Before its service is built | 1 task |
| **Workflow positions** | Before the first customer, after TICK-1345. Later, the first move may have to wait up to 30 days for runs without a position | 1 task |
| **List of tenant tables** (`db/tenant-tables.yaml`, checked in CI) | Optional now; TICK-38 needs it too | 1 small task |
| **Pods without moves** | When a pod reaches 70% of its tested size, a contract requires separation, or vknavaladi asks | 6–7 tasks |
| **Moves** | With or after pods, once the spikes pass | 12–14 tasks, plus TICK-38 and TICK-1490 |

vknavaladi has been asked when to build pods, and whether 10,000 customers is a target. The answers change the dates, not the design.

## Consequences

- **Every tenant transaction** pays for one more lock and one more read. The time isn't measured; more than 5% on creating a ticket sends D7 back (RFC §6, P5).
- **A tenant being copied** writes 35% more database log per new ticket (measured by the Postgres specialist).
- **Every new tenant table** needs a line in the table list and a change-log trigger.
- **Each pod costs** a database server, a Temporal and six services, even when nearly empty.
- **After restoring a backup,** services stay off until each tenant's `epoch` has been compared with the directory.

## Acceptance tests

RFC §10 has all of them. These guard the conditions:

| Test | Must show |
|---|---|
| CI-6, CI-13, CI-16 | A moved run acts once and keeps its end time, also when its start row was purged. An untaken signal survives purge and the move. A repeated number is refused |
| CI-7, CI-14 | Kill, resume and undo at every step. Closing and undoing at the same moment: exactly one wins |
| CI-12 | Inserts, updates and deletes during the copy: both copies are equal |
| CI-S1 to CI-S5, CI-17 | The job reaches nothing without an open move. A suspended tenant is never active in either pod. One pod can't change another's directory rows. Company logins work after a move |

## Conditions

| From | Condition | Where |
|---|---|---|
| Technical Architect | R1 definition version; R2 last signal; R3 held until step 8 | Positions table; D3 |
| Technical Architect | Purge allow list; check before step 6; added tests | Positions table; step 5; CI-6, CI-7, SP-M2 |
| CTO | Every signal has its own number, enforced by the database | Positions table |
| Postgres | C1 order number and purge access; C2 the move's own function; the fence refuses a new group sync before the pause | Positions table; D3; RFC §5.1 |
| Security | C1 `409` in a closed pod; C2 the new pod creates its own rows, and the directory holds the allowed company logins; C3 expiry; `EXECUTE` grants | D3; RFC §4, §5 |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | The move job can read one tenant's data in two pods for hours, and see the status (ids only) of every workflow in both | Security & Multi-Tenancy Reviewer | It must run unattended |
| R2 | The router sees every tenant's live tokens. It stores and logs none | Security & Multi-Tenancy Reviewer | It gets any other job |
| R3 | Keycloak stays shared: an outage or a leaked admin login reaches all tenants | Solution Architect | A customer requires separate sign-in |
| R4 | A move job that was taken over could write a forged but consistent audit history for the tenant it moves | Security & Multi-Tenancy Reviewer | The chain gets an outside anchor |
| R5 | Overdue timers fire together after a move | Technical Lead | A contract excludes paused time |
| R6 | Until pods are built, a fault affects everyone | vknavaladi | A trigger under "When it is built" |
| R7 | Every pod holds the key for `*.in.<domain>`, so one leaked key can impersonate all webhook addresses | Security & Multi-Tenancy Reviewer | Pods are built |
| R8 | The 5 and 4 minutes are estimates | Solution Architect | SP-M3 or SP-M5 misses |
| R9 | If the job dies between steps 6 and 8, the tenant is down until it resumes. All reviewers accept this: down is safer than open in two pods | Technical Lead | It happens once |
| R10 | Runs that failed in Temporal never close their `workflow_ref` row, so their untaken signals are kept | Technical Lead | Any row open for over 31 days |

## Rejected options

| Option | Why |
|---|---|
| All pods share one Temporal | One outage stops all pods, and one Temporal carries all load |
| One Temporal namespace per tenant | Temporal calls it a poor fit at 10,000 tenants |
| Pause for the whole copy | The pause grows with the tenant's data; vknavaladi decided on minutes |
| Ask each run to save its position in the pause | Too slow for many runs, and a message can be lost (tested) |
| PostgreSQL's logical replication | Its role could read every tenant's changes (I3) |
| Stop writes with an exclusive lock | Requests hang behind it: 12.8 s in a test |
| Keycloak per pod | Customers would have to edit their login settings at each move |

More are in RFC §3.

**Dissent:** none open. Evidence: [reviews and test output](ADR-021/critique/). The design hasn't been run as a whole.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** none. X4 (cost to serve) would rise with each extra pod; that isn't measured or claimed.
2. **Pain points:** avoids CP-SF-06 (one deployment opened data across many customers): pods are upgraded one at a time, with separate databases and passwords. Risks repeating: none.
3. **Measured by:** spikes SP-M3 and SP-M5, and the pod-size load test (all planned).
4. **Parity:** I1 strengthened by separate databases. I2 to I9 unchanged (RFC §9).
