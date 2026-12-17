---
type: rfc
id: RFC-044
title: "Grouping customers into pods, and moving a customer between pods with its running workflows"
status: DRAFT (round 1, for critique)
date: 2026-12-16
author: Solution Architect
issue: TICK-1585
proposes: "ADR-020 (D4, the shard count, alone) and ADR-021 (the rest)"
---

# RFC-044: pods

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. This RFC is checked against ADR-001 §1, I1–I9 (§9).

**What changes:** customers can be grouped into several separate copies of the platform, called pods, and one customer can be moved from one pod to another, including the work that is still running for it.
**Why:** today there is one copy. Nobody has shown how many customers it can carry, and a fault or a very busy customer affects everyone.
**What you'll see when it's done:** first, a production setting that is right before the first customer arrives. Later, an operator picks a customer and a target pod. The customer sees "being moved, try again shortly" for a while, then carries on with every ticket, timer and approval where it was.

**Codes used below:**
- **Tenant** = one customer. **Pod** = one full copy of the platform for a group of tenants; not a Kubernetes pod. **Installation** = all pods plus what they share.
- **Temporal** = the engine that runs workflows. **History shard** (shard) = one of the fixed slices Temporal splits its workflows into; work in one shard takes turns. **Namespace** = Temporal's unit of separation; we have one, `nava`.
- **Interpreter** = our Temporal workflow that runs tenants' workflow definitions, step by step. **Outbox** = the table where a saved change also books the workflow start it causes. **Relay** = the process that turns outbox rows into Temporal starts and signals. **Sealer** = the workflow that chains audit entries so that tampering shows. **Date sweep** = ADR-019's hourly check for due dates; not built yet.
- **Keycloak** = our login server; an **organization** there is one tenant. **RLS** = PostgreSQL row-level security.
- **I1–I9** = ADR-001's invariants, spelled out in §9. **D22, D26, A.2, A.3** = ADR-001's rules for Temporal, sign-in, Temporal access and database roles. **ADR-004** = audit log. **ADR-011** = messages from outside systems. **ADR-012** = AI steps. **ADR-016** = suspending a tenant. **ADR-017** = customers' own customers.
- **TICK-38** = design for deleting and exporting a tenant. **TICK-39** = design for dev, staging and production. **TICK-41** = design for encryption keys. **SP-2** = the timed database test that was running on the same machine today.

## 1. Summary

- **Recommendation: run one pod now (candidate A), and settle today only the two things that can't be changed cheaply later:** the number of history shards (D4) and the shape of the addresses customers store on their side (D6). Accept the pod design now. Build it when a trigger in §3 fires, or sooner if the owner asks.
- **Shards: 512 in production.** D4 stands alone and can become ADR-020 without waiting for anything else here.
- **A pod has its own PostgreSQL, Temporal and services.** Keycloak, the directory and the router are shared.
- **The directory only routes.** Each pod still works out the tenant from its own database, so a wrong or tampered directory causes a refusal, never another tenant's data.
- **A move is stop, save, copy, check, switch, start.** Each running workflow writes its position to the tenant's own rows and ends. The new pod starts it again under the same workflow id.
- **Main trade-off:** the tenant is paused for the whole copy. The pause grows with its data, and its length isn't measured yet.
- **How many tenants fit in a pod is unverified.** The load test in §6 (D5) answers it.
- **The move tool depends on TICK-38.** Nothing can delete a tenant today, so the old copy could not be removed.

## 2. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1 · pod** | Per pod: one PostgreSQL server with `nava`, `temporal` and `temporal_visibility`; one Temporal with its namespace `nava`; `nava-core`, `nava-relay`, `nava-worker`, `nava-purge`, `nava-onboard`, `nava-groupsync`, later `nava-inbound`; its own certificates and database passwords. Shared: Keycloak with its own database, the directory, the router, the mail server, telemetry. Pods never connect to each other. | One fault, or one leaked worker certificate, reaching every tenant. Today that certificate reaches all of them (ADR-001 R8). |
| **D2 · directory** | A small database, `nava_directory`, maps routing keys to pods. Only onboarding and the move tool write it. A router keeps the whole map in memory. Details: §4. | A second source for the tenant (breaks I2). A directory outage stopping the platform. |
| **D3 · move** | An offline move in eight steps, run by a one-shot job. Until the new pod is switched on, every step can be undone. Details: §5. | Lost rows, steps done twice, two pods acting for one tenant. |
| **D4 · shards** | 512 in production. Can be accepted alone. Details: §3.1. | Rebuilding Temporal, with every running workflow, after go-live. |
| **D5 · pod size** | Unverified until the `Design spike` in §6 runs. Plan for 70% of the largest size that passes. | Promising a number nobody measured. |
| **D6 · addresses** | No address that a customer or its IT team stores may name a pod. An address used **without a sign-in token** carries a routing label in its **host name**. Details: §3.2. | Asking customers to edit webhooks and login settings when they are moved. |
| **D7 · write stop** | Every tenant transaction first takes a shared lock for its tenant, then checks the tenant's state. A move takes the same lock exclusively. Details: §5.1. | A request or workflow step that started before the pause saving after the copy. |

