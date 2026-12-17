[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d) **APPROVE: ADR-012-E1 (PR [#1344](https://github.com/Navaladi2019/TicketingSystem/pull/1344)) works as written, and nothing blocks it.** I built both rules in a throwaway copy of `728695dab` and ran them on PostgreSQL 16.10. Every refusal in the erratum happened as described, and the existing two-person integration tests still pass. `TestSharedEmail` was not run; two of its cases must change, as you listed.

## Findings

| Mechanism | Verdict | Evidence (all Known) |
|---|---|---|
| Both gaps are real | **confirmed sound** | On `728695dab`, the two security tests fail in all 6 cases. An integration's setting request turned the rule off. |
| E1-1, filing | **confirmed sound** | `acl` and `setting` requests both return `ErrRequesterNotUser`, and no request row is written. |
| E1-1, at approval | **confirmed sound** | A stored request whose requester is an integration returns `ErrApproverNotSeparate`. |
| E1-1 relies on `principals.kind` | **confirmed sound** | Group sync writes `kind` only on insert. If an account's kind changes, sync disables the old row (`internal/groupsync/apply.go`, `applyPrincipals`). |
| E1-2, missing or blank email | **confirmed sound** | All 4 cases in `TestMissingEmailIsNotSeparate` pass with the fix. |
| E1-3, a waiting request recovers | **confirmed sound** | Refused with no email. The same request was approved after I set the address in the database. Sync does write a changed email to an existing row (code read). |
| An integration may still reject | **confirmed sound** | An integration admin with no email rejected a request. |
| "Users cannot clear their own address" | **confirmed sound** | In both realm files, only `admin` can edit `email`. |
| "An integration is refused" covers every program login | **non-blocking** | See edit 1. |

## Two small edits, no second review needed

**1. Say which program logins E1-1 catches.** Group sync marks an account as `integration` only if its client is in `embedding_client_registry`. A service account created by hand in Keycloak is stored as `user` (`filterIntegrations`, same file). E1-2 stops it while it has no email, but not once it has one.

This needs a Keycloak admin, who could just as easily create a second human account, so it adds nothing beyond R1 (Inferred). Suggested text, after "R1 is unchangedâ€¦":

> The same holds for a service account created by hand in Keycloak and not registered as an integration: group sync records it as a `user`, so only the email and login checks apply to it.

**2. Add a test for E1-3.** It is the only decision with no row in the Tests table. Suggested row:

> | A request that waits for an address | Approval is refused while the approver's email is missing. After the email is set, the same request is approved and one version is written |

The Principal Software Engineer can add that test to PR #1307 in the current round. The code is below.

## How I tested
- **Pass criterion:** both security tests and my four extra cases pass with the fix, the security tests fail without it, and the existing two-person tests still pass. All met.
- **Not tested:** HTTP (TICK-1422), a real Keycloak sync, and the full integration suite. CI on #1344 is green; as a docs PR it runs `lint` and `isolation` but not the integration jobs.

<details><summary>Code and rerun steps</summary>

The fix, on `728695dab`:
- `separationSQL` also selects `q.kind`. `checkApprover` returns `ErrApproverNotSeparate` unless it is `user`, after the approver-is-requester check.
- `sharedEmail` returns true if either pointer is nil, and ends with `return x == "" || y == "" || x == y`.
- `CreateChangeRequest` reads `principals.kind` right after `requireAdmin`, and returns `ErrRequesterNotUser` unless it is `user`.

The E1-3 case, using the helpers in `two_person_integration_test.go`:

```go
e := newTPEnv(t)
e.sql(t, "UPDATE principals SET email = NULL WHERE id = $1", e.bob)
r := e.mustFile(t, e.aclInput(e.wider(t), 1))
if _, err := e.approve(t, e.a.id, r.ID, as(e.bob)); !errors.Is(err, authz.ErrApproverNotSeparate) {
	t.Errorf("approve = %v, want ErrApproverNotSeparate", err)
}
e.sql(t, "UPDATE principals SET email = 'bob@second.test' WHERE id = $1", e.bob)
if _, err := e.approve(t, e.a.id, r.ID, as(e.bob)); err != nil {
	t.Errorf("approve after the address is set = %v", err)
}
```

The stored-request case: file as a `user` admin, set that row's `kind` to `integration` as the superuser, then approve as Bob.

Rerun with `5f4f0c664` cherry-picked and `NAVA_TEST_PG_URL` pointing at an empty `postgres:16.10`:

```
go test -tags integration ./internal/server -count=1 -v -run 'TestIntegrationRequester|TestMissingEmail|TestTwoPersonGate|ChangeRequest|TestApprove|TestDecisionWithout'
```

Environment: Go 1.27.5, Docker 29.9.3, Windows 11.
</details>

VERDICT: APPROVE
RESULT: DONE