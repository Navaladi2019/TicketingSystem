# S80 acceptance kit: actions on a record type

Story TICK-1569 · task TICK-1647 (P19-14, P19-16) · ADR-019-A3.

**Result: PASS on 2026-12-30,** for the kit as it was before the review of TICK-1647 added checks to steps 1, 3 and 5 and to the contract example. The result with those checks replaces this one after its run. Both runs on one fresh stack passed, and so did the Bruno folder: 47 of 47 requests, 128 of 128 tests. GitHub Actions [run 52660476132](https://github.com/Navaladi2019/TicketingSystem/actions/runs/52660476132) at commit `504f348003e`. The transcripts are [fresh-stack-run.txt](fresh-stack-run.txt) and [bruno-run.txt](bruno-run.txt).

The transcripts name the images `bc69280d20f3`: that is GitHub's test merge of the pull request into its base branch. Values like `secret-88392c65` are test inputs the kit makes up, not credentials.

## What you can now do

An administrator writes down the named actions people may take on one kind of record, such as "Assign to person" on an incident. People run those actions, and each run changes the record in one step. "Assign to team" and "Assign to person" are ready on incidents, requests and changes. Every record lists its decisions: who ran which action, with which inputs. An input that filled a field you can't see is hidden from you. There is no screen for this yet: the kit uses API requests.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
make acceptance-s80
```

This **deletes the stack's volumes**, brings up a fresh stack, runs `scripts/acceptance/s80.sh` twice on it and then the Bruno folder `S80` once. You should see `PASS` on every line, `s80-kit: PASS (both runs)` and `s80-bruno: PASS`. With a stack already up, `sh scripts/acceptance/s80.sh` runs the kit once. The GitHub workflow `acceptance-s80` runs the same target and uploads both transcripts as the artifact `s80-acceptance-transcripts`.

The kit signs in as tenant A's admin, Alice (service desk), two requesters, and tenant B's admin. Its setup makes a second team in Keycloak, `/s80-team`, and puts Alice in it, so that check 1 can move an incident from one of her teams to the other. The team stays on the stack.

## The checks

| # | Check | How the kit tests it |
|---|---|---|
| Command | `nava-onboard reconcile-default-actions` gives incident, request and change their actions. A second run changes nothing, and neither does one after the administrator removed the actions | The counts on the command's last log line, and a hash of every stored document before and after |
| 1 | An incident is with Alice's other team, `/s80-team`. She runs "Assign to person" for the service desk and herself: 200, team and person change in one save, with one history entry that has both fields. The same request with the same `Idempotency-Key` changes nothing. A person outside the team is 422. "Assign to team" then moves it back and clears the person | The requests, then the incident's version, fields and history |
| 2 | The admin publishes one more action. A trial run gives the same answer and stores nothing. A field, state, team or person that tenant A lacks, tenant B's included, is 422 at its line. A second admin gets 412, a user who isn't an admin 403 | `PUT /entity-types/incident/actions`, with the hash of the stored documents before and after |
| 3 | An action on a record you can read but not write is 403, on one you can't read 404. Conditions that fail are 422 with a fixed message. Conditions on a field hidden from you give the same 422, whatever the field holds: the two answers are equal except for the request id | A type of its own, whose `note` only the admin sees, and two records with different notes |
| 4 | The admin and Alice read the same decisions: the input that set `note` is hidden from Alice. The audit list and the export hide every input, for the admin too | `GET /records/{type}/{id}/decisions`, `/audit/entries` and `/audit/entries:export` |
| 5 | An action starts a workflow. Its change starts a second one, whose own change would start it again. That start is refused, with one `cascade_cycle` entry that names the second workflow and has the `causation_id` of Alice's action | Start rows per workflow, the incident's version, and the entries through `GET /audit/entries?subject_type=cascade_key` and `?subject_type=action_run` |
| Contract | The handbook's example: "Renew contract" sets a new end date and starts a workflow. It is refused on a contract that has ended, which stays as it was and starts no workflow | A trial run, the publish, both runs and the contract's decisions. The transcript has each request and its answer |

## Isolation check

A run of the command for tenant A writes nothing in tenant B. Tenant B's admin gets 404 for tenant A's incident, its decisions and its actions, and tenant B's team and person are refused in tenant A's document.

## Not included

- A screen for actions: the kit uses API requests.
- Workflows that run actions, and rules: S81 and S82.
- What onboarding writes for a new tenant: `TestP306bServiceOnboardSeedsThreeTypesAndActivates` (`internal/db/dbtest`) checks it. The kit's tenants are inserted by `tools/seed.sh`, so the command gives them their actions.

## Known limits

- "Two administrators" in check 2 are one user who publishes twice from the same version: the local stack has one administrator per tenant.
- The kit reads the database for start rows, the stored documents and the id of the `cascade_cycle` entry.