## 3. Candidates

| | **A. One pod, permanent choices only** (recommended now) | **B. Several pods, no moves** | **C. Several pods, with moves** | **D. Pods share one Temporal** |
|---|---|---|---|---|
| What it is | Today's platform, with D4 and D6 fixed | A, plus the directory, the router and a pod choice at onboarding. A tenant stays where it was created | B, plus D3 and D7 | Each group of tenants has its own database; Temporal is common |
| **Work before the first production customer** | D4: one task. D6: one amendment to ADR-011, whose service isn't built yet | A, plus about 5–6 tasks and the running cost of a second pod | B, plus about 10–12 tasks, the move spikes and TICK-38's delete | A lookup from tenant to database in every service, plus the same copy tool |
| A busy or broken pod | Affects everyone | Affects its own group | As B, and tenants can be moved away | A Temporal outage stops everyone |
| A tenant that outgrows its pod | Bigger machine | Bigger machine | Move it | Move its data only; workflows stay |
| Verdict | **Now** | **At the first trigger** | **With or straight after B** | **Rejected:** one Temporal carries all load, and one outage stops all pods |

Task counts are my estimates. The Technical Lead owns the real plan.

**Triggers for B and C, whichever comes first:**
- a pod reaches 70% of its tested size;
- a customer's contract requires separation from other customers;
- the owner asks for it.

**Also rejected**

| Option | Why |
|---|---|
| One Temporal namespace per tenant | Workers must poll each one. Temporal's guidance calls it manageable below about 50 tenants and a poor fit at 10,000 [T5]. ADR-001 already rejected it. |
| Temporal's multi-cluster replication to move a tenant | It works on whole namespaces, and our tenants share one. The docs call it experimental [T3]. |
| PostgreSQL logical replication for the copy | Its connection needs the `REPLICATION` attribute, and a subscription needs `pg_create_subscription` [P1]; I3 allows a runtime role neither. The apply side writes as the table owner [P1]. `FORCE` row security limits our owner too, so I expect it to fail; that is inferred, not tested. |
| `pg_dump` per tenant | It needs the same read access as our own tool, but its restore fires our audit triggers and can't book the restarts. |
| Copying workflow histories | I know of no supported way to do it for one tenant. Positions are enough, because finished steps are already saved in the tenant's data. |
| Keycloak per pod | Moving a tenant would mean moving passwords, one-time codes and company-login links, and customers would have to edit their login settings. |

### 3.1 D4: history shards (can be accepted alone)

**Decision: `numHistoryShards: 512` for every production Temporal. Development and CI stay at 4.**

| Number | For | Against |
|---|---|---|
| 4 (today, compose) | Little idle work on a laptop | Nearly all work queues behind 4 slices. Temporal treats very low counts as test setups [T1] |
| **512** | Temporal's published figure for small production clusters [T2]. About one history process is enough: its starting ratio is one per 500 shards [T1] | A ceiling, if one pod must carry everybody |
| 2,048 or 4,096 | More room in one pod. Temporal says even large clusters rarely pass 4,096 [T2] | By the same ratio, about 4 to 8 history processes per pod. Every shard makes database calls even when idle [T4]. Paid in every pod, for load that pods are meant to spread |

**Facts checked in the pinned server source (v1.29.7):**
- **A later change is ignored without an error.** If the configured number differs from the stored one, the server logs a warning and uses the stored one (`temporal/fx.go:802-809`). An installation first started with 4 would stay at 4 after someone "fixed" the file.
- **Replication between two Temporals needs counts that are multiples of each other** (`service/history/replication/poller_manager.go:45-51`). We don't plan to use it; a power of two keeps it possible.

