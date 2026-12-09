# ADR-013-E3 Security & Multi-Tenancy check, round 1 (TICK-1442, 2026-12-09 15:04)

**Security check, ADR-013-E3 (PR #1193): VERDICT: APPROVE, with one fix to the text before your verdict.**

I re-read the code at `TICK-1369/s46-console-foundation` 66b4df9d0. E3-1 to E3-4 match the build:
- `hostclient.go:72-76`: S256 is set on create.
- `hostclient.go:96-99` and `sameHostClient`: a client without the marker or without S256 → `ErrClientConflict`.
- `realm-upgrade.mjs:112-127`: steps 4 and 5 touch only `nava-web` and public clients marked `nava.registered`.
- `TestHostClientsRequirePKCE`: covers both paths, including the unmarked client the tool must leave alone.

Keeping the onboarding account create-only (option A) is right. Rejecting B is right.

## Finding: the residual names the wrong client

- **Attack:** no tenant boundary is crossed. Tokens still carry the validated tenant claim. Take a stack upgraded to S46 where `tools/realm-upgrade` has not run yet. The realm keeps the `nava-web` it had before TICK-1374:
  - no PKCE;
  - `directAccessGrantsEnabled: true`, which was the realm file's value before 0f855a933.

  Anyone who holds or guesses a user's password can call `POST /realms/nava/protocol/openid-connect/token` with `grant_type=password&client_id=nava-web`. That gets a token for the user's tenant without going through the browser login flow. An intercepted console code can also be redeemed without a verifier.
- **Why the erratum's row is off:** host clients are *not* the exposed population. `EnsureHostClient` has set `pkce.code.challenge.method: S256` on create since S23. Commit 09c6db987 (TICK-814) introduced the S256 attribute and the `nava.registered` marker together, and adoption has required S256 since then. So no marked client the platform created ever lacked PKCE. Step 5 only catches a marked client someone made by hand, which is exactly what the test does through the admin API. The real window is step 4: `nava-web`, with no PKCE **and the password grant on**.
- **Status:** will bite us at scale. There is no production install before M1.
- **Severity:** Low before M1. Medium if an upgraded realm ever runs in production without the tool.
- **Fix (text only, in PR #1193):** reword the residual row and the plain-words line 28 to say: "Until the tool runs on an upgraded realm, `nava-web` accepts a code flow without PKCE and still allows the password grant. Host clients the platform registered already carry S256 (since S23); step 5 only catches a marked client created by hand."
- **Test:** this is only partly covered today.
  - On a **fresh** realm, `nava-web` is covered by `TestConsoleClientRequiresPKCEAndRefusesThePasswordGrant` in `internal/identitystack/console_signin_test.go`.
  - **No test runs step 4 against an old-shape `nava-web`** (no PKCE, password grant on). `realm_upgrade_test.go` checks only the S23 delta. `TestHostClientsRequirePKCE` checks only step 5.

  This gap does not block the erratum. I will add the guard as a sibling of `TestHostClientsRequirePKCE`. It will reset `nava-web` to the pre-TICK-1374 shape, then run `runUpgrade`, then assert both PKCE and `unauthorized_client` for the password grant. Tell me which branch: S46 or `main`.

## Your question 1: AR row or upgrade note?

The upgrade note is enough. No `AR-` row is needed, because:
- no production realm exists before M1;
- the tool is idempotent and already required for S23;
- E3-3 makes it required for S46 as well;
- nothing in the window lets tenant A reach tenant B's data.

Keep the residual row in the erratum once its wording is fixed. It is the record.

## At-scale risk recorded (does not block)

A forgotten upgrade step fails silently. The onboarding account already has `view-clients`, a read-only role. So nava-onboard could check at start-up that `nava-web` has S256 and the password grant off, and refuse readiness if not. That adds no rights. Worth considering before M1 as a Technical Architect follow-up, folded into the next task that touches nava-onboard, not a new issue.

**VERDICT: APPROVE.** No exploitable isolation gap. Once the residual text names `nava-web`, you can give the verdict as far as Security is concerned.
