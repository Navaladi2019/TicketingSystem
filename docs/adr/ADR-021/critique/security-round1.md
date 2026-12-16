# Security & Multi-Tenancy Reviewer, round 1

Copied from TICK-1585, 2026-12-16.

**Critique round 1: security and tenant isolation.** The core holds: the directory only routes, and each pod finds the tenant itself. Five things must change first. None is exploitable today, because none of this is built.

I read the code at `0cc197698` and ran one small functional check on a throwaway PostgreSQL 16.10 (0.5 CPU, now removed). It used a cut-down schema, not our migrations. Script and output are attached.

| Part | Verdict |
|---|---|
| **D4** · 512 shards | No security objection |
| **D6** · addresses | CHANGES: S5 only |
| **D1, D2, D3, D7** · pods, directory, move | CHANGES: S1–S4 |

## Blocking

### S1 · High · The move job can open its own gate
- **Attack:** the copy roles reach only a tenant that is being moved. The RFC doesn't say which role marks a tenant as moving. If `nava-move` holds that role too, anyone who takes over the job can mark any customer as `copying` and read all its rows, including the unmasked audit `diff`. In my check, the export role alone saw 0 rows of tenant B; with the marking role as well, it read B's row.
- **B0 makes this worse:** the customer is active, and the job holds its passwords for the whole copy, not just the pause.
- **Also missing:** a role for writing in the old pod. The "save your position" signals and the undo restarts are `outbox` inserts there, but export only reads and import works only on `importing` tenants.
- **Fix:**
  1. Only the operator route (`nava_onboard`) opens a move. It writes the tenant, both pods and an expiry.
  2. A third role, `nava_tenant_move`, can only advance or cancel an open move. It also books the signals and restarts, limited by policy to those two outbox kinds.
  3. The export policy tests the tenant, the move phase **and** `move_expires_at > now()`, so a crashed job's access ends by itself.
  4. `nava-move` never holds the `nava_onboard` password.

### S2 · High · The parameter grant also switches off the guards on tenant state and identity
- **Failing case:** the RFC has the import role write "every table in the copy list", and doesn't say who sets `importing → active`. In my check, a role with the grant, plus `UPDATE` on `tenants`, got past a state-change trigger like the one in ADR-016 D3. The platform audit checks on `tenants`, the organization binding and the email domains are ordinary triggers too, so they would also be skipped.
- **Fix, and my condition for accepting the grant:**
  1. The import role gets nothing on `tenants`, `tenant_identity_binding`, `tenant_email_domain`, `platform_audit_log`, the host-app registry or the move tables.
  2. `nava_onboard` writes the binding and domains in the new pod, from the directory's reserved rows and not from the old pod's copy.
  3. The ADR-016 state trigger is created as `ENABLE ALWAYS`. In my check, that refused the change even with the grant in use.
  4. `db/grants.yaml` learns parameter grants, and the catalogue gate allows exactly one: this role, this parameter, not grantable onward. `TestP510bErasureRoleAndMigratorAssertions` currently requires zero.

### S3 · High · Suspension and moving get in each other's way
- **A move can undo a suspension.** With B0 the customer stays active for the whole copy. An operator suspends it for a break-in, but the new pod's row ends with `importing → active`, so the attacker is let back in.
- **"Skips tenants that aren't `active`" also stops suspended customers.** ADR-016 says audit sealing, purge and group sync continue during a suspension. If the fence refuses them too, people removed from a group while the customer is suspended still have that access at reactivation, until the next sync.
- **The relay's skip list fails open.** Its policy shows only non-active tenants, so a missing policy or row means "send". In my check, the skip list sent everything and an allow list sent nothing.
- **Fix:**
  1. Keep moving separate from `state`, using the Postgres reviewer's `move_phase` column. The fence, relay and purge test only that.
  2. Suspending during the copy works and cancels the move. During the pause it returns 409, and the operator can cancel the move first.
  3. The new pod takes its final `state` from the old pod during the pause.
  4. Relay and purge act only on tenants they can positively see as not moving.

### S4 · High · Writing to the directory is enough to steal sign-in tokens
- **Attack:** §4 says that with a tampered map "no data crosses". That's true for a wrong pod id, but not for a wrong `pod.address`: the router would send customers' live tokens to the attacker, who can replay them for up to 5 minutes. Every pod's onboarding service writes to this database, so one broken-into pod could do this to customers in all pods. D1 promises the opposite.
- **Fix:**
  1. Pod addresses come from the router's deployed configuration, and the directory holds only pod ids. The router checks each pod's certificate.
  2. Each pod gets its own directory login, which may only insert reservations for its own pod. Only the move role changes `tenant_pod`.
  3. Correct the "Map wrong or tampered with" row in §4.