**Rough load check (arithmetic from our own intervals, not a measurement).** With 1,000 tenants all busy, sealing starts 100 workflows a second. At about 10 state changes each (my estimate), that is 1,000 a second: about 2 per shard with 512, and 250 per shard with 4.

**What to build (one task):**
1. `temporal-server/config/production.yaml` with 512, chosen with `--env production`. The repo has no production configuration today.
2. The server's start-up check, beside `checkSecurityConfig` (`temporal-server/cmd/server/check.go`), refuses to start:
   - in any environment except `development` and `compose`, if the number is below 512;
   - in every environment, if the stored number differs from the configured one. The message names both and says that the number can't be changed.
3. Tests: each refusal; a fresh database stores 512; a database created with 4 and configured with 512 is refused (today it starts).
4. Handbook: the Temporal server page and the operations page.

**If the load test later disagrees.** Until the first production customer, the number is free to change, because the database can be created again. So the test should run before then. If it can't, 512 stands. After go-live, a different number means a new pod and moving tenants into it, which candidate C makes possible.

### 3.2 D6: addresses that outlive a move

Customers store some of our addresses on their side. Changing one later means asking each customer's IT team.

| Address | Today or designed | Rule |
|---|---|---|
| Console, API, widget | One address | Keep. The sign-in token says where to route |
| Login address (the token's `iss`) | One realm, one address | Keep one per installation, never with a pod name |
| Outside users' portal (ADR-017, not built) | One host name per tenant | Already fits |
| **Webhooks and callbacks (ADR-011, not built)** | One shared host, then `/in/v1/{endpoint_id}` | **Must change before the first customer registers one.** That service ends TLS itself behind a pass-through, so a router can see only the host name, not the path. Use `{label}.in.<domain>`, where `label` is a random value per tenant, kept in the directory |
| AI agents calling back (ADR-012, not built) | Opaque token | Use a labelled host too |
| **Our outgoing IP addresses** | Customers may allow-list them | Publish one list that covers every pod, including a reserve |

The label is not a credential. ADR-011's checks don't change: the endpoint's own credential still proves the caller, and the tenant still comes from the platform's binding.

## 4. D2: finding the pod

```mermaid
flowchart LR
  U["Browser, app or webhook"] --> R["Router<br/>map in memory"]
  DIR[("nava_directory")] -. "changes" .-> R
  R -->|"tenant is in pod 1"| P1["Pod 1<br/>checks the token and finds the tenant itself"]
  R -->|"tenant is in pod 2"| P2["Pod 2<br/>checks the token and finds the tenant itself"]
  K["Keycloak, shared"] --- P1
  K --- P2
```

**Tables in `nava_directory`**

| Table | Columns | Notes |
|---|---|---|
| `pod` | `id`, `address`, `release`, `state` (`open`, `full`, `closed`) | Onboarding places new tenants only in an `open` pod |
| `tenant_pod` | `tenant_id` primary key, `pod_id`, `epoch` | `epoch` goes up by 1 with each move. An update must name the current value, or it changes nothing |
| `route` | (`kind`, `key`) primary key, `tenant_id` | `kind`: `org` (issuer and organization id), `host` (portal or webhook label), `domain` (email domain) |
| `tenant_move` | `id`, `tenant_id`, `from_pod`, `to_pod`, `step`, times, operator | At most one open move per tenant. The job resumes from `step` |

It holds names, domains and ids, no ticket data. Every change is logged with its operator.

**How the router uses it**
- It reads the issuer and organization from the token **without checking the signature**, and uses them only to choose a pod. It adds no tenant header, and pods ignore any that arrives.
- The pod checks the token and finds the tenant in its own `tenant_identity_binding`, exactly as today. **So I2 holds:** a forged token can pick a pod, but that pod refuses it.
- A pod that isn't the tenant's active home answers `421 tenant_not_here`, but only after the token passes every other check. The router reloads that one entry and tries once more. A 421 is sent before anything is saved, so the retry is safe.

| What fails | Effect |
|---|---|
| Directory down | Routing continues from memory, and from a saved copy after a restart. Onboarding and moves stop |
| Router down | Nobody reaches any pod. Run at least two; a router holds no other state |
| Map out of date | One extra hop through `421` |
| Map wrong or tampered with | The tenant is refused until it is fixed. No data crosses |
| Keycloak down | No new sign-ins anywhere. Existing tokens last 5 minutes at most |

**Unique across pods.** Email domains and organizations are unique per database today. With two pods, two databases could each accept the same domain. Onboarding therefore reserves the `route` rows first, with the tenant id, and then writes to the pod. Tenant ids come from the operator and the request key (`internal/onboard/onboard.go:180`), so a retry sent to another pod would create the same tenant twice; the reservation refuses it.

**Console files** are served from the pod on the oldest release. The API only adds within a major version, so an older page works with a newer pod, but not the reverse.

## 5. D3: moving one tenant

`nava-move` is a one-shot job that an operator starts. It is the only thing that connects to two pods, it holds those passwords only while it runs, and every step can be repeated after a crash.

```mermaid
sequenceDiagram
  participant M as nava-move
  participant A as Old pod
  participant D as Directory
  participant B as New pod
  M->>A: 1. Check that the move can start
  M->>A: 2. Stop writes, state becomes moving
  M->>A: 3. Ask each running workflow to save its position and end
  M->>B: 4. Copy rows and book restarts, state is importing
  M->>B: 5. Check counts, digests and audit chain
  M->>A: 6. State becomes moved
  M->>D: 7. Point the tenant to the new pod
  M->>B: 8. State becomes active, booked work starts
```

| Step | Done when | Undo |
|---|---|---|
| **1 · check** | Both pods have the same release, migration version and PostgreSQL major version. The host-app registry entries the tenant uses exist in the new pod. The new pod holds no row of this tenant. No index or schema job runs for it. No AI agent run is open (§5.2). The tenant is `active`. Upgrades of both pods are blocked until the move ends | Nothing to undo |
| **2 · stop** | The exclusive lock was held once, so every earlier transaction has ended. One relay lease (30 s by default) has passed, so no dispatch is in flight. Step 1's job and agent checks are repeated | State back to `active` |
| **3 · save positions** | Each open run has a checkpoint row, or Temporal says it had already ended. Otherwise the job stops after 10 minutes and undoes | Restart the saved runs in the old pod, and book its sealer and sweep again |
| **4 · copy** | Every table in the copy list is written, in key order, in batches that can be repeated. Restart rows are booked but not sent: the relay skips `importing` tenants | Delete the `importing` rows in the new pod, then as step 3 |
| **5 · verify** | §5.4 passes | As step 4 |
| **6 · close the old pod** | `moving → moved` is committed | `moved → moving`, only while the new pod is still `importing`, then as step 4 |
| **7 · switch** | `tenant_pod` names the new pod, with `epoch` + 1 | Switch back with a further `epoch` + 1, then as step 6 |
| **8 · start** | `importing → active`, one update | **None. From here, going back is a new move** |

**No double running.** The old pod is closed (6) before the new one opens (8), and each pod reads that state from its own database. If the job dies between 6 and 8, the tenant is down, but never running twice. An alert fires when a move has been open for over an hour.

**The customer sees** `503 tenant_moving` with `Retry-After`, and the console shows a notice. The other tenants in both pods carry on.

### 5.1 D7: stopping writes for good

ADR-016 says that a suspension can't stop work already running, and leaves that gap to later designs. A move must close it.

- **One place:** tenant transactions start in `internal/tenancy` (`beginSQL`). That statement gains one call, `tenant_fence(tenant)`, in the same message, so no extra round trip. The function takes a shared advisory lock that lasts until the transaction ends, then reads `tenants.state`, and raises an error unless the state allows work.
- **Why lock first, then read:** a plain state check can pass just before the pause and save just after the copy. With the lock, the move waits for such a transaction to end, and any later one sees the new state. This needs the `READ COMMITTED` level. No non-test code uses a higher one; a lint rule and a check inside the function keep it so.
- **Who may pass while `moving`:** only the checkpoint activity and the move job, through a separately named function that lint limits to them.

**Four paths write tenant tables without that helper** (found by reading the code):

| Path | Handling |
|---|---|
| Relay (`outbox`) | Skips tenants that aren't `active`, except the "save your position" signals, which it sends outside the normal per-target order |
| Purge | Skips tenants that aren't `active` |
| Number allocator (`internal/tenancy/alloc.go:64`) | Runs only inside a create whose own transaction already holds the lock, so the move waits for it. A test proves it |
| Migrator | Upgrades are blocked during a move |

The relay and purge see the state through one new policy each, which shows `id` and `state` of non-active tenants only.

**Cost:** one lock and one primary-key read per transaction. Unmeasured; scored in §6.

### 5.2 Every kind of running work

| Work | In the old pod | In the new pod |
|---|---|---|
| **Interpreter, between steps** | **Hold:** its next step is refused by the fence. It waits, gets the signal, saves and ends | **Restart** at the saved step. If that step had already been saved, its key `wf:<workflow id>:<step>` is found and nothing is written twice |
| **Interpreter, waiting for a signal or timer** | Saves the step, its cause, applied signals, undelivered signals, and the **date and time** the wait ends | **Restart** the wait with only what is left. If the time passed during the move, it fires at once |
| **Start or signal not yet sent** | Stays in the outbox | Copied, and sent from there |
| **Signal sent just before the pause** | Saved as applied or undelivered | A second delivery is dropped by its outbox id, as today |
| **Audit sealing** | Refused by the fence, so its chain of bookings may be cut | **Restart:** step 4 books a new run and makes it the only valid one in `audit_chain_head`, as a reseed does today. Unsealed entries are sealed there |
| **Date sweep** (ADR-019) | The same | **Restart,** the same way in `date_sweep_head`. It covers every day since `swept_through`, so nothing is missed |
| **Index and schema jobs** | **Let finish.** The move doesn't start while one runs | None are running |
| **AI agent step and its child workflow** (ADR-012) | **Let finish.** A run can last 30 days, so the operator may also cancel it | See question 3 in §8 |
| **Finished workflows** | Temporal removes them after 7 days (`temporal-server/cmd/server/bootstrap.go:34`) | Not copied. The audit log is |

### 5.3 Restarting under the same id

- **Saving.** The job books a `nava.move` signal for each open run. The interpreter checks for it wherever it waits, writes a `workflow_checkpoint` row through an activity, and ends. The row holds ids and times only.
- **Restarting (keeps I6).** Step 4 books one outbox row per checkpoint, of a new kind, `nava.interpreter.resume`, with the **original** `target_key`. The relay already builds the workflow id from `target_key`, so the id stays the same. The row sorts before any waiting signal for the same run. The relay needs a new branch for this kind, because today it treats any row whose `target_key` isn't its own id as a signal.
- **Moving back.** Normal starts use `REJECT_DUPLICATE`, which refuses an id that the old pod still remembers (7 days). Resume rows alone use `ALLOW_DUPLICATE`.
- **Exactly once (I7).** With `ALLOW_DUPLICATE`, a row delivered twice could start a run twice. So the first activity claims the checkpoint by writing its run id there. A run that finds another id there ends without doing anything.
- **The same path undoes a move:** the old pod restarts from the same checkpoints.
- **Versions:** the new run starts with an empty history, so an old history never meets new code. The interpreter change itself must still pass the replay test on recorded histories.

### 5.4 Copying rows (I1, I3)

| Part | Design |
|---|---|
| **Reading** | New role `nava_tenant_export`: `SELECT` only, where `tenant_id` is the transaction's tenant **and** that tenant is `moving` |
| **Writing** | New role `nava_tenant_import`: `INSERT`, and `DELETE` for undo, where `tenant_id` is the transaction's tenant **and** that tenant is `importing`. `nava_onboard` creates the `tenants` row, with its operator audit entry |
| **Neither role** | has `BYPASSRLS`, owns anything, belongs to a role, or is used by a service |
| **Triggers** | Ours would reject copied rows: an audited row needs an audit entry from the same transaction, and nobody may insert a sealed entry. The import session sets `session_replication_role = replica`, through a parameter grant to this role only. That turns off triggers **and foreign-key checks** [P4], not row security. **Verify by spike (SP-M1)** |
| **Method** | `INSERT` in batches. `COPY FROM` doesn't work on tables with row security [P3] |
| **Table list** | One manifest, `db/tenant-tables.yaml`: every tenant table is `copy`, `rebuild` or `skip`, with a reason. CI fails on a table that isn't listed. TICK-38 uses the same file for export and deletion |

**Checks before the switch**
1. Per table: the same row count and the same digest over all rows in key order. The rows and columns that book restarts are compared separately.
2. Every foreign key re-checked with a query, because the import skipped them.
3. The audit chain verified from its first entry, and its last `seq` and hash equal to the old pod's.
4. One restart row for each run stopped in step 3.

**Audit details.** Copied entries keep their original transaction number (`txid`), which means nothing in the new database. That is safe: the commit check also requires `occurred_at = now()`, so an old entry can't satisfy it, and `txid` isn't part of the hash.

**What doesn't survive:** page cursors (signed with each pod's own key, so a list starts again) and outside users' sessions (they sign in again). A future column encrypted with a pod's own key must say how it moves; that is input for TICK-41.

