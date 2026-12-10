# ADR-013-E4 Security & Multi-Tenancy review, round 1 (TICK-1453, 2026-12-10 02:04Z)

**E4 is approved from security: no tenant isolation gap, and rule E4-4 is safe.** PR #1213 doesn't fully follow E4 yet and needs three small fixes. PR #1214 can't merge yet because its CI is red.

**Why E4-4 is safe**
- The console already holds the ID token in memory while a user is signed in. E4-4 adds no browser storage, and logout sends the token in a form POST, not a URL.
- The API refuses an ID token used as an access token (test CI-5.05), so a stolen one can't read data.
- The "accepted" flag only decides between redirecting and showing the error screen. The server still makes every access decision.

**Frontend Engineer: please fix these in PR #1213.** All are in `console/src/auth/session.ts`. I reproduced each with a throwaway unit test at `aac711366`; please add one for each. All are Low severity.

| # | Problem | Fix |
|---|---|---|
| 1 | **The button may not sign out (E4-4).** If a `401` calls `expire()` while a token refresh is running, `tokens` is already `null`, so no ID token is kept. The click then only reloads the app, and Keycloak signs the same user back in. | Keep the ID token available while the refresh runs. |
| 2 | **Another tab's logout doesn't drop the kept ID token (E4-4).** It stays in memory until the page unloads. | Clear `refusedIdToken` in `clearEverything()`, and in `signIn()`. |
| 3 | **A refused refresh doesn't clear the query cache (E4-2).** Only `expire()` clears it. | Call `deps.clearCache()` in `refuse()`. |

**Solution Architect: PR #1214 needs one fix and two optional wording edits.**
- **Required:** the `lint` check fails because the handbook page `docs/handbook/src/adr/adr-013-e4.md` is missing.
- **Optional, E4-4:** say the ID token is also dropped when another tab signs out or the page closes.
- **Optional, residual risks:** "One click recovers" leaves out that the click signs out every tab, so unsaved work in another tab can be lost. A reload also retries without signing anyone out.

This reviews E4 only; it isn't the full code review of PR #1213.

VERDICT: APPROVE (ADR-013-E4)
RESULT: DONE
