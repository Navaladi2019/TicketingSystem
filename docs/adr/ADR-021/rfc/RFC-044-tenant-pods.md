---
type: rfc
id: RFC-044
title: "Grouping customers into pods, and moving a customer between pods with its running workflows"
status: CLOSED (revision 2: the re-check conditions and the CTO's rulings are folded in; decided in ADR-021)
date: 2026-12-16
author: Solution Architect
issue: TICK-1585
proposes: "ADR-020 (D4, the shard count, alone) and ADR-021 (the rest)"
---

# RFC-044: pods

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. This RFC is checked against ADR-001 §1, I1–I9 (§9).

**What changes:** customers can be grouped into several separate copies of the platform, called pods, and one customer can be moved from one pod to another, including the work that is still running for it.
**Why:** today there is one copy. Nobody has shown how many customers it can carry, and a fault or a very busy customer affects everyone.
**What you'll see when it's done:** first, a few settings that are right before the first customer arrives. Later, an operator picks a customer and a target pod. The customer keeps working while its data is copied, sees "being moved, try again shortly" for a few minutes, then carries on with every ticket, timer and approval where it was.

**Codes used below:**
- **Tenant** = one customer. **Pod** = one full copy of the platform for a group of tenants; not a Kubernetes pod. **Installation** = all pods plus what they share.
- **Temporal** = the engine that runs workflows. **History shard** (shard) = one of the fixed slices Temporal splits its workflows into. **Namespace** = Temporal's unit of separation; we have one, `nava`. **Continue-as-new** = a long run ending itself and starting again under the same id.
- **Interpreter** = our Temporal workflow that runs tenants' workflow definitions, step by step. **`NextStep`** = its activity that decides the next step. **`workflow_ref`** = the table with one row per started workflow. **Worker guard** = our check that lets only ids, not data, through Temporal.
- **Outbox** = the table where a saved change also books the workflow start it causes. **Relay** = the process that turns outbox rows into Temporal starts and signals. **Sealer** = the workflow that chains audit entries so that tampering shows. **Date sweep** = ADR-019's hourly check for due dates; not built yet. **Purge** = the process that deletes expired rows. **Group sync** = the process that copies group members from Keycloak.
- **Fence** = the new check at the start of every tenant transaction (§5.1). **Phase** = how far a tenant's move is (§5). **Digest** = one value computed over many rows, to compare two copies.
- **Keycloak** = our login server; an **organization** there is one tenant. **RLS** = PostgreSQL row-level security. **WAL** = PostgreSQL's log of changes.
- **I1–I9** = ADR-001's invariants, spelled out in §9. **D22, D28, A.2, A.3** in ADR-001 = its rules for Temporal, for getting changes out of the database, for Temporal access and for database roles. **ADR-004** = audit log. **ADR-011** = messages from outside systems. **ADR-012** = AI steps. **ADR-016** = suspending a tenant. **ADR-017** = customers' own customers. **ADR-018** = cancelling a failed setup.
- **TICK-38** = design for deleting and exporting a tenant. **TICK-39** = design for dev, staging and production. **TICK-41** = design for encryption keys. **TICK-1490** = building ADR-016's hold for workflows of a suspended tenant.
- **B0, TA-…, P…, S…, N…** = review items, answered in "Response — round 1" and "Re-check — conditions". **SP-…** = spikes (§6).

## 1. Summary

- **Recommendation: run one pod now (candidate A), and settle today only what is much harder later:** the number of history shards (D4), the shape of the addresses customers store (D6), and a saved position for every running workflow (part of D3). Accept the pod design now. Build it when a trigger in §3 fires, or sooner if the owner asks.
- **Shards: 512 in production.** This is ADR-020, on its own.
- **A pod has its own PostgreSQL, Temporal and services.** Keycloak, the directory and the router are shared.
- **The directory only routes.** Each pod still works out the tenant from its own database, and the directory can't send traffic to an address outside our pods.
- **A move copies while the customer works, then pauses it for minutes.** Changes made during the copy, deletes included, are logged in the same transaction and copied after it. All full checks run before the pause.
- **The pause has a limit of 5 minutes and undoes itself.** If the checks haven't passed after 4 minutes, the customer is switched back on in the old pod. **Both numbers are unverified** until SP-M3 and SP-M5 run.
- **Running workflows aren't stopped for a move.** Their position is always in the database, so it travels with the copy, and the new pod restarts them from there.
- **Main trade-offs:** a customer that is being moved writes 35% more WAL per ticket, and every tenant transaction pays for one more lock and one more read, moving or not. The time both take isn't measured.
- **How many tenants fit in a pod is unverified** until the load test (D5) runs.
- **Moves depend on TICK-38** (nothing can delete the old copy today) **and TICK-1490.** Saving positions depends on TICK-1345, the signal numbering that ADR-012 D11 already decided.

## 2. Decisions

| # | Decision | What it prevents |
|---|---|---|
| **D1 · pod** | Per pod: one PostgreSQL server with `nava`, `temporal` and `temporal_visibility`; one Temporal with its namespace `nava`; `nava-core`, `nava-relay`, `nava-worker`, `nava-purge`, `nava-onboard`, `nava-groupsync`, later `nava-inbound`; its own certificates and database passwords. Shared: Keycloak with its own database, the directory, the router, the mail server, telemetry. Pods never connect to each other. | One fault, or one leaked worker certificate, reaching every tenant. Today that certificate reaches all of them (ADR-001 R8). |
| **D2 · directory** | A small database, `nava_directory`, maps routing keys to pod **ids**. Pod addresses are in the router's deployed configuration. Each pod may only reserve keys for itself. Details: §4. | A second source for the tenant (breaks I2). One broken-into pod redirecting other pods' customers. A directory outage stopping the platform. |
| **D3 · move** | Copy live, then a pause of at most 5 minutes (unverified), run by a one-shot job. Until the new pod is switched on, every step can be undone, and a pause undoes itself. Positions of running workflows are always in `workflow_ref`. Details: §5. | Lost rows, steps done twice, two pods acting for one tenant, a long outage. |
| **D4 · shards** | 512 in production. See ADR-020. | Rebuilding Temporal, with every running workflow, after go-live. |
| **D5 · pod size** | Unverified until the `Design spike` in §6 runs. Plan for 70% of the largest size that passes. | Promising a number nobody measured. |
| **D6 · addresses** | No address that a customer or its IT team stores may name a pod. An address used **without a sign-in token** carries a routing label in its **host name**, and so does an inbound mailbox. Details: §3.2. | Asking customers to edit webhooks, mail forwarding and login settings when they are moved. |
| **D7 · write stop** | Every tenant transaction takes a shared lock for its tenant, then reads the tenant's phase. A move commits the new phase and waits only for the transactions that already hold the lock. Nothing ever takes the lock exclusively. Details: §5.1. | A late save after the copy. Requests hanging behind the move. |

## 3. Candidates

| | **A. One pod, early choices only** (recommended now) | **B. Several pods, no moves** | **C. Several pods, with moves** | **D. Pods share one Temporal** |
|---|---|---|---|---|
| What it is | Today's platform with the items below | A, plus the directory, the router and a pod choice at onboarding. A tenant stays where it was created | B, plus the rest of D3 and D7 | Each group of tenants has its own database; Temporal is common |
| **Work** | 4 small tasks, and 1 optional | About 6–7 more tasks, and the running cost of a second pod | About 12–14 more tasks on top of B, the move spikes, TICK-38's delete and TICK-1490 | A lookup from tenant to database in every service, plus the same copy tool |
| A busy or broken pod | Affects everyone | Affects its own group | As B, and tenants can be moved away | A Temporal outage stops everyone |
| A tenant that outgrows its pod | Bigger machine | Bigger machine | Move it | Move its data only; workflows stay |
| Verdict | **Now** | **At the first trigger** | **With or straight after B** | **Rejected:** one Temporal carries all load, and one outage stops all pods |

Task counts are my estimates. C grew by about 2 since the draft, because copying a working customer needs the change log and more checks. The Technical Lead owns the real plan.

**What candidate A contains, and why now**

| Item | Work now | The same thing after the first customer |
|---|---|---|
| **512 shards** (ADR-020) | 1 task | A new Temporal, and moving every tenant to it |
| **Address rule** (D6) | 1 amendment to ADR-011, whose service isn't built yet | Each customer edits its webhooks and mail forwarding |
| **Workflow position in `workflow_ref`** (§5.3) | 1 task: new columns, `NextStep` fills them, purge keeps untaken signals. No old runs to handle. **It needs TICK-1345 first** (each signal to a run gets its own number), 1 more task, already planned for the AI steps (story S36), so it is done earlier rather than added | The same task, then a wait of up to 30 days before the first move, because runs already waiting have no position. That hurts if a move is urgent |
| **Table list** `db/tenant-tables.yaml` (§5.4), optional | 1 small task: a file and a CI check | The same work for more tables. TICK-38 needs it too |

**Not worth adding early:** the fence and the change-log triggers. They sit on every save, their cost in time isn't measured, and adding them later needs no change to existing data.

**Conditions to write into designs that aren't built yet, at no extra cost:** AI steps (§5.2) and inbound mail (§3.2).

**Triggers for B and C, whichever comes first:**
- a pod reaches 70% of its tested size;
- a customer's contract requires separation from other customers;
- the owner asks for it.

**Also rejected**

| Option | Why |
|---|---|
| One Temporal namespace per tenant | Workers must poll each one. Temporal's guidance calls it manageable below about 50 tenants and a poor fit at 10,000 [T5]. ADR-001 already rejected it. |
| Temporal's multi-cluster replication to move a tenant | It works on whole namespaces, and our tenants share one. The docs call it experimental [T3]. |
| PostgreSQL logical decoding or replication for the copy | Its role needs `REPLICATION` [P1] and could read every tenant's changes. That breaks I3 and D28. |
| Finding changes by `updated_at` | Misses deletes, and many tables don't have it. |
| Finding changes in the audit log | Doesn't cover tables that aren't audited. |
| Pausing the customer for the whole copy (this RFC's draft) | The pause grows with the customer's data. The owner decided on minutes. |
| Asking each running workflow to save its position during the pause (draft) | One signal per run, and the relay sends 2 rows per tenant per poll. At an assumed 20 ms per poll, 50,000 runs take over 8 minutes. A signal could also be lost at a continue-as-new (tested by the Technical Architect). |
| `pg_dump` per tenant | It needs the same read access as our own tool, but its restore fires our audit triggers and can't book the restarts. |
| Copying workflow histories | I know of no supported way to do it for one tenant. Positions are enough, because finished steps are already saved in the tenant's data. |
| Keycloak per pod | Moving a tenant would mean moving passwords, one-time codes and company-login links, and customers would have to edit their login settings. |

### 3.1 D4: history shards

Moved to **ADR-020**, with the Technical Architect's four points. In short: 512 for every production Temporal, compose stays at 4, and our server refuses to start on fewer than 512 in production, on a number that differs from the stored one, or without a named environment.

### 3.2 D6: addresses that outlive a move

Customers store some of our addresses on their side. Changing one later means asking each customer's IT team.

| Address | Today or designed | Rule |
|---|---|---|
| Console, API, widget | One address | Keep. The sign-in token says where to route |
| Login address (the token's `iss`) | One realm, one address | Keep one per installation, never with a pod name |
| Outside users' portal (ADR-017, not built) | One host name per tenant | Already fits |
| **Webhooks and callbacks (ADR-011, not built)** | One shared host, then `/in/v1/{endpoint_id}` | **Must change before the first customer registers one.** That service ends TLS itself behind a pass-through, so a router can see only the host name. Use `{label}.in.<domain>`, where `label` is a random value per tenant, kept in the directory |
| **Inbound mail (ADR-011 D11, not built)** | `{mailbox}@<one shared domain>`, unique per database | **Must change before the first customer forwards mail.** Two pods could both own `support`. Use `{mailbox}@{label}.in.<domain>` with the same label |
| AI agents calling back (ADR-012, not built) | Opaque token | Use a labelled host too |
| **Our outgoing IP addresses** | Customers may allow-list them | Publish one list that covers every pod, including a reserve |

**Rules for the ADR-011 amendment**
- **The label is not a credential.** The endpoint's own credential still proves the caller, and the tenant still comes from the platform's binding.
- **Labels and portal hosts are never given to another tenant,** even after deletion. The directory keeps used ones.
- **Mail** is accepted by the shared mail server, which looks up the label and posts to that tenant's pod. The pod finds the mailbox together with the label, in its own database.
- **Open connections:** this router can't see inside a webhook connection, so §4's retry can't work there. While a tenant is paused or has moved, the old pod answers `503` and closes the connection. A `401` might make the sender give up for good.
- **HTTP/2 is off on that host.** With a wildcard certificate, an HTTP/2 sender may reuse one connection for another tenant's label and reach the wrong pod (inferred).

## 4. D2: finding the pod

```mermaid
flowchart LR
  U["Browser, app or webhook"] --> R["Router<br/>map in memory<br/>pod addresses in its configuration"]
  DIR[("nava_directory<br/>pod ids only")] -. "changes" .-> R
  R -->|"tenant is in pod 1"| P1["Pod 1<br/>checks the token and finds the tenant itself"]
  R -->|"tenant is in pod 2"| P2["Pod 2<br/>checks the token and finds the tenant itself"]
  K["Keycloak, shared"] --- P1
  K --- P2
```

**Tables in `nava_directory`**

| Table | Columns | Notes |
|---|---|---|
| `pod` | `id`, `release`, `state` (`open`, `full`, `closed`) | **No address.** Onboarding places new tenants only in an `open` pod |
| `tenant_pod` | `tenant_id` primary key, `pod_id`, `epoch` | `epoch` goes up by 1 with each move. An update must name the current value, or it changes nothing |
| `route` | (`kind`, `key`) primary key, `tenant_id`, `retired_at` | `kind`: `org` (issuer and organization id), `host` (portal), `label` (webhooks and mail), `domain` (email domain). `host` and `label` rows are never deleted. The `org` row also holds `idp_aliases`, the company logins allowed for the tenant, written at onboarding. Without it, those users would be locked out after a move |
| `tenant_move` | `id`, `tenant_id`, `from_pod`, `to_pod`, `step`, `expires_at`, `settings`, times, operator | At most one open move per tenant. The job resumes from `step`. `settings` holds the tenant's display name and time zone as they were in the pause |

It holds names, domains and ids, no ticket data. Every change is logged with its operator.

**Who may write what**

| Login | May |
|---|---|
| `dir_pod_<id>`, one per pod, used by that pod's `nava-onboard` | Insert `route` and `tenant_pod` rows for **its own** pod only. Open a `tenant_move` **away from** its own pod, and renew its `expires_at`. Change `idp_aliases` of a tenant only while `tenant_pod` names **its own** pod, so this right ends for the old pod at step 7 and starts for the new one. It can't update or delete anything else |
| `dir_move`, used by `nava-move` | Advance a `tenant_move`, and change `tenant_pod` for a tenant with an open move. The target must be that move's `to_pod` |
| `dir_router` | Read |

**How the router uses it**
- It reads the issuer and organization from the token **without checking the signature**, and uses them only to choose a pod. It adds no tenant header, and removes any tenant or forwarding header that arrives.
- **It connects only to the pods in its configuration and checks each pod's certificate.** Pods accept connections only from the router.
- The pod checks the token and finds the tenant in its own `tenant_identity_binding`, exactly as today. **So I2 holds:** a forged token can pick a pod, but that pod refuses it.
- A pod that isn't the tenant's home answers `421 tenant_not_here`, but only after the token passes every other check. The router reloads that one entry and tries **once** more. A 421 is sent before anything is saved, so the retry is safe.
- **Once the old copy is deleted, that pod can only answer `401`.** So the router also reloads the entry on a `401`, at most once a minute per tenant, and the whole map on a timer.
- To retry, the router must hold the request body: up to 1 MB (proposed). Above that it answers `503` instead.
- It uses one strict HTTP parser and has no response cache.

| What fails | Effect |
|---|---|
| Directory down | Routing continues from memory, and from a saved copy after a restart. Onboarding and moves stop |
| Router down | Nobody reaches any pod. Run at least two; a router holds no other state |
| Map out of date | One extra hop through `421` |
| **Map wrong or tampered with** | The tenant is refused until it is fixed. Its live tokens may reach **another of our pods**, which refuses them. They can't reach an outside address, because the directory holds none |
| Router configuration tampered with | Tokens could be stolen. It is deployed like code, and no pod can write it |
| Keycloak down | No new sign-ins anywhere. Existing tokens last 5 minutes at most |

**Unique across pods.** Email domains and organizations are unique per database today. With two pods, two databases could each accept the same domain. Onboarding therefore reserves the `route` rows first, with the tenant id, and then writes to the pod. Tenant ids come from the operator and the request key (`internal/onboard/onboard.go:180`), so a retry sent to another pod would create the same tenant twice; the reservation refuses it.

**Console files** are served from the pod on the oldest release. The API only adds within a major version, so an older page works with a newer pod, but not the reverse.

## 5. D3: moving one tenant

`nava-move` is a one-shot job. It is the only thing that connects to two pods, it holds those passwords only while it runs, and every step can be repeated after a crash. **It can't open a move:** only the operator route can (§5.5).

**The phase is a new column, `tenants.move_phase`, apart from `state`.** `state` keeps its ADR-016 meaning. Two more columns go with it: `move_expires_at` and `pause_ends_at`.

| Pod | Phase | Customer's requests | Workflows and group sync | Purge |
|---|---|---|---|---|
| both | empty | Work | Work | Works |
| old | `copying` | Work, and changes are logged | Work. Index and schema jobs wait | Stops |
| old | `draining` | As `copying` | As `copying`, but the fence refuses a new group sync | Stops |
| old | `paused` | `503 tenant_moving` | Held | Stops |
| old | `moved` | `421 tenant_not_here` | Held, then cancelled after step 8 | Stops |
| new | `importing` | `421 tenant_not_here` | Nothing is sent | Stops |

```mermaid
sequenceDiagram
  participant O as Operator route
  participant M as nava-move
  participant A as Old pod
  participant D as Directory
  participant B as New pod
  O->>D: 1. Open the move, with an expiry
  O->>A: 1. Phase copying
  B->>D: 1. Find the move aimed at this pod
  B->>B: 1. Create the tenant, phase importing
  M->>A: 2. Read rows in key order
  M->>B: 2. Write them, then catch up with logged changes
  M->>B: 3. Full checks while the customer works
  M->>A: 4. Phase draining, then paused
  Note over A,B: Customer paused, 5 minutes at most
  M->>B: 5. Last changes, restarts booked, short check
  M->>A: 6. Phase moved
  M->>D: 7. Point the tenant to the new pod
  M->>B: 8. Phase empty, booked work starts
```

| Step | Done when | Undo |
|---|---|---|
| **1 · open** | The move has an expiry, 48 h after it opens (proposed). Both pods have the same release, migration version and PostgreSQL major version. The host-app registry entries the tenant uses exist in the new pod. The new pod holds no row of this tenant. The tenant is `active`. No index or schema job runs for it, and no AI step that can't restart is open (§5.2). Every open run has a saved position (§5.3). Phase `copying` is committed and every transaction that was open before it has ended. **The new pod's own `nava-onboard` found the move in the directory, checked that it is the target, and created the tenant's rows** | Phase back to empty, change log emptied |
| **2 · copy and catch up** | Every table in the list is copied, and a pass over the change log takes under 10 s (proposed). Limit: 24 h (proposed), because upgrades of both pods wait for the move | Delete the `importing` rows, then as 1 |
| **3 · full checks** | §5.4 passes for everything that isn't in the change log. Temporal was asked which open runs have failed | As 2 |
| **4 · pause** | At least 1 hour is left before the move expires (proposed). Running group sync has ended. `paused` is committed, and every earlier transaction has ended **within 30 s**. One relay lease (30 s) has passed since the pause, so no dispatch is in flight; the two waits overlap | If the 30 s pass: back to `copying`, and try again after 10 minutes. After three tries the move is cancelled |
| **5 · finish** | The last changes are copied, the restarts are booked, the new pod's `nava-onboard` has applied the directory's `settings` and read the allowed company logins again, in case they changed during the copy, and the short checks in §5.4 pass, **within 4 minutes of the pause**. Last of all, the job proves that it can still write to the directory and to the new pod | Phase back to empty. No workflow was stopped, so this is one update |
| **6 · close the old pod** | `paused → moved` is committed, only if `pause_ends_at` hasn't passed | `moved → paused`, only by the job and only while the new pod is still `importing`. Then as 5. Workflows are only held, so none is lost |
| **7 · switch** | `tenant_pod` names the new pod, with `epoch` + 1 | Switch back with a further `epoch` + 1, then as 6 |
| **8 · start** | The new pod's own audit verifier has accepted the chain (the sealed part in step 3, the end in step 5), and `importing` becomes empty | **None. From here, going back is a new move** |

**The pause limit: 5 minutes from `paused` to step 8, unverified.**

| Part | Planned | Grows with |
|---|---|---|
| Wait for open transactions and one relay lease | 30 s | Nothing, it has a limit |
| Last changes, restart rows, short checks | Up to 3 min 30 s | Changes since the last pass, unsealed audit entries, **number of open runs** |
| Close, switch, start | Seconds | Nothing |

- **Automatic undo:** at 4 minutes the job undoes. If the job has died, a check in the old pod's `nava-onboard` does it once `pause_ends_at` has passed. Closing (step 6) and undoing both update the same row and test the phase and the time, so **only one of them can win**.
- **After step 6 there is no timed undo.** Two databases can't change in one transaction, so a timer there could open both pods. The job resumes at 7. An alert fires if steps 6 to 8 take over a minute. The operator can renew the expiry of an open move, with an audit entry, so an expired move can always be finished.
- **An expired copy cancels itself.** The same check in `nava-onboard` cancels a move that expires while `copying` or `draining`. Otherwise the change log would grow, and purge and index jobs would stay stopped. It never touches a `moved` tenant.
- **No double running:** the old pod is closed (6) before the new one opens (8), and each pod reads the phase from its own database.

**The customer sees** `503 tenant_moving` with `Retry-After`, and the console shows a notice. The other tenants in both pods carry on.

**Suspending or erasing during a move**

| Asked for | While `copying` or `draining` | While `paused` | In a pod where it is `moved` or `importing` |
|---|---|---|---|
| Suspend, or any other change of `state` | Works at once. **The same update cancels the move** | `409`. The operator can cancel the move first, or repeat it minutes later | `409`, **and the answer names the pod to use** |
| Legal erasure | Cancels the move. It counts as done only when the partial copy is deleted too | Refused, then repeated automatically after the pause | Deletes the whole old copy (§5.6), and is done in the tenant's pod |
| Cancel a failed setup (ADR-018) | Refused while a move is open | Refused | Refused |

**The always-on state trigger enforces every refusal of a `state` change,** so no route can skip it. Without the last column, an operator could suspend a customer in the closed pod, get a success answer, and leave an attacker active in the new one.

So the new pod's `state` can't differ from the old pod's: it is set at creation, and any change cancels the move. Step 5 compares them again all the same. Display name and time zone may change during a copy: the job writes the final values to the directory in the pause, and the new pod's `nava-onboard` applies them.

### 5.1 D7: stopping writes for good

ADR-016 says that a suspension can't stop work already running, and leaves that gap to later designs. A move must close it.

**The fence.** `tenant_fence(tenant)` runs at the start of every tenant transaction:
1. It takes a **shared** advisory lock that lasts until the transaction ends.
2. In a separate statement, it reads `tenants.move_phase`.
3. It raises `tenant_moving` or `tenant_moved` if the phase doesn't allow work. Otherwise it sets a transaction-local flag for the change log (§5.4).

It must be `VOLATILE` PL/pgSQL with the lock and the read as separate statements. Declared `STABLE`, it read the old value and let a request through (tested by both reviewers). It needs `READ COMMITTED`. No non-test code uses a higher level; a lint rule and a check inside the function keep it so.

**The move's own way past it.** The automatic undo runs through the same transactions, so the fence would refuse it. A second function, `tenant_fence_move(tenant)`, sets the tenant's change-log flag to `off` and doesn't refuse. Only the three move roles and `nava_onboard` have `EXECUTE` on it; `PUBLIC` has none. `nava_onboard` may call it only to open, cancel, undo and create, which a lint rule checks.

**Where the fence goes: three places,** each after `set_config` has set the tenant, and in the same message where one exists: `beginSQL`, the first batch (`internal/tenancy/firstbatch.go`) and the number allocator `AllocTx` (`internal/tenancy/alloc.go`). The allocator needs its own, because after a timeout its transaction can commit later than the create that asked for it.

**Stopping.** The job commits the new phase, lists the transactions that hold this tenant's shared lock (from `pg_locks`), and waits for **only those**. New transactions see the new phase and are refused at once. Nobody takes the lock exclusively, so no request queues behind the move. With an exclusive lock, a request hung for 12.8 s in the Technical Architect's test.

**Group sync** calls Keycloak inside its transaction, for up to 2 minutes by default. So `draining` comes first: **the fence itself refuses a new sync,** after taking the shared lock, when the caller is `nava_groupsync`. A check before the transaction could let one start just after the job listed the running ones. The job then waits for a running sync while the customer still works. It recognises one by the user name in `pg_stat_activity`, joined to `pg_locks` (tested on 16.10 by the Postgres specialist).

**Paths that don't use that helper** (found by reading the code)

| Path | Handling |
|---|---|
| Relay (`outbox`) | Sends only for tenants it can **see** with an empty phase, `copying` or `draining`. In `copying` and `draining` it holds index and schema jobs |
| Purge | Works only on tenants it can **see** with an empty phase |
| Number allocator | Has the fence, as above |
| Migrator | Upgrades are blocked during a move |

Relay and purge use an **allow list**. A missing policy or row means "do nothing", where the draft's skip list would have meant "send". Neither tests `state`, so a suspended tenant's sealing, purge and group sync go on as ADR-016 requires.

**New read access:** the fence reads `id` and `move_phase`. `nava_worker`, `nava_groupsync`, `nava_audit_reader` and `nava_erasure` can't read them today and get those two columns for their own tenant. Relay and purge get them for all tenants, which goes on ADR-001's A.3 list.

**Cost:** one lock and one primary-key read per transaction. The time isn't measured; scored in §6.

### 5.2 Every kind of running work

| Work | In the old pod | In the new pod |
|---|---|---|
| **Interpreter, between steps** | **Hold:** its next step is refused, and it tries again about every 30 s. After an undo it carries on. `nava-core` cancels it after step 8 | **Restart** at the saved position. If that step had already been saved, its key `wf:<workflow id>:<step>` is found and nothing is written twice |
| **Interpreter, waiting for a signal or timer** | **Hold,** the same way when the wait ends | **Restart** the wait with only the time that is left. If the time has passed, it fires at once |
| **Start or signal not yet sent** | Stays in the outbox | Copied, and sent from there |
| **Signal sent, but not yet taken by the run** | Stays in the outbox until taken | Sent again (§5.3) |
| **Audit sealing** | Continues while copying, held in the pause | **Restart:** step 5 books a new run, and writes `audit_chain_head` already pointing at it |
| **Date sweep** (ADR-019) | The same | **Restart,** the same way in `date_sweep_head`. It covers every day since `swept_through`, so nothing is missed |
| **Index and schema jobs** | **Let finish** before the move opens. New ones wait from the start of the copy, because they change index rows without touching the record | Waiting ones start there |
| **AI agent step and its child workflow** (ADR-012, not built) | **Let finish,** unless the four conditions below hold | **Restart** the parent only, if they hold |
| **Finished workflows** | Temporal removes them after 7 days (`temporal-server/cmd/server/bootstrap.go:34`) | Not copied. The audit log is |

**Holding depends on TICK-1490,** which isn't in `main`. Today a refused step is retried 10 times over about 4 minutes, and then the run **fails for good** (`internal/workflow/interp/workflow.go:20-30`). So `tenant_moving` is held like ADR-016's `tenant_suspended` and is added to the worker guard's list of known errors. Its recheck is about 30 s instead of 5 minutes, so that an undo is felt quickly. **`tenant_moved` is held exactly like `tenant_moving`,** because steps 6 and 7 can still be undone. Old runs end only when `nava-core` cancels them, after step 8.

**AI steps can restart under four conditions,** to be added to SP-0 (ADR-012's spike) and the agent stories. Until they are built and tested, a move doesn't open while an agent run is open.
1. A turn already stored in `agent_turn` is returned without calling the model again.
2. Turn text and `agent_payload` are kept until the run closes, even when the customer's text retention is 0.
3. Only the parent is restarted. Its new child finds its `agent_run` by `run_key`.
4. The new child reads approvals and callbacks from the rows first.

### 5.3 Positions, and restarting under the same id

**Saving, always, not only for a move.** `NextStep` already updates the run's `workflow_ref` row each time it returns a step (`internal/workerguard/cause.go:144-182`). The same update also writes:

| Column | Meaning |
|---|---|
| `step_id`, `cause` | Where the run is, and what led there |
| `wait_until` | When the wait ends. Set only when the step changes, so a retry doesn't extend it. Definitions can't contain cycles (`internal/workflow/def/def.go:394-402`), so a step is visited once |
| `definition_version_id` | The version this run is pinned to. Otherwise it is only in the start row, which purge deletes after 7 days, and an older run couldn't be restarted |
| `signal_taken_seq` | The `target_seq` of the last signal the run used **or dropped**, for example after a timeout. `NextStep` gets that signal's id and looks up the number. The run carries it through a continue-as-new. Signals that a continue-as-new only carries over don't count |
| `position_tracked` | False for rows that existed before this ships, true for new ones |

The database sets the time, so no time passes through the worker guard, which refuses one.

**Every signal to a run has its own number.** This is the CTO's ruling, and most of it is already decided: ADR-012 D11 numbers all signals to one workflow from `workflow_ref.signal_seq`, under a lock on that row. The start has number 0. TICK-1345 builds it. Today the number is the record's version, so two signals from one save can share it.
- **Added here, so the database enforces it:** a unique index on `outbox (tenant_id, target_key, target_seq)` for rows whose `target_key` starts with `nava.interpreter:`. A producer that skips the counter then gets an error.
- Comparing numbers is therefore enough. Ids are never compared.

**Purge must keep untaken signals.** It deletes sent outbox rows after 7 days, but a run can wait 30. A signal sent on day 1 and still not taken on day 9 would be missing from the copy.
- **Rule:** purge deletes a **sent** signal to an interpreter run only if it can **see** that the run has closed, or that its number isn't higher than `signal_taken_seq`. This is an allow list: if purge can't see the run, it keeps the row.
- **Access:** today `nava_purge` sees only runs closed over 30 days ago, and can't read a row's target or number. It gets `SELECT` on `kind`, `target_key` and `target_seq` of `outbox`, and on `signal_taken_seq` of `workflow_ref`. Both `outbox` purge policies and the `workflow_ref` read policy change. The delete policy on `workflow_ref` stays.
- **Order:** a run's signals go before its `workflow_ref` row. Dead rows keep today's 30-day rule.
- The purge query plan is checked again in that task.

**Restarting (keeps I6).** Step 5 books one outbox row per open run, of a new kind, `nava.interpreter.resume`:
- It has the run's **original** `target_key`. The relay builds the workflow id from that, so the id stays the same.
- Its `target_seq` is the negative of the `epoch` that step 7 will set (for example −1), so it is lower than every other row of that run, **including the original start** (0). Otherwise a start that was sent but not recorded could go first and begin again at step one.
- It carries `definition_version_id` from the position.
- Signals with a number **higher** than `signal_taken_seq` are copied as unsent, also if the old pod had sent them. **All others are copied as sent, also if the old pod still shows them as unsent.** Otherwise one approval could be used twice (I7). Signals already marked dead stay dead.
- A run that started but has no position yet restarts from its start row.
- The relay needs a new branch for this kind. Today it treats any row whose `target_key` isn't its own id as a signal.
- Only the move role may book this kind. Today's `outbox` insert policies don't limit `kind`, so they change.

**On restart,** `NextStep` returns the time that is left, and at least 1 s, because the guard refuses 0.

**Moving back.** Normal starts use `REJECT_DUPLICATE`, which refuses an id that the old pod still remembers (7 days). Resume rows alone use `ALLOW_DUPLICATE`.

**Exactly once (I7).** With `ALLOW_DUPLICATE`, a row delivered twice could start a run twice. So the first `NextStep` claims the row for this `epoch` by writing the **first run id of its chain**, which doesn't change at a continue-as-new. A run that finds another id there ends without doing anything.

**Old runs** are cancelled by the old pod's `nava-core` after step 8. They can't act before that, because the fence refuses them. All must be gone before the tenant can move back, and an undo before step 8 finds them held and unharmed.

**Runs that failed in Temporal** still look open in `workflow_ref`, and must not be restarted. Their rows never close today, so purge would also keep their signals for good (risk R10). `nava-move` gets its own Temporal certificate, which allows only `DescribeWorkflowExecution`. It asks about all open runs in step 3. In the pause it asks again only about runs that aren't in an unexpired wait.

**Versions:** the new run starts with an empty history, so an old history never meets new code. The interpreter change itself must still pass the replay test on recorded histories.

### 5.4 Copying a working customer (I1, I3)

**The change log**

```mermaid
flowchart LR
  W["A save, delete or workflow step"] --> F["Fence: phase is copying,<br/>so the flag is on"]
  F --> T["Row trigger on each logged table"]
  T --> L[("tenant_move_change<br/>table and key,<br/>same transaction")]
  L --> C["nava-move reads the row as it is now"]
  C -->|"it exists"| R["Replace the copy"]
  C -->|"it is gone"| X["Delete the copy"]
```

- **The trigger fires unless the flag is `off`.** If the flag is missing, the write is **refused**, so a path that skips the fence fails instead of losing a change. Migrations must set it.
- **Deletes are covered,** because the job looks up each logged key and deletes the copy if the row is gone.
- **The job removes log rows it has applied.** It never works by "highest id seen": in the Postgres specialist's test, change 163 was visible before change 162.
- **The triggers are permanent,** so a move changes no database structure (I8). Keys in the log are UUIDs.
- **The log can hold personal data,** such as the email in `pending_invite`. It is emptied when a move ends or is cancelled, and is never copied.

**Tables that need different handling**

| Table | Handling |
|---|---|
| `audit_log` | No trigger. Sealed entries are copied before the pause, up to a `seq`; unsealed ones during it |
| `rfv_*` (field index values) | No trigger. Copied again with their record |
| `outbox`, `idempotency_keys`, `workflow_ref`, `record_counters` | Inserts and updates are logged (`outbox`: inserts only), deletes aren't: only purge deletes here, and it is stopped for this tenant. The digest leaves out expired rows |
| `outbox` delivery columns | The relay changes them without the fence or a log entry, so the digest before the pause leaves them out. In the pause, every row the copy still shows as unsent is read again |
| `tenants`, the organization binding, email domains, platform audit log, host-app registry, move tables | **Never written by the import role.** §5.5 |
| `groups.live`, `org_units.live`, `record_shares.principal_id` | Generated columns, marked in the table list, because they can't be inserted |

**Table list.** One manifest, `db/tenant-tables.yaml`: every tenant table is `copy`, `rebuild` or `skip`, with a reason. CI fails on a table that isn't listed. TICK-38 uses the same file for export and deletion.

**Method.** `INSERT` in batches, because `COPY FROM` doesn't work on tables with row security [P3]. The speed is limited, because the copy loads the new pod's live tables and so its other customers.

**Checks**

| Before the pause, over everything | In the pause, only over what changed since |
|---|---|
| Row count and digest per key range, leaving out keys in the change log | The last logged keys, row by row |
| Every foreign key, because the import skips them | Foreign keys of those rows |
| The audit chain from its first entry | The end of the chain, with the last `seq` and hash equal to the old pod's |
| | One restart row per open run. Equal `state`, display name and time zone in both pods. The change log is empty |

**Cost on normal saves** (Postgres specialist, PostgreSQL 16.10, one ticket create, average of 20)

| | WAL per create | Log rows |
|---|---|---|
| Today | 5,266 bytes | 0 |
| Customer not moving | 5,284 bytes | 0 |
| Customer being copied | 7,115 bytes (**+35%**) | 7 |

**Audit details.** Copied entries keep their original transaction number (`txid`), which means nothing in the new database. That is safe: the commit check also requires `occurred_at = now()`, so an old entry can't satisfy it, and `txid` isn't part of the hash.

**What doesn't survive:** page cursors (signed with each pod's own key, so a list starts again) and outside users' sessions (they sign in again). A future column encrypted with a pod's own key must say how it moves; that is input for TICK-41.

### 5.5 Who may do what

| Role | Used by | May | May not |
|---|---|---|---|
| `nava_onboard` (exists) | The operator route, in each pod | **Open a move:** phase, both pods and expiry, with an operator audit entry. In the new pod, that pod's own `nava-onboard` creates the `tenants` row, the binding with its company logins, and the domains, **from the directory's rows** and not from the copy. Renew an expiry. Undo an expired pause, cancel an expired copy | Reach another pod: no pod holds another's login |
| `nava_tenant_move` (new) | `nava-move` | Advance or cancel a move that is **already open and not expired**. Book the restart, seal and sweep rows | Open a move, change `state`, or extend the expiry |
| `nava_tenant_export` (new) | `nava-move`, old pod | `SELECT`, where the tenant is the transaction's tenant, its phase is `copying`, `draining` or `paused`, **and** `move_expires_at > now()`. `SELECT` and `DELETE` on the change log | Anything else |
| `nava_tenant_import` (new) | `nava-move`, new pod | `SELECT`, `INSERT`, `UPDATE` and `DELETE` on tables marked `copy`, where the phase is `importing` and the move hasn't expired | Touch the tables named in §5.4 as never written |

- **`nava-move` never holds the `nava_onboard` password.** Taking over the job gives access only to tenants whose move an operator opened, and only until it expires.
- **None of the new roles** has `BYPASSRLS`, owns anything or belongs to a role. They don't go through PgBouncer, and the database admits them only from the job's host.
- **Triggers.** Ours would reject copied rows: for example, nobody may insert a sealed audit entry. The import role is therefore granted one parameter, `session_replication_role`, and uses it with `SET LOCAL`. That turns off ordinary triggers **and foreign-key checks** [P4], not row security or `CHECK` constraints. Tested on 16.10 (SP-M1).
- **Guards that must stay on:** ADR-016's state trigger and the trigger that guards `move_phase` are created `ENABLE ALWAYS`.
- **`db/grants.yaml` learns parameter grants.** The catalogue gate allows exactly one: this role, this parameter, not grantable onward. `TestP510bErasureRoleAndMigratorAssertions` requires zero today, so it changes.
- **Change-log policies:** one per command, each naming its roles.

### 5.6 Different releases, restores, shared work

- **Releases:** pods are upgraded one at a time, which also limits a bad release to one group. A move needs equal releases.
- **Restoring a backup** of the old pod from before a move would bring the tenant back there: **double running.** So after a restore, **services refuse to start** until a check has compared every tenant's `epoch` with the directory. The check may close tenants, never open them. It also reports tenants that should be here but aren't, because they arrived after the backup.
- **Group sync** runs in the new pod right after step 8, so people removed during the pause lose access at once.
- **Mail:** the mail server's limit applies to all pods together. Each pod gets a fixed share in its configuration, and the shares add up to the limit.
- **The old copy** stays, closed, for at most 7 days. Then TICK-38's delete removes it. That needs a backup of the new pod that includes the tenant; if there is none by day 7, one is taken first. It isn't a way back: moving back needs that delete first. **A legal erasure in that time deletes the whole old copy at once.**

## 6. D5: the load test (`Design spike`)

**Question:** how many tenants fit in one pod, and does the design hold at that size? **Status: not run. Any tenants-per-pod figure is unverified.** It is a `Design spike` because a fail changes the design. No CPU slot is requested yet; that comes once the harness is ready.

| Part | Specification |
|---|---|
| **Harness** | `bench/pod-capacity/`: the real stack (PostgreSQL 16.10, our Temporal build, PgBouncer, relay, worker, core), no mocks. Every cell starts from a fresh Temporal database. The branch carries a prototype of the fence, the change-log triggers and the new `workflow_ref` columns |
| **Sizes** | 500, 1,000 and 2,000 tenants; 5,000 only if 2,000 passes |
| **Data** | 2 million records, the largest tenant with 400,000; 4 million audit entries; 50,000 workflows waiting, 10,000 of them in the largest tenant |
| **Normal load** | 10% of tenants busy (one save every 5 s each), 90% idle. Expected sealing starts per second: 6.5 at 500 tenants, 13 at 1,000, 26 at 2,000 |
| **Stress, at the largest size that passes** | Every tenant busy at once; 1,000 timers due in the same minute; worker stopped for 10 minutes, then started |
| **Shards** | 512 in every cell. One extra cell with 2,048 at the largest size |
| **Runs** | Three repeats of 15 minutes per cell, so about three cycles of the 5-minute idle interval. About 4 hours, plus setup |

| # | Pass if | If it fails, this changes |
|---|---|---|
| P1 | No idle tenant's oldest unsealed entry is older than 330 s, and no busy tenant's is older than 60 s | **Sealing design (ADR-004):** stop sealing idle tenants and restart on the next save, or lengthen the idle interval |
| P2 | Due outbox rows wait 10 s or less (p99) | **Relay design:** split tenants between several relays. Today each poll walks every tenant with pending rows |
| P3 | Temporal start p95 ≤ 150 ms and shard-lock p95 ≤ 5 ms, from Temporal's own targets [T2] | **ADR-020**, if the 2,048 cell passes where 512 fails. Otherwise D1: Temporal's database moves to its own server |
| P4 | Create and list p95 rise by 25% or less against the same load without background work | **D1:** separate database servers for `nava` and Temporal |
| P5 | The fence and the triggers, with nobody moving, add 5% or less to create p95 | **D7:** lock only in transactions that write |
| P6 | After each stress case, P1 and P2 hold again within 10 minutes | **D5** and the relay: spread overdue timers |
| P7 | Database connections stay within the budget in `docs/budgets.md`, and CPU averages 60% or less | **D5:** a smaller pod |

**Reading the result.** The pod size is 70% of the largest size that passes P1–P7 on that machine. A laptop result isn't the production number: run the same harness once on the production machine type.

**Spikes for the move (before building C)**

| # | Question and pass mark | Slot | If the answer is bad |
|---|---|---|---|
| SP-M1 | Can a role without superuser be granted `session_replication_role`, and does row security still apply? **Passed on 16.10** (Postgres specialist) | Done | |
| SP-M2 | For each kind of wait, under the real worker guard: a run restarted from its `workflow_ref` row acts once and keeps its end time. Also with a purged start row, a signal that is delivered but untaken, dropped, or used but not marked sent, a continue-as-new, an undo, and a move there and back | No | D3's restart design changes |
| SP-M3 | The largest tenant (400,000 records) with saves running: does catch-up keep pace, is the **pause 5 minutes or less**, and do the new pod's other customers' create and list p95 rise by 25% or less? It reports the pause in minutes | Yes | A slower copy, a longer limit (the owner's call), or moving such a tenant at a quiet hour |
| SP-M4 | Does Keycloak hold 10,000 organizations, with group sync reading each of them? | Yes | D1: one Keycloak per group of pods |
| SP-M5 | 10,000 open runs in one tenant: does the pause stay within its limit, and does a new ticket's workflow start within 10 s while the restarts drain? | Yes, with SP-M3 | The relay gets a separate allowance for restarts |

SP-M5's second part will probably fail with today's relay: at 2 rows per poll, 10,000 restarts take minutes. I've kept the separate allowance as the fallback rather than designing it without a number.

## 7. Cost and timing options for the owner

In plain words, for the CTO to take to vknavaladi. I have no hosting prices, so amounts are in machines and tasks. Task counts are estimates. **The length of the pause is no longer a question:** vknavaladi decided on minutes, and the design above follows that.

**Choice 1: when do we build pods?**

| Option | What you get | What it costs | Risk |
|---|---|---|---|
| **1. Later, when a trigger fires (recommended)** | Launch on one copy, with the early choices made | 4 small tasks now and 1 optional, nothing extra to run | Until then, a fault affects every customer. If growth is sudden, the pod work becomes urgent |
| **2. Groups at launch, moves later** | A fault in one group's copy affects only that group | About 6–7 more tasks before launch, and a second full copy running from day one | A customer in the wrong group can't be moved yet |
| **3. Everything before launch** | Groups and moves from day one | About 18–21 more tasks, plus customer deletion (TICK-38) and the hold for workflows (TICK-1490), before launch; and a second copy | The latest launch, with a tool nobody needs until the first move |

**Choice 2: how many copies do we want to pay for?** Each copy needs one database server (two with a standby), one Temporal and six services, even when nearly empty. Many small copies cost more than a few full ones, but a fault then affects fewer customers. The shared router, directory and login server come once.

**Choice 3: what size are we planning for?** 10,000 customers was raised as a possible size. Is it a target, and by when? That decides how urgent choice 1 is.

## 8. Risks and open questions

| # | Risk | Mitigation | Owner | Revisit when |
|---|---|---|---|---|
| R1 | `nava-move` holds access to two pods, now for hours instead of minutes | An operator opens each move and it expires; the database roles reach only that tenant (§5.5). Its Temporal certificate can look up the status of **any** workflow in both pods: ids and status, no ticket data | Security & Multi-Tenancy Reviewer | It needs to run unattended |
| R2 | The router sees every tenant's tokens | It stores and logs none; tokens last 5 minutes at most | Security & Multi-Tenancy Reviewer | It gains any other job |
| R3 | Keycloak stays shared: an outage, or one pod's leaked admin credential, reaches all tenants' accounts | Not solved by pods | Solution Architect | A customer requires separate sign-in; then a separate installation |
| R4 | The import role can write a forged audit history for the tenant being imported, and a job that was taken over could fake its own comparison | The new pod's normal audit verifier checks the chain before step 8. It can't detect a forged chain that is consistent in itself. Security accepted this | Security & Multi-Tenancy Reviewer | A signed or external anchor for the chain exists |
| R5 | Overdue timers fire together after a move | Same as ADR-016 R4 | Technical Lead | A contract excludes paused time |
| R6 | With one pod, a fault affects everyone until B is built | Choice 1 | vknavaladi | A trigger in §3 |
| R7 | Every pod holds the key of the wildcard certificate `*.in.<domain>`. One leaked key can impersonate every customer's webhook address | The sender's credential is still checked, but the sender could be deceived. Accepted for now | Security & Multi-Tenancy Reviewer | B is built: look at one certificate per label |
| R8 | The pause numbers are estimates | SP-M3 and SP-M5; the automatic undo limits the damage | Solution Architect | Either spike misses |
| R9 | If the job dies between steps 6 and 8, the tenant is down until the job resumes | Alert after one minute; the remaining steps are two small updates | Technical Lead | It happens once |
| R10 | A run that failed in Temporal never closes its `workflow_ref` row, so its untaken signals stay for good | They hold ids only, and failed runs are rare. Something must close those rows; the Technical Lead plans it | Technical Lead | The count of rows open for over 31 days isn't zero |

**Questions**
1. Can the job see a running group sync? **Answered: yes,** tested (§5.1).
2. Is the last signal's id enough? **Answered: no.** §5.3 now uses its number.
3. **vknavaladi:** choices 1 and 3 in §7. The CTO has asked. Choice 2 can wait until pods are built.

**What belongs where**

| Topic | Here | TICK-39 (environments) | TICK-38 (data lifecycle) |
|---|---|---|---|
| Pods inside production | Yes | | |
| Dev, staging and production; which data each may hold | | Yes. Staging needs two pods, to rehearse moves | |
| Copying a tenant between pods | Yes | | |
| Deleting a tenant, retention, export to the customer | | | Yes. **Needed before C** |
| `db/tenant-tables.yaml` | Uses it | | Uses it. Whoever builds first creates it |

**ADR-019 is not held up:** its tables all carry `tenant_id`, and its sweep restarts from its own row. Its new tables get a line in the table list and, when C is built, a trigger.

## 9. Invariants and earlier decisions

| Invariant | Effect |
|---|---|
| **I1** tenants kept apart in the database | Holds. Pods add a second wall. The new roles work under row security |
| **I2** the tenant comes only from a platform-verified source | Holds. The directory routes; the pod decides (§4) |
| **I3** least-privilege roles | Holds. **New:** three roles, one parameter grant (tested), the `tenants` policies and the change-log policies, all in the grants manifest and the catalogue check |
| **I4, I5** one write path, one access check | Unchanged. The copy isn't a business write; it carries rows with their versions |
| **I6** workflows start only from the outbox | Holds (§5.3) |
| **I7** nothing happens twice | Holds: closed before opened, step keys, one claim per `epoch` |
| **I8** contracts are the boundary | Unchanged. No per-tenant change to the database structure, and none during a move |
| **I9** cascades are bounded | Holds. The position carries the cause, so counting continues |

| Earlier decision | Change, if accepted |
|---|---|
| ADR-001 D22, A.2 | One namespace per **pod**, not per installation. New outbox kind with `ALLOW_DUPLICATE`. A new certificate for `nava-move` that allows only `DescribeWorkflowExecution` |
| ADR-001 D28 | None: the change log is an ordinary table, with no logical decoding |
| ADR-001 A.3 | The roles and policies in §5.1 and §5.5. Relay and purge see `id` and `move_phase` of all tenants. Purge reads a signal's target and number, and the state of open runs (§5.3). `EXECUTE` on `tenant_fence_move` |
| ADR-004 R10; ADR-004-A1 A1-9 | The import role may insert sealed entries. The export role may read `diff` and `diff_salt`, only for an open, unexpired move. A1's check names this exception |
| ADR-011 D1, D3, D11 | Labelled host names and mail domains (D6) |
| ADR-012 | The four restart conditions (§5.2). D11 is unchanged; a unique index is added to it (§5.3) |
| ADR-016 D3, D6 | `state` is unchanged. A change of `state` cancels a copy and is refused in the pause and in a pod where the tenant is `moved` or `importing`. The state trigger becomes `ENABLE ALWAYS`. `tenant_moving` joins the hold, with a 30 s recheck |
| ADR-018 | Cancelling a failed setup is refused while a move is open |
| Outbox retention | Purge keeps a signal row until its run has taken it or closed (§5.3) |

## 10. Acceptance tests

| # | Test | Catches |
|---|---|---|
| CI-1 | Moved to ADR-020 | |
| CI-2 | A forged token, and a wrong directory entry, reach the wrong pod: refused, nothing read or written | The directory becoming a tenant source |
| CI-3 | Directory stopped: existing tenants work, also after a router restart | A new single point of failure |
| CI-4 | Two tenants in the old pod and one in the new. Move one. No row of the others is copied, changed or readable by any of the move roles | Tenant leakage |
| CI-5 | A save, a number allocation and a workflow step, each paused just before commit while the phase changes: they finish before the last changes are read, or are refused. A new request meanwhile is refused at once, without waiting. In `draining`, a new group sync is refused | Late writes; a frozen customer |
| CI-6 | A run at each row of §5.2, moved there and back: each step acts once, and waits keep their original end time. Also: a run whose start row was purged restarts; a dropped signal isn't acted on later; a signal that was used but not marked sent isn't used twice | Lost or doubled work |
| CI-7 | Kill the job at each of the eight steps, then resume; and undo from each of steps 1–7. Kill it in the pause and don't resume: the customer works again once the limit has passed. Undo from steps 6 and 7 after a held run has rechecked: the run continues in the old pod. Let a copy expire: it is cancelled. Let a move expire after step 6: the operator renews it and it finishes | A stuck or doubled tenant |
| CI-8 | After a move, the old pod's relay, sealer, sweep, purge and API do nothing for the tenant | Double running |
| CI-9 | The audit export verifies across the move; one changed byte fails the checks | A broken chain |
| CI-10 | Restore the old pod's earlier backup: services don't start until the check ran, and the tenant stays closed | Double running after a restore |
| CI-11 | A new tenant table missing from the manifest, or a logged table without a trigger, fails CI | Data left behind |
| CI-12 | Insert, update and delete in every logged table during the copy, with two transactions committing out of order: both copies are equal at the end. A write that skips the fence is refused | Changes lost during a live copy |
| CI-13 | A signal sent 8 days ago and not taken: purge keeps it, also when purge can't see the run. After a move the run receives it. A taken one is deleted | Lost approvals |
| CI-14 | Closing the old pod and undoing the pause at the same moment, repeated: exactly one wins | Two open pods |
| CI-15 | Erasure during the copy: the move is cancelled and the data is gone in both pods. During the pause: refused, then done. Within 7 days after: gone from the old copy too | Erased data coming back |
| CI-16 | Two signals from one save get different numbers. An insert that repeats a number for the same run is refused by the database | Two signals in no fixed order |
| CI-17 | A user with a company login signs in after a move. A display name and a company login changed during the copy are right in the new pod. After step 7, the old pod's directory login can't change that tenant's company logins | Locked-out users; lost settings |
| CI-S1 | With all of `nava-move`'s logins, a tenant with no open move, or an expired one, returns 0 rows on every table. None of them can open a move or renew one. No other role can execute `tenant_fence_move` | S1 |
| CI-S2 | The import login, with triggers off, can't change `tenants`, bindings, domains or the platform audit log | S2 |
| CI-S3 | Suspend at each move step: the customer is never `active` in either pod afterwards, or the request gets `409`. Also after step 8, sent to the old pod: `409`, naming the new pod. Sealing, purge and group sync still run for a suspended customer. Without its policy, the relay sends nothing | S3 |
| CI-S4 | One pod's directory login can't change another pod's rows. The directory holds no address, and the router refuses a pod with the wrong certificate | S4 |
| CI-S5 | The same mailbox name in two pods reaches only its own customer. A label of a deleted customer can't be reserved again | S5 |

**API test scenarios**

| Operation | Scenarios |
|---|---|
| Any tenant route | 503 `tenant_moving` with `Retry-After` in the pause; 421 `tenant_not_here` in the wrong pod; both write nothing. While copying, every route works as usual |
| `POST /api/v1/operator/tenants/{tenant}/moves` | 202 starts one; the same `Idempotency-Key` again starts no second; 400 bad body; 401; 403 tenant token; 404 unknown tenant; 409 a move is open, or a check of step 1 fails; 422 unknown or closed pod, or the pod it is already in. Every refusal writes nothing |
| `GET …/moves/{id}` | 200 with the step; 401; 403; 404, also for another tenant's move |
| `POST …/moves/{id}:cancel` | 202 up to step 5; 409 from step 6; a repeat is harmless; 401; 403; 404 |
| Existing suspend route | 200 while copying, and the move is cancelled; 409 in the pause, nothing written; 409 in a pod where the tenant is `moved` or `importing`, naming the pod to use |
| `POST …/moves/{id}:renew` | 200 extends an open move, with an audit entry; 409 if it is closed; a repeat is harmless; 401; 403; 404 |

The operator routes are part of C. The service opens the move; `nava-move` does the work.

## 11. Evidence

**Checked by reading** this repo at `0cc197698` and the pinned server source: the file references above.

**Tested by the reviewers in round 1,** on throwaway PostgreSQL 16.10 containers and the Go test environment, with no timed results: the parameter grant; the fence as `VOLATILE` and `STABLE`; an exclusive lock against a lock-holder list; WAL per create; out-of-order commits in the change log; export and import role access; 8 of 8 recorded histories replaying with an extra channel; the worker guard refusing times. Scripts and output are attached to the reviews on TICK-1585.

**Not checked:** anything marked unverified, inferred, proposed, estimate or spike. I ran no test of my own in this revision. The combined design (change log, positions, automatic undo) hasn't been run as a whole.

**Documentation, read 2026-12-16**
- [T2] [Scaling Temporal: the basics](https://temporal.io/blog/scaling-temporal-the-basics) (2023): start-latency and shard-lock targets.
- [T3] [Multi-cluster replication](https://docs.temporal.io/self-hosted-guide/multi-cluster-replication).
- [T5] [Multi-tenant patterns](https://docs.temporal.io/production-deployment/multi-tenant-patterns).
- [P1] [PostgreSQL 16: logical replication security](https://www.postgresql.org/docs/16/logical-replication-security.html).
- [P3] [PostgreSQL 16: COPY](https://www.postgresql.org/docs/16/sql-copy.html).
- [P4] [PostgreSQL 16: `session_replication_role`](https://www.postgresql.org/docs/16/runtime-config-client.html).

## Response — round 1

**All eleven blocking items are taken.** I followed the CTO's four rulings. **None of them breaks an invariant** (I1–I9, §9).

### Blocking

| Item | Resolution | Where |
|---|---|---|
| **B0** · pause in minutes | Live copy with the Postgres specialist's change log. All full checks run before the pause. Limit 5 minutes with an automatic undo, both unverified. I3, D28 and I8 hold | §5, §5.4 |
| **TA-B1** · work around the copy doesn't fit | Positions are always in `workflow_ref`, the save signal is gone, and old runs end after the switch. Undo is one update | §5.3 |
| **TA-B2** · write stop can freeze the customer | Solved P1's way, as ruled. The fence is `VOLATILE` | §5.1 |
| **TA-B3** · a refused step fails for good | TICK-1490 is a listed dependency. `tenant_moving` is held, is on the guard's list, and is rechecked every 30 s | §5.2 |
| **TA-B4** · end time refused, signal missed | Both go away with TA-B1: the database writes the time, and no signal is needed. A restart returns at least 1 s | §5.3 |
| **P1** · exclusive lock | Never taken. The job lists the holders, waits 30 s at most, then returns to `copying`. Group sync is stopped first | §5.1 |
| **S1** · job can open its own gate | Only the operator route opens a move, with an expiry that the policies test. A third role can only advance or cancel it. The job never holds `nava_onboard` | §5.5 |
| **S2** · grant switches off guards | The import role has nothing on the named tables. `nava_onboard` writes binding and domains from the directory. `ENABLE ALWAYS` on the state trigger. The gate allows exactly one parameter grant | §5.5 |
| **S3** · suspension against moving | Separate `move_phase`; allow lists; suspending cancels a copy and gets 409 in the pause | §5, §5.1 |
| **S4** · directory can steal tokens | The directory holds no addresses. One login per pod, for its own rows only. The wrong row in §4 is corrected | §4 |
| **S5** · inbound mail | `{mailbox}@{label}.in.<domain>`; labels are never reused | §3.2 |

**One difference from S3's text:** it asks for the new pod to take its final `state` from the old one in the pause. Here the two can't differ, because any change of `state` cancels the move. The job compares them in the pause and undoes if they differ. No role of the job then needs to write `state`.

### Found while revising

| Addition | Why |
|---|---|
| Purge keeps a signal until its run has taken it | Purge deletes sent rows after 7 days, and a run can wait 30. The signal would be lost in a move |
| Phase `draining` | A group sync can run for 2 minutes. Waiting for it inside the pause would break the 30 s limit |
| No timed undo after the old pod is closed | It could open both pods |
| ADR-018's cancel is refused during a move | It would delete a tenant while it is being copied |

### Non-blocking

| Item | Answer |
|---|---|
| TA N1 · own Temporal certificate | Taken, §5.3 |
| TA N2 · lower `target_seq` | Taken, §5.3 |
| TA N3 · claim by first run id and `epoch` | Taken, §5.3 |
| TA N4 · tenants that arrived after a backup | Taken, §5.6 |
| TA N5, Security N5 · reload on 401 and on a timer | Taken, §4 |
| TA N6 · body size limit | Taken, 1 MB proposed, §4 |
| TA N7 · maximum copy time | Taken, 24 h proposed, §5 |
| TA D4, four points | Taken in ADR-020 |
| TA D6, three points | Taken, §3.2 |
| TA question 3 · agent restart | Four conditions taken, §5.2 |
| TA D5 and SP-M2, SP-M5 | Taken, §6 |
| Postgres P2 · function type | Taken, §5.1; CI-5 pins it |
| Postgres P3 · missing access | Taken, §5.1 |
| Postgres P4 · allocator | Taken, the fence is in `AllocTx`, §5.1 |
| Postgres P5 · generated columns | Taken, §5.4 |
| Postgres P6 · load on the new pod | Taken, §5.4 and SP-M3 |
| Security N1 · limit the resume kind | Taken, §5.3 |
| Security N2 · services refuse to start | Taken, §5.6 |
| Security N3 · router hardening | Taken, §4 |
| Security N4 · wildcard key | Recorded as risk R7 |
| Security N6 · group sync after the switch | Taken, §5.6 |
| Security N7 · copy logins | Taken, §5.5 |
| Security R4 · independent chain check | Taken, steps 3, 5 and 8 |

## Re-check — conditions

Security and Postgres approved revision 1 with conditions. The Technical Architect asked for three text fixes. The CTO closed the debate and ruled on signal order. Everything is folded in above.

| Item | Where |
|---|---|
| **TA R1** · run older than 7 days can't restart | `definition_version_id`, §5.3 |
| **TA R2** · last signal taken | `signal_taken_seq`, used or dropped; the others are copied as sent, §5.3 |
| **TA R3** · undo after step 6 loses workflows | `tenant_moved` is held, §5, §5.2 |
| **TA** · purge allow list | §5.3 |
| **TA** · check just before step 6 | Step 5, §5 |
| **TA** · added tests | CI-6, CI-7, SP-M2 |
| **CTO ruling** · every signal has its own number, enforced by the database | ADR-012 D11 (TICK-1345) plus a unique index, §5.3, CI-16 |
| **Postgres C1** · order number and purge access | §5.3. Its "same number, different id" case can't occur now |
| **Postgres C2** · the fence blocks the move's own work | `tenant_fence_move`, §5.1 |
| **Postgres** · the fence refuses a new group sync | §5.1, CI-5 |
| **Security C1** · suspending in a closed pod | `409` in `moved` and `importing`, by trigger, §5, CI-S3 |
| **Security C2** · who creates the new pod's rows; company logins | The new pod's own `nava-onboard`; `idp_aliases` in the directory, §4, §5, CI-17 |
| **Security C3** · expiry between steps 6 and 8 | 1 hour left before a pause, and renewal, §5, CI-7 |
| **Security** · `EXECUTE` grants | §5.1, CI-S1 |

**Non-blocking, all taken or recorded:** an expired copy cancels itself (§5). The digest leaves out delivery columns (§5.4). Settings changed during the copy are carried over (§5). The Temporal certificate's reach is in R1. Failed runs that never close are R10.