### 5.5 Different releases, restores, shared work

- **Releases:** pods are upgraded one at a time, which also limits a bad release to one group. A move needs equal releases.
- **Restoring a backup** of the old pod from before a move would bring the tenant back as `active` there: **double running.** So after any restore, relay, workers and API stay off until a check has compared every tenant's `epoch` with the directory and closed those that left. Each pod stores the `epoch` in its `tenants` row for this.
- **Mail:** the mail server's limit applies to all pods together. Each pod gets a fixed share in its configuration, and the shares add up to the limit. No pod needs to ask another.
- **The old copy** stays, closed, for 7 days (proposed). Then TICK-38's delete removes it. Moving back needs that delete first.

## 6. D5: the load test (`Design spike`)

**Question:** how many tenants fit in one pod, and does the design hold at that size? **Status: not run. Any tenants-per-pod figure is unverified.** It is a `Design spike` because a fail changes the design. No CPU slot is requested yet; that comes once the harness is ready.

| Part | Specification |
|---|---|
| **Harness** | `bench/pod-capacity/`: the real stack (PostgreSQL 16.10, our Temporal build, PgBouncer, relay, worker, core), no mocks. Every cell starts from a fresh Temporal database. The branch carries a prototype of the fence |
| **Sizes** | 500, 1,000 and 2,000 tenants; 5,000 only if 2,000 passes |
| **Data** | 2 million records, the largest tenant with 400,000; 4 million audit entries; 50,000 workflows waiting |
| **Normal load** | 10% of tenants busy (one save every 5 s each), 90% idle. Expected sealing starts per second: 6.5 at 500 tenants, 13 at 1,000, 26 at 2,000 |
| **Stress, at the largest size that passes** | Every tenant busy at once; 1,000 timers due in the same minute; worker stopped for 10 minutes, then started |
| **Shards** | 512 in every cell. One extra cell with 2,048 at the largest size |
| **Runs** | Three repeats of 15 minutes per cell, so about three cycles of the 5-minute idle interval. About 4 hours, plus setup |

