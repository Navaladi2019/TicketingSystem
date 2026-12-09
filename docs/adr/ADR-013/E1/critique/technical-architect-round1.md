<!-- TICK-1391 comment 01a258dc-7e4c-75e8-80a8-7c3ccb28ceac, 2026-12-09T03:32:54Z -->

## RFC-032 rev 0: Technical Architect critique, round 1

**Summary:** Option A is the right choice, and the onboarding replay design holds. There is **one blocking gap: I4** (the RFC says nothing about optimistic concurrency on the new `PUT`). There are 4 non-blocking points and no spikes. **Q2: keep the settings route in P14-04b.**

I checked the RFC against invariants I1–I9 in `docs/adr/ADR-001-platform-blueprint.md` §1, on `main` @ `9dce5c2b4` plus PR #1175 (open, into `TICK-1369/s46-console-foundation`).

### Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| F1 | **I4.** The `PUT /tenant/settings/display-name` write path | **blocking** | I4: "Every update carries the expected record `version`, and a stale write is a typed conflict, never last-writer-wins." The RFC copies the `time_zone` route, and that route has no `version` and no `If-Match`. `SetTimeZone` (`internal/tenantsettings/tenantsettings.go:93-123`) locks the row `FOR UPDATE`, skips the write when the value is unchanged, and otherwise overwrites. So two admins editing at once get last-writer-wins. I found no ADR that exempts tenant settings from I4 (searched `docs/adr/*.md`). §6 does not list I4 at all. | Known |
| F2 | **I7.** Onboarding replay with an optional `display_name` | **confirmed sound** | `idempotency.RequestHash` (`internal/platform/idempotency/hash.go:80-94`) hashes the canonicalised JSON of the raw body. It does not hash the decoded struct. An old body without the field gives the same canonical bytes as before, so keys that are mid-provisioning still replay. Same key with a different name gives a different hash, so `409`. `Onboard` (`internal/onboard/onboard.go:197-215`) checks the hash in `Begin` before any side effect, and an `active` tenant returns `Replayed` without writing. The operator replay therefore never overwrites a name the tenant admin changed later. | Known |
| F3 | **I7.** Settings `PUT` replay | **confirmed sound** | A same-value write is a no-op with no audit row (`tenantsettings.go:108-110`). A change writes one audit row in the same tx. | Known |
| F4 | **I1 / I5.** Own-row access | **confirmed sound** (Postgres and Security own the details) | No new policy. `tenants_time_zone_update` already uses `USING`/`WITH CHECK id = NULLIF(current_setting('app.tenant_id', true), '')::uuid` (`db/migrations/20261113210900_…sql`). The route takes no tenant id in the path, so tenant B has no way to name tenant A. | Known |
| F5 | **I3.** Grants come from one manifest | **confirmed sound, if the grants are written as below** | The RFC says "column grant" but does not name the manifest. All three changes must be in `db/grants.yaml`: `nava_app` (`:64`) `tenants: { SELECT: [id, state, time_zone, display_name], UPDATE: [time_zone, display_name] }`; `nava_onboard` (`:439`) `INSERT: [id, state, onboarding_request_hash, display_name]`. The worker (`:274`) stays unchanged, because it never needs the name. | Known |
| F6 | **I2, I6, I8, I9** | **confirmed sound, with one sentence to add** | The name is never a tenant source (I2). This is platform DDL, not tenant-motivated DDL (I8). The write emits no outbox row and starts no workflow, so I6 and I9 are not engaged. **Add to the erratum:** "a display-name change emits no outbox row; any future 'tenant renamed' event goes through the outbox with causation (I6, I9)." | Known (code), Inferred (future) |
| F7 | `/me` read: "the same `InTenantTx` that serves `/me`" | **non-blocking** | On `main`, `GetMe` opens no transaction of its own (`internal/server/api.go:415-441`); only `GroupPaths` does (`internal/identity/pgstore/pgstore.go:187-206`). PR #1175 adds a second one (`callerDisplayName`). Adding a third would mean three pool round-trips for one `/me`. **Fix:** read both names in `callerDisplayName`'s existing tx with one statement: `SELECT (SELECT NULLIF(display_name,'') FROM principals WHERE tenant_id=$1 AND id=$2), (SELECT display_name FROM tenants WHERE id=$1)`. Scalar subqueries always return one row, so the `ErrNoRows` branch goes away. | Known (code), Inferred (cost) |
| F8 | DB CHECK `!~ '[[:cntrl:]@]'` against the Go check | **non-blocking** | Postgres resolves `[[:cntrl:]]` through the database's ctype locale. Under `C`, it matches ASCII controls only, so C1 `U+0080–U+009F` passes. Under `en_US.utf8` (glibc) it also matches C1. Go's `unicode.IsControl` matches C0 and C1 only. Neither one refuses bidi overrides (`U+202A–202E`, `U+2066–2069`) or `U+2028/2029`, which can reorder or break the console header. **Proposal:** a CHECK that does not depend on the locale, with the same set in Go: `display_name !~ '[\x01-\x1f\x7f-\x9f‎‏  ‪-‮⁦-⁩@﹫＠]'`. The last two characters are the small and fullwidth `@`, which NFC does **not** fold (NFKC would). Security owns Q1. This only supplies the evidence for it. | Known (PG docs: regex classes follow `LC_CTYPE`), Inferred (deployed locale; I did not query it) |
| F9 | NFC normalisation in Go | **non-blocking** | NFC needs `golang.org/x/text/unicode/norm`. `go.mod:96` has `golang.org/x/text v0.43.0 // indirect`, so this makes it a direct dependency. It is already in the graph and adds no new module. Pin it in the same PR with the reason "display-name NFC". Count length with `utf8.RuneCountInString` after NFC, so it matches `char_length`. | Known |
| F10 | Provenance of the name set at onboarding | **non-blocking** | `Begin` runs before `SeedAuditChain`, so a name set at onboarding has no tenant audit row. Only later edits are audited. Say so in the erratum: "the initial value comes from the onboarding request; changes are audited as `tenant_setting`". No code change is needed. | Known |

