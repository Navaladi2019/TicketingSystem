# S53 acceptance kit: publishing wider access needs a second admin

Story TICK-1417 · task TICK-1422 · design [ADR-012-A1](../../adr/ADR-012-A1-ai-drafted-access-two-person.md).

Tenant `acme` is tenant A of `docs/acceptance/guide/tools/seed.sh`.

| Who | Signs in as | Is |
|---|---|---|
| Alice | `admin@tenant-a.test` / `dev-only-admin-a` | admin, not in HR |
| Bob | `admin2@tenant-a.test` / `dev-only-admin2` | second admin |
| Hanna | `hr@tenant-a.test` / `dev-only-hr` | in `/HR` |
| Carl | `contractor@tenant-a.test` / `dev-only-contractor` | in `/Contractors` |
| Admin B | `admin@tenant-b.test` / `dev-only-admin-b` | admin of tenant B, for the cross-tenant requests |

These are dev-only credentials for a throwaway local stack.

## Run it

From the repository root, on the story branch, in one shell (on Windows, Git Bash), with Docker, Go, make, curl and Node.js:

```sh
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh      # deletes the stack's data and starts it empty
sh docs/acceptance/S53/run-kit.sh         # seeds, then runs the Bruno folder
```

Run `run-kit.sh` once per fresh stack. It adds Bob, Hanna, Carl, the two groups and the admin of tenant B, adds a `salary` property to the `incident` type, turns the two-person rule on (`seed.sh` leaves it off), and runs [`bruno/`](bruno/). To try the requests by hand, open that folder in Bruno (environment `local`) and send them in order.

## The story's steps and the expected answers

| Step | Requests | Expected |
|---|---|---|
| 1. Alice dry-runs "only HR reads Salary", then publishes it | 10, 11 | `narrowing`, no problems; Salary hidden from 0 users before and from everyone but Hanna after. The publish is 200 at once. |
| 2. Alice publishes "Contractors read Incident" | 20, 21 | `409 second_approval_required` with `reasons`; the access version is unchanged. |
| 3. Alice files it; Alice, then Bob, approves | 30 to 36 | 201 `pending`; Alice gets `403 approver_is_requester`; Bob gets 200 with the next version, `published_by` Bob. The audit log has Alice's request and Bob's publish, whose `causation_id` is the request's entry. Carl, who got 404 on Alice's ticket before (06), now reads it (34, 200). The admin of tenant B gets 404 for acme's request (36), the same code as an unknown id. |
| 4. Alice turns the rule off | 40 to 44 | `409 second_approval_required`; she files the setting request, cannot approve it (403), the admin of tenant B cannot approve it (404), Bob approves: `{"enabled": false}`. |
| 5. The explainer, for a rule that reads a field masked from Alice | 50 to 52 | 200 before; after the mask, `400 masked_field` with no decision and no trace. |

**Step 5 uses `requester`, not Salary.** An access rule can test only the fixed columns (`state`, requester, assignee, assignment group), so no rule can read a `salary` property. The default incident rules read the requester, so the kit masks that field from Alice and asks the explainer.

## Operator override

A tenant left with one admin cannot approve anything. The platform operator turns the rule off with `nava-onboard two-person-off --tenant <uuid> --reason "<text>"`; it refuses unless the tenant has exactly one admin who is a person, and writes a platform audit entry. `internal/server/twopersonoff_integration_test.go` covers it.