| # | Pass if | If it fails, this changes |
|---|---|---|
| P1 | No idle tenant's oldest unsealed entry is older than 330 s, and no busy tenant's is older than 60 s | **Sealing design (ADR-004):** stop sealing idle tenants and restart on the next save, or lengthen the idle interval |
| P2 | Due outbox rows wait 10 s or less (p99) | **Relay design:** split tenants between several relays. Today each poll walks every tenant with pending rows |
| P3 | Temporal start p95 ≤ 150 ms and shard-lock p95 ≤ 5 ms, from Temporal's own targets [T2] | **D4**, if the 2,048 cell passes where 512 fails. Otherwise D1: Temporal's database moves to its own server |
| P4 | Create and list p95 rise by 25% or less against the same load without background work | **D1:** separate database servers for `nava` and Temporal |
| P5 | The fence (§5.1) adds 5% or less to create p95 | **D7:** lock only in transactions that write |
| P6 | After each stress case, P1 and P2 hold again within 10 minutes | **D5** and the relay: spread overdue timers |
| P7 | Database connections stay within the budget in `docs/budgets.md`, and CPU averages 60% or less | **D5:** a smaller pod |

**Reading the result.** The pod size is 70% of the largest size that passes P1–P7 on that machine. A laptop result isn't the production number: run the same harness once on the production machine type.