### S5 · Medium · D6 leaves out inbound email
- **Failing case:** ADR-011 gives customers mailbox names on one shared mail domain, and posts all mail to `/in/v1/mail`. Names are unique per database, so customers in two pods could both own `support`. One customer's mail could then reach the other. Customers store these addresses too, so this can't wait.
- **Fix:** use the same per-tenant label, `support@{label}.in.<domain>`. Labels and portal hosts are never given to another tenant, even after deletion.

## B0: copying a customer who is still active

**Acceptable once S1 and S3 are fixed.** I support the Postgres reviewer's change log, with these conditions:
- **Log access:** `SELECT` and `DELETE` for the export role are fine, under its own-tenant policy. If log rows are deleted without being applied, the digest check catches it.
- **Log policies:** one per command, each naming its roles. The test script's catch-all policy would fail the catalogue gate.
- **Log contents:** some keys hold personal data, such as `pending_invite.email`. Empty the log when a move ends or is cancelled, and mark it `skip` in the table list.
- **Erasure:** don't make a legal erasure request wait for a long copy. It should cancel the move, or be logged and applied like any other change.

## Non-blocking

| # | Severity | Point |
|---|---|---|
| N1 | Medium | **Resume rows.** The current `outbox` insert policies don't limit `kind`, so `nava_app` could book `nava.interpreter.resume`, which allows a duplicate start. Limit that kind to the move role. |
| N2 | Medium | **Restores.** The check in §5.5 is a procedure someone can skip. Make services refuse to start until it has passed. It may close tenants, never open them. |
| N3 | Medium | **Router.** Use one strict HTTP parser, no response cache and one retry at most. Remove any tenant or forwarding headers that arrive. Pods accept connections only from the router. |
| N4 | Medium | **Webhook certificate.** Every pod would hold the key for `*.in.<domain>`, so one leaked key can impersonate all customers' webhook addresses. Record it as an accepted risk. |
| N5 | Low | **Stale router.** Once the old copy is deleted, that pod answers 401, not 421, so a router with an old map never reloads. Refresh the map on a timer too. |
| N6 | Low | **Group sync.** Run it in the new pod right after the switch, so removals made during the pause apply at once. |
| N7 | Low | **Copy logins.** Keep both roles off PgBouncer, and let `pg_hba` admit them only from the move job's host. |

## Your questions (§8, question 4)

- **Two roles:** yes, with S1. Reading `diff` and `diff_salt` is acceptable for an open, unexpired move only. ADR-004-A1's check must name this exception.
- **Parameter grant:** yes, with S2.
- **New `tenants` policies:** yes, as the allow list in S3. They show ids and move status across tenants, so they go on ADR-001's A.3 list.
- **7 days for the closed copy:** yes, as a maximum. It isn't a way back, because moving back requires deleting it first. An erasure request in that time must also cover the old copy.
- **R4, forged audit history:** accepted. A compromised job could also fake its own comparison, so have the new pod's normal audit verifier check the chain before step 8.

## Confirmed

- **I2 holds.** The pod looks up the organization in its own database and refuses any tenant that isn't `active` (`internal/identity/pgstore/pgstore.go`).
- **421 reveals nothing,** because it is sent only after the token passes every other check.
- **Restarts can't cross tenants.** The workflow id is built from the row's own `tenant_id` (`internal/relay/dispatch.go:451`), and the import policy fixes that column.
- **Row security still applies with the grant in use,** as the Postgres reviewer's test showed.

## Tests to add to §10

| Test | Must show |
|---|---|
| CI-S1 | With all of `nava-move`'s logins, a tenant with no open move, or an expired one, returns 0 rows on every table |
| CI-S2 | The import login, with triggers off, can't change `tenants`, bindings, domains or the platform audit log |
| CI-S3 | Suspend at each move step: the customer is never `active` in either pod afterwards. Sealing, purge and group sync still run for a suspended customer |
| CI-S4 | One pod's directory login can't change another pod's rows, or any address |
| CI-S5 | The same mailbox name in two pods reaches only its own customer |

**What would change my mind:** for S1, a design where the job's logins can't open a move. For S4, a directory that no pod can write to.

RESULT: DONE
VERDICT: CHANGES
