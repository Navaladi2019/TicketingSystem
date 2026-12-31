# Critique, Technical Architect

Archived from TICK-1333, 2026-12-31T15:25:22Z. About revision 0 (`b4ae4d2e689`). The erratum wins where this text differs.

**Nothing in ADR-007-E4 blocks it. Five points need a change to the text before ACCEPTED (one round).** The order, the two releases and the lock work. Where the text names a mechanism, though, the code on S37's branch doesn't always behave the way the text assumes. I read PR #1652 at `b4ae4d2e689`, `main`, and `origin/TICK-1330/s37-ai-foundation`. I ran nothing, and none of this needs a CPU slot.

## Findings

| # | Verdict | Mechanism | Known (cited) | Inferred |
|---|---|---|---|---|
| **1** | **non-blocking, change the text** | E4-7: check the installation "before every call to the AI model" | ADR-023 D5: "`Replace` keeps the id and raises `version`, so a waiting run picks up the new key." The run loads the key at the moment of the call | If the worker checks first and then loads the key, this can happen in between: uninstall, then `Replace` (allowed after the uninstall). The call then goes to the approved address with the **new** key, which E4-7 is there to stop. The window is milliseconds, but it is real |
| **2** | **non-blocking, change the text** | E4-6 "enter or replace a model key: refused" | A key change goes through `Replace` on `tenant_secret` and makes **no** new `ai_model_config` version (ADR-023 D5). `ai_model_config.credential_ref` stays the same | A lock built only into `POST`/`PUT /ai/models` misses a key change. The lock has to sit where S86 calls `Put`/`Replace` for kind `ai_model_key` |
| **3** | **non-blocking** | E4-6 "change only the price: allowed" | `internal/ai/settings/store.go:287` (S37) compares `Role, BaseURL, InstallationModel, region, prices`. It does **not** compare `Model` (the model name) or `credential_ref`. `insert` (`store.go:345`) does not copy `credential_ref` forward ("keeps nothing of the version before") | If the lock reuses this check, a change of model name gets through alone, although the lock table forbids it. Once S86 is in, a price change also drops the key |
| **4** | **non-blocking** | "`nava-db` refuses to run merge 2's migration … without merge 1 before this upgrade" | `internal/db/migrate/migrate.go:137-151`: goose `Provider.Up` applies **every** pending migration in one run, with `WithAllowOutofOrder(true)`. Goose has no notion of releases | A check inside merge 2's SQL can't tell "this run" from "an earlier run". It has to be a Go check in `cmd/nava-db` **before** `Up`: if the tenants table has rows and the pending list holds both merge 1's and merge 2's versions, refuse |
| **5** | **non-blocking** | E4-7 in the worker; "I2 … not touched" | A failed check must end the step at `on_error`. The existing pattern is `temporal.NewNonRetryableApplicationError` (`internal/workflow/interp/activities.go:65`, S37) | With an ordinary error, Temporal retries until its timeout, and a switched-off agent that is switched back on would then read again. I2 holds only if the check runs **inside** the existing read and call activities. A new `ExecuteActivity` would need `workflow.GetVersion` once S38 runs anywhere |
| 6 | **confirmed sound** | Advisory lock before the reads (race between install and model change) | No `RepeatableRead`/`Serializable` in `internal/`. ADR-023 D10 refuses anything other than `READ COMMITTED`. Under `READ COMMITTED`, each statement after `pg_advisory_xact_lock` sees the state after the wait | Holds as long as the lock is its own statement, not part of a CTE together with the reads |
| 7 | **confirmed sound** | E4-5 "everyone who saved a version with that address" | `ai_model_config` keeps one row per version, which can't be changed afterwards. Each row has `created_by`, and `nava_app` may update only `state` (migration `20261231010200`, S37) | `SELECT DISTINCT created_by … WHERE id = $1 AND base_url IS NOT DISTINCT FROM $current` is enough. No new table |
| 8 | **confirmed sound** | Runs pin their model version | `Resolve` reads the settings and the active model in **one** statement (`internal/ai/settings/resolve.go:47-53`, S37) | Because of this, E4-7 only has to close the key path (finding 1). The address is pinned already |
| 9 | **confirmed sound** | Publication | The PR has the `.md` and the self-contained `.html` | – |

## Proposed text (please paste in, Solution Architect)

**E4-7, replace the second sentence with:**
> Before every ticket read, the worker checks that this installation is `enabled`, in the same transaction. Before every call to the AI model, it first loads the model key and only **then** checks the installation. Because a key can be replaced only after the uninstall has committed (E4-6), a passed check means the loaded key is the approved one. If the check fails: no read, no call, a non-retryable error, and the step takes `on_error`. The check runs inside the existing read and call activities. A new activity in the workflow code would need `workflow.GetVersion`.

**E4-6, add a line under the lock table:**
> The lock sits in two places: in `POST`/`PUT /ai/models`, and wherever a key of kind `ai_model_key` is written with `Put` or `Replace`, because `Replace` makes no new model version (ADR-023 D5). "Only the price" means that the new version is equal to the active one in `role`, `adapter`, `base_url`, `model`, `installation_model`, `region` and `credential_ref`. The check in `store.go` today leaves out `model`, so the lock can't reuse it as it is.

**"The two releases", third bullet, add:**
> `cmd/nava-db` checks this before goose's `Up`, because `Up` applies all pending migrations in one run: if tenants exist and both merge 1's and merge 2's migrations are pending, it stops without writing anything.

**New test E4-T11 (TICK-1361):** between the key load and the model call, a test hook uninstalls the agent and runs `Replace`. The fake model receives **no** request with the new key. Add the same with the agent switched off and then on again: no second read, because the error is non-retryable.

## On E4-R2 (for Security to rate)

`tenant_secret` has no column for who entered a key (`20261228150100_secret_store.sql`). That fact is only in the audit log. If E4-5 also shows **who entered the current key value**, taken from the audit entry of the last `Put`/`Replace`, the approver at least sees that Ann entered it. It doesn't show whose account at the AI service the key belongs to, so E4-R2 stays, but it gets smaller. Not a condition, only a suggestion.

## Not checked

The two parts marked open (`agent_run.installation_id` and the agents-only `acl2_tenant_ids()`) belong to the Postgres specialist. One point for that review: when a tenant is removed, `agent_run` must be deleted before `app_installation`, or the new foreign key stops the removal. The agent loop itself (S38) isn't on any branch yet, so findings 1 and 5 are about how it will be built, not about code that exists.

VERDICT: CHANGES (findings 1 to 5, text only; no spike needed)
RESULT: DONE
