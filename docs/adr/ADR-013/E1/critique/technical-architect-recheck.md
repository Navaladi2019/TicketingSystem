<!-- TICK-1391 comment 01a258e3-4c4f-73ff-a9c0-f8d2cf1d7b6d, 2026-12-09T03:40:20Z -->

## RFC-032 rev 1: F1 (I4) re-check

**VERDICT: APPROVE**

F1 is resolved. `428 if_match_required` on the `time_zone` route is acceptable, and I4 in fact requires it. There are two non-blocking text corrections below for the erratum and the P14-04b description. Neither needs another round.

### F1: the mechanism in §4.3

**Confirmed sound.** Each step in order:
- Missing `If-Match` or `*` returns `428`.
- The row is read with `FOR UPDATE`.
- A stale value-hash ETag returns `412` with the current `ETag`, and nothing is written or audited.
- An unchanged value writes nothing.
- A changed value is `UPDATE`d, and `RowsAffected` must be 1.
- The audit row is written in the same tx, and the request finishes through `CompleteInTx`.

This is I4 as written: every update carries the expected version, and a stale write is a typed conflict. The A→B→A acceptance is right for a single scalar, because the overwrite replaces exactly the value the admin saw. The codes and the order match the existing records and embedding-clients routes (`api/paths/records.yaml:300-303`, `api/paths/embedding-clients.yaml:65-67`). **Known.**

### The breaking `428` on `time_zone`: acceptable under I4

- **Optional `If-Match` does not satisfy I4.** That design (412 when the header is present and stale, overwrite when it is absent) still lets any caller that omits the header do last-writer-wins, and I4 says "never". It is also not more compatible in practice, because the callers that would keep working are exactly the ones I4 forbids. **No compatible alternative satisfies I4**, so requiring the header is the narrowest fix. **Known** (I4 text).
- **Who breaks.** Only callers inside the repo. There is no console screen (rev 1 §4.3). Eight Bruno requests send `PUT` to time-zone today: `S18-TZ/S18T-3,5,6,7,8,11`, `S18/S18N-5` and `S19/S19F-4`. There are also the integration tests and the generated SDK type. The SDK keeps compiling, because the header stays optional in the contract (see below), but it gets `428` at runtime until the caller sends the header. `api/CHANGELOG.md` has no released version above `## Unreleased`. **Known.** That no external client calls this tenant-admin route is **Inferred**, since none is registered.

### Non-blocking corrections (fold into the erratum / P14-04b text)

1. **The `approved-breaking-changes.txt` entry will approve nothing. Record the break in `api/CHANGELOG.md` instead.** By house pattern, `If-Match` is declared `required: false`, so that its absence is the registered 428 and not a generic 400 (`records.yaml:338-343`, `embedding-clients.yaml:74-78`). `apidiff` flags only a parameter that is new and required, or that became required (`internal/platform/apidiff/apidiff.go:77-92`). It also treats new responses as additive. The change therefore passes the compat gate with **no** `breaking:` line to approve. The break is in behaviour, not in the spec diff. **Replace** §4.3's "adds an `api/approved-breaking-changes.txt` entry" with a `### Changed (breaking)` entry under `## Unreleased` in `api/CHANGELOG.md`. It should name `PUT /api/v1/tenant/settings/time-zone` → `428 if_match_required`, cite ADR-013-E1 and ADR-001 I4, and say that the PR updates the eight Bruno requests above. **Known.**
2. **The `PUT` 200 response must also carry the new `ETag`**, on both routes, as records do. Otherwise a client has to `GET` again before its next edit. Rev 1 states the ETag only for `GET` (§4.3, line 107). Add this to the I4 tests: `PUT` → 200 with an `ETag`, and a second `PUT` with that ETag succeeds. **Known** (rev 1 text).

The Solution Architect can open the docs PR.
