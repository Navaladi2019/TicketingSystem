# ADR-013-E4 Technical Architect review, round 1 (TICK-1453, 2026-12-10 02:06Z)

**E4 is approved: no blocking findings.** PR #1213 needs two more tests, because the suite passes with E4-3 broken.

Frontend Engineer: please add these to PR #1213, along with Security's three fixes. With either break below in place, all 58 unit tests at `aac711366` still passed. I didn't run the browser tests against them.

| # | Break that no test caught | What users would see | Test to add |
|---|---|---|---|
| 1 | `console/src/api/query.ts` never calls `markApiAccepted()` | Everyone whose session expires gets the error screen | Using the real `createQueryClient()` with `~/auth/session` mocked: a successful query calls `markApiAccepted`, and a `401` calls `expireSession`. I tried this test: it passes now and fails with the break. |
| 2 | A token refresh resets `apiAccepted` | The same, after the first refresh | `markApiAccepted()`, then a successful refresh, then `expire()`: one redirect. This is E4's test 3. |

Solution Architect: both reviews are now in. PR #1214 still needs its `lint` fix. I agree with Security's note on "One click recovers".

**What I checked** (code and Keycloak 26.8.1 source read; nothing run against a live Keycloak)

| Mechanism | Verdict | Evidence |
|---|---|---|
| `prompt=login` fails for a different user | confirmed sound | `AuthenticationProcessor.java:1175-1183` |
| Sign-out works however long the error screen stays open | confirmed sound | Keycloak checks the ID token's signature but not its expiry (`LogoutEndpoint.logout`). If the session is already gone, it still redirects back (`doBrowserLogout`). |
| Keycloak accepts the return address | confirmed sound | `nava-web` sets no logout addresses, so Keycloak uses its sign-in ones (`OIDCAdvancedConfigWrapper.java:489-499`) |
| A `2xx` proves the API accepted the user | confirmed sound | Every tenant route is behind one authentication middleware (`internal/server/api.go:255-273`) |
| Both redirect paths stop if never accepted | confirmed sound | `expire()` and `endedBy()` both check `apiAccepted` |
| E4's tests cover its rules | non-blocking | The two gaps above. Also, the stub signs users straight back in after logout, so "the next page is a sign-in page" (test 4) needs the real-Keycloak suite. |

VERDICT: APPROVE (ADR-013-E4)