**Spikes for the move (before building C)**

| # | Question | If the answer is bad |
|---|---|---|
| SP-M1 | On 16.10, can a role without superuser be granted `session_replication_role`, and does row security still apply then? | Each guard trigger gets an exception for the import role while the tenant is `importing` |
| SP-M2 | Does a run stopped at each kind of wait restart correctly under the real worker guard, also when moved there and back? | D3's restart design changes |
| SP-M3 | How many rows per second does the copy reach? (needs a slot) | Copy sealed audit entries before the pause (question 2 in §8) |
| SP-M4 | Does Keycloak hold 10,000 organizations, with group sync reading each of them? | D1: one Keycloak per group of pods |

## 7. Cost and timing options for the owner

In plain words, for the CTO to take to vknavaladi after the critique. I have no hosting prices, so amounts are in machines and tasks. Task counts are estimates.

**Choice 1: when do we build pods?**

| Option | What you get | What it costs | Risk |
|---|---|---|---|
| **1. Later, when a trigger fires (recommended)** | Launch on one copy, with the two permanent settings right | About two small pieces of work now, nothing extra to run | Until then, a fault affects every customer. If growth is sudden, the pod work becomes urgent |
| **2. Groups at launch, moves later** | A fault in one group's copy affects only that group | About 5–6 more tasks before launch, and a second full copy running from day one | A customer in the wrong group can't be moved yet |
| **3. Everything before launch** | Groups and moves from day one | About 15–18 more tasks, plus the customer-deletion feature, before launch; and a second copy | The latest launch, with a tool nobody needs until the first move |