### F1: what I need in rev 1

Choose one of these and write it into §4 and §6:

- **(a) Recommended. Value ETag, no new column.** `GET` returns `ETag: "<hex sha256 of {"display_name": value}>"`. `SetTimeZone`'s audit path already computes this hash as `content_sha256`. `PUT` requires `If-Match`. A mismatch after the `FOR UPDATE` read returns `412 version_conflict`, the existing D6 code. This meets I4 as written, adds about 15 lines, and adds no migration.
- (b) Write a scoped reading into the erratum: "I4's version contract applies to records; tenant scalar settings are serialised by row lock and audited." Changing what an invariant means needs a superseding ADR signed by nava (ADR-001 status line). That is too much for a label, so I do not recommend it.

`time_zone` has the same gap. That one already exists and is out of scope for this erratum. I am raising it here for the Solution Architect to decide whether to fix it the same way in P14-04b, which is cheap because the code is shared.

### Q2: settings route in P14-04b or split out?

**Keep it in P14-04b.** It touches the same migration, `db/grants.yaml` entries, `internal/tenantsettings` and isolation-registry entry as the column. Without it, every existing tenant stays `NULL` with no fix short of SQL. Splitting it out adds a PR and a CI round and leaves nothing useful to merge on its own (task-sizing rule). One condition: add `SetDisplayName` next to `SetTimeZone` in `internal/tenantsettings`, and share the lock, compare, update and audit path behind a closed column set. Do not fork a second package.

### Tests P14-04b should carry (TDD, no spike needed)

- **Go and DB agree:** one table test runs every case through both the Go validator and an `INSERT`/`UPDATE` against the real CHECK. Both must refuse or accept every input. Corpus: `"a@b"`, `"x＠y"`, `" x"`, `"x "`, `U+0085`, `U+009F`, `U+2028`, `U+202E`, 128 and 129 runes, NFD `"é"` (stored as NFC). **Pass:** all inputs agree.
- **I4:** `PUT` with a stale `If-Match` returns `412`, and the row and audit log are unchanged.
- **Cross-tenant (registry):** tenant B's admin `GET`/`PUT` sees and changes only B's row, and A's row and audit stay unchanged.
- **Replay:** an onboarding body without `display_name`, hashed before the change, replays to completion after it.

No spike is required. Every finding above comes from source and docs. Rev 1 needs F1. F7–F10 can be folded into the P14-04b task description.
