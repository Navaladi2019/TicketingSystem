# Proposal, Solution Architect

Archived from TICK-1333, 2026-12-31T14:01:45Z. The erratum wins where this text differs.

**Yes, AI triage can wait for less: two merges to `main` instead of both stories.** Whole: TICK-1684 and TICK-1691. In part: seven other tasks. Not at all: four. Nothing on your fixed list gets weaker, if Security confirms the six points in section 4.

This takes work out of the chain, but doesn't make 06:30 UTC reachable by itself: S88, S37, S38 and S86 are unfinished, and the accuracy test needs the owner's key.

*Invariants: the project description has none, so that check is incomplete. I checked against ADR-001 I1 to I9.*

## 1. Is your list right?

Almost. Not needed: app keys, sign-in with a key, number formats, ticket operations for apps, approvals for keys. **Four things were missing:**

- **The block on naming apps must reach `main` first, in its own merge.** Today's `nava-core` accepts any live account id in a rule (`internal/authz/explain.go:152`), and its classifier can call naming an app "narrowing". During a rollout, such a server could store a rule that names the agent with no second administrator. This is why S20 blocks and S91 lifts (D-25-2).
- **The worker can't see that an agent is switched off.** TICK-1684 gives `nava_worker` no right on `app_installation`, but CI-N9 says that switching the agent off ends its next read. It needs a read right.
- **The approver must see that the rule names an AI agent.** The rule view has no app name or installer today; ADR-025 D16 requires the installer. So a small part of the API and the screen stays.
- **No route installs an agent.** TICK-1361 only names a function.

| Task | Before TICK-1361 | After S40 |
|---|---|---|
| **1684** tables | **All**, changed as in section 3 | – |
| **1685** key sign-in | The kind `app` in code; the admin check refuses it | Keys, sign-in, scope gate, limits |
| **1686** install API | Install without a key, switch on and off, uninstall, list | Everything about keys |
| **1687** number formats | The block on app ids in rules; `GET /principals` says `app` | Number formats, audit source `plugin` |
| **1688, 1689** kit, handbook | – (S40's kit and handbook cover the agent) | All |
| **1690** approval tables | Lift the block, **for agents only** | The `app_access` request and `used_at` |
| **1691** planner and classifier | **All**, in one PR | – |
| **1692** approval API | `apps[]` on a rule's request, with the agent label | Approvals for keys and scopes; ticket scopes for ordinary apps |
| **1693** ticket operations | Only the staff-path places that the agent's read passes; do this in TICK-1361 | The rest |
| **1694** screens | The view "rule names an app", with the label "AI agent" | The `app_access` views |
| **1695, 1696** kit, handbook | – | All |

**The two merges**
1. **Tables and block:** 1684, the block from 1687, and the kind from 1685. Nothing can be installed yet.
2. **Agents can be installed and named:** 1691, the lift from 1690, and the parts of 1686, 1687 (label), 1692 and 1694. This must be **one** merge. It can go on S40's story branch, which saves a kit and a handbook task.

**Merge 1 needn't wait for S81 or S88 by design.** S85 and TICK-1898 are done. The reason for waiting for S81 was shared access code (D-7A3-2), but S81's task list names none, and S88's branch doesn't touch `internal/authz`. Both do touch migrations or `api/`, so your one-at-a-time rule for those files still decides.

## 2. Amendment or new order?

**A short erratum to ADR-007-A3, plus the new order in the plans.** ADR-025 and ADR-012-A2 keep every decision.

- **Why an erratum:** ADR-007-A3 says that S40 starts after S20 and S91, and that was a CTO ruling. The erratum says "after the agent part of both" and records section 3, which also changes the tables in RFC-048 §6.
- **Who:** I write it (I assume the number ADR-007-E4), the Technical Architect critiques it, and **the CTO has to agree to the new order**.
- **What waits for it:** merge 2. TICK-1684 can start once Security and the Postgres & Data Modeling Specialist agree to section 3, because its tables come first in either order.
- S34 (webhooks) still waits for all of S20 and S91.

## 3. How is an installation marked as an agent?

**With a column `kind`, plus `agent_key`, both in TICK-1684.** The account's kind stays `app`.

| Where | Rule |
|---|---|
| `app_installation.kind` | `text NOT NULL DEFAULT 'app'`, `app` or `agent`; no UPDATE right for anyone |
| `app_installation.agent_key` | Filled exactly when `kind = 'agent'`; same format as `agent_version.agent_key`; unique per tenant among installations that aren't uninstalled; no UPDATE right |
| Scopes, by CHECK | `agent`: only `entity_type:read` and `records:read`. `app`: only the two number-format scopes, until TICK-1692 |
| `scoped_token.installation_kind` | Always `'app'`, and part of the foreign key to the installation. **So the database itself refuses a key for an agent** |
| `records_ever` | Moves here from TICK-1690, because it must ship with the first ticket scope |
| `nava_worker` | SELECT on `tenant_id, id, principal_id, kind, agent_key, scopes, state`, under the tenant policy. Nothing on `scoped_token` |

- **Finding the agent:** a run looks up `agent_run.agent_key`, and checks before every read that the installation is `enabled`. No installation or a disabled one: no read, and the step takes `on_error`.
- **Install:** a separate route, `/api/v1/agent-installations`, which takes only `agent_key`. The server sets the name and scopes. It keeps S20's checks: a tenant administrator who is a person, not through a host application, at most 50 installations, one audit entry. It refuses an `agent_key` without an `agent_version` row, so it needs S37.
- **Rejected:** marking it by a naming pattern in `app_key` (nothing enforces it), or a new account kind (ADR-007-A3 rejected that).

## 4. What Security has to confirm

1. The two merges, and that the block is in the database as well as in the code.
2. The block is lifted for agents only; ordinary apps stay blocked until TICK-1692.
3. An agent gets `records:read` at install from one administrator. No rule names it yet, so it reads nothing, like an app's first key in D16.
4. The new read right for `nava_worker`.
5. For an agent, the approver sees its name, the label "AI agent" and who installed it. The two key lists are empty, because it can't have keys.
6. The list of staff-path places that the agent's read passes, reviewed in TICK-1361.

**Unchanged, but worth knowing:** a ticket type's *first* access version needs no second administrator, even if it names an agent, and a customer can switch the two-administrator rule off (ADR-025, "Risks and residuals"). Both hold in the full S20 and S91 too.

## Next

- **You:** get the CTO's yes to the new order, and answers from Security (section 4) and the Postgres specialist (section 3). Then put both merges into the task texts.
- **Me:** the erratum, once the CTO agrees.

RESULT: DONE