**Choice 2: how long may a customer be offline during a move?**

| Option | Meaning | Cost |
|---|---|---|
| **An hour or so, at night (recommended first)** | Everything is copied while the customer is paused | What this design describes. Whether a large customer fits in an hour isn't measured |
| **Minutes** | Most data is copied while they work, and only the rest during the pause | More to build, and harder to check. Can be added later |

Example of the arithmetic only: at 10,000 rows a second, 10 million rows take about 17 minutes.

**Choice 3: how many copies do we want to pay for?** Each copy needs one database server (two with a standby), one Temporal and six services, even when nearly empty. Many small copies cost more than a few full ones, but a fault then affects fewer customers. The shared router, directory and login server come once.

**Choice 4: what size are we planning for?** 10,000 customers was raised as a possible size. Is it a target, and by when? That decides how urgent choice 1 is.

## 8. Risks and open questions

| # | Risk | Mitigation | Owner | Revisit when |
|---|---|---|---|---|
| R1 | `nava-move` holds access to two pods | One-shot and operator-run; its copy roles reach only tenants being moved | Security & Multi-Tenancy Reviewer | It needs to run unattended |
| R2 | The router sees every tenant's tokens | It stores and logs none; tokens last 5 minutes at most | Security & Multi-Tenancy Reviewer | It gains any other job |
| R3 | Keycloak stays shared: an outage, or one pod's leaked admin credential, reaches all tenants' accounts | Not solved by pods | Solution Architect | A customer requires separate sign-in; then a separate installation |
| R4 | The import role can write a forged audit history for the tenant being imported | Step 5 compares it with the old pod | Security & Multi-Tenancy Reviewer | SP-M1's result |
| R5 | Overdue timers fire together after a move | Same as ADR-016 R4 | Technical Lead | A contract excludes paused time |
| R6 | With one pod, a fault affects everyone until B is built | Choice 1 | vknavaladi | A trigger in §3 |

**Questions**
1. **Technical Architect:** is there any wait in the interpreter where the save signal could be missed or break replay? My reading of `workflow.go` is that the timer step must also listen for the signal, which adds no new Temporal command.
2. **Postgres & Data Modeling Specialist:** is the fence sound as written, including the batched start in `internal/tenancy/firstbatch.go`? And could sealed audit entries be copied before the pause, since only erasure changes them?
3. **Technical Architect:** can ADR-012's `nava.agent` restart from its `agent_run` and `agent_turn` rows? If so, its stories should say so before they are built, and moves needn't wait for agents.
4. **Security & Multi-Tenancy Reviewer:** are the two roles, the parameter grant and the new `tenants` policies acceptable? Is 7 days right for the closed copy?
5. **vknavaladi, through the CTO:** choices 1 to 4.

**What belongs where**

| Topic | Here | TICK-39 (environments) | TICK-38 (data lifecycle) |
|---|---|---|---|
| Pods inside production | Yes | | |
| Dev, staging and production; which data each may hold | | Yes. Staging needs two pods, to rehearse moves | |
| Copying a tenant between pods | Yes | | |
| Deleting a tenant, retention, export to the customer | | | Yes. **Needed before C** |
| `db/tenant-tables.yaml` | Uses it | | Uses it. Whoever builds first creates it |

**ADR-019 is not held up:** its tables all carry `tenant_id`, and its sweep restarts from its own row.

## 9. Invariants and earlier decisions

| Invariant | Effect |
|---|---|
| **I1** tenants kept apart in the database | Holds. Pods add a second wall. Both new roles work under row security |
| **I2** the tenant comes only from a platform-verified source | Holds. The directory routes; the pod decides (§4) |
| **I3** least-privilege roles | Holds if SP-M1 passes. **New:** two roles, one parameter grant and the `tenants` policies, all in the grants manifest and the catalogue check |
| **I4, I5** one write path, one access check | Unchanged. The copy isn't a business write; it carries rows with their versions |
| **I6** workflows start only from the outbox | Holds (§5.3) |
| **I7** nothing happens twice | Holds: closed before opened, step keys, checkpoint claim |
| **I8** contracts are the boundary | Unchanged. No per-tenant change to the database structure |
| **I9** cascades are bounded | Holds. The checkpoint carries the cause, so counting continues |

| Earlier decision | Change, if accepted |
|---|---|
| ADR-001 D22, A.2 | One namespace per **pod**, not per installation. New outbox kind with `ALLOW_DUPLICATE` |
| ADR-001 A.3 | The roles and policies above |
| ADR-004 R10; ADR-004-A1 A1-9 | The import role may insert sealed entries. The export role may read `diff` and `diff_salt`, for a `moving` tenant only |
| ADR-011 D1, D3 | Labelled host names (D6) |
| ADR-016 D3 | New states `moving`, `moved`, `importing`, and their allowed changes |

## 10. Acceptance tests

| # | Test | Catches |
|---|---|---|
| CI-1 | D4's refusals, against a real database | A shard count that silently stays wrong |
| CI-2 | A forged token, and a wrong directory entry, reach the wrong pod: refused, nothing read or written | The directory becoming a tenant source |
| CI-3 | Directory stopped: existing tenants work, also after a router restart | A new single point of failure |
| CI-4 | Two tenants in the old pod and one in the new. Move one. No row of the others is copied, changed or readable by either role | Tenant leakage |
| CI-5 | A save, a number allocation and a workflow step, each paused just before commit while a move starts: they finish before the copy or are refused | Late writes |
| CI-6 | A run at each row of §5.2, moved there and back: each step acts once, and waits keep their original end time | Lost or doubled work |
| CI-7 | Kill the job at each of the eight steps, then resume; and undo from each of steps 2–7 | A stuck or doubled tenant |
| CI-8 | After a move, the old pod's relay, sealer, sweep, purge and API do nothing for the tenant | Double running |
| CI-9 | The audit export verifies across the move; one changed byte fails step 5 | A broken chain |
| CI-10 | Restore the old pod's earlier backup: the tenant stays closed | Double running after a restore |
| CI-11 | A new tenant table missing from the manifest fails CI | Data left behind |

**API test scenarios**

| Operation | Scenarios |
|---|---|
| Any tenant route | 503 `tenant_moving` with `Retry-After` during a move; 421 `tenant_not_here` in the wrong pod; both write nothing |
| `POST /api/v1/operator/tenants/{tenant}/moves` | 202 starts one; the same `Idempotency-Key` again starts no second; 400 bad body; 401; 403 tenant token; 404 unknown tenant; 409 a move is open, or a check of step 1 fails; 422 unknown or closed pod, or the pod it is already in. Every refusal writes nothing |
| `GET …/moves/{id}` | 200 with the step; 401; 403; 404, also for another tenant's move |
| `POST …/moves/{id}:cancel` | 202 up to step 7; 409 after; a repeat is harmless; 401; 403; 404 |

The operator routes are part of C. The service only records the request; `nava-move` does the work.

## 11. Evidence

**Checked by reading** this repo at `0cc197698` and the pinned server source: the file references above.
**Not checked:** anything marked unverified, inferred, estimate or spike. I ran no test, so as not to disturb SP-2.

**Documentation, read 2026-12-16**
- [T1] [Temporal server: history shards](https://docs.temporal.io/temporal-service/temporal-server): the count can't be changed; one shard suits only testing; start at one history process per 500 shards.
- [T2] [Scaling Temporal: the basics](https://temporal.io/blog/scaling-temporal-the-basics) (2023): 512 for small production clusters, rarely above 4,096; start-latency and shard-lock targets.
- [T3] [Multi-cluster replication](https://docs.temporal.io/self-hosted-guide/multi-cluster-replication).
- [T4] [Production checklist](https://docs.temporal.io/self-hosted-guide/production-checklist): more shards mean more database calls when idle.
- [T5] [Multi-tenant patterns](https://docs.temporal.io/production-deployment/multi-tenant-patterns).
- [P1] [PostgreSQL 16: logical replication security](https://www.postgresql.org/docs/16/logical-replication-security.html).
- [P3] [PostgreSQL 16: COPY](https://www.postgresql.org/docs/16/sql-copy.html).
- [P4] [PostgreSQL 16: `session_replication_role`](https://www.postgresql.org/docs/16/runtime-config-client.html). That it can be granted is inferred from the general rule for parameters in [GRANT](https://www.postgresql.org/docs/16/sql-grant.html).
