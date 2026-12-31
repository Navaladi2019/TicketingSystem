# S37 acceptance kit: choose the AI model for a job, and switch AI on or off

Story TICK-1330 · task TICK-1351 (P13-13) · [ADR-012](../../adr/ADR-012-ai-in-workflows.md) D7.

**Result: PASS**, 2026-12-31, on a fresh stack on a laptop, on this task's branch before its merge into the story branch: 52 of 52 requests and every check of the script. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt). The GitHub workflow `acceptance-s37` repeats it on every pull request into the story branch.

## What you can now do

As an administrator, choose which AI model does the job `triage`: one the installation offers, or one at your own provider. Change it, and the old version is kept. Switch AI on or off, and limit it to one region. Another customer sees none of it. No screen and no AI feature uses it yet.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
make acceptance-s37          # a fresh stack, then every request below
make acceptance-s37-tests    # the tests behind the checks, by name
```

The first command after `dev-ca` **deletes the stack's volumes**. You should see `s37-kit: PASS`, then `s37-tests: PASS`.

**The kit runs once per stack.** A model can't be deleted before story S86 (TICK-1671), and each job has only one. To start again, run `make acceptance-s37` again. With a fresh stack already up, `sh scripts/acceptance/s37.sh` runs the kit alone, in about a minute.

To send the requests by hand, on a fresh stack:

```sh
sh docs/acceptance/guide/tools/seed.sh
node docs/acceptance/S18/tools/kit.mjs admin-b
docker compose run --rm --no-deps nava-groupsync --once
```

Then open `docs/acceptance/guide/bruno` in Bruno (Developer Mode, environment `local`) and run the folder `S37` from its first request. Each request's docs say which check it belongs to.

| The story says | Here | Signs in as |
|---|---|---|
| `acme` | tenant A | `admin@tenant-a.test`; Alice, `alice@tenant-a.test`, is no administrator |
| `globex` | tenant B | `admin@tenant-b.test`, added by the kit |

These are dev-only users of a local stack.

## The checks

| # | Check | Expected | Shown by |
|---|---|---|---|
| 1 | Tenant A sets the installation model `standard` for `triage`, then changes it | `POST` 201, version 1, region `eu-central`. `PUT` with `If-Match: W/"1"` 200, version 2; version 1 is kept. The same `If-Match` again: 412 `version_conflict` | Folder S37 |
| 2 | An address on `10.0.0.5` or `169.254.169.254`, a name that leads to a private address, and the installation model's own address | 422 `ai_model_url_refused`, nothing written | Folder S37 |
| 2 | An address that redirects to a private one | The call is refused, **not the save**: see "Differs from the story" | `TestRedirectNotFollowed`, `TestEgressRedirectToNonPublicRefused` |
| 3 | A model with a key | 422 `secret_store_not_available`, nothing written | Folder S37 |
| 4 | Switch AI on, then off | `PUT` settings 200 each time | Folder S37 |
| 4 | Choosing the model for a run | Refused while AI is off; the version in use once it is on | `TestResolve` |
| 5 | Tenant B's administrator reads and changes tenant A's model | 404 `not_found` | Folder S37 |
| 6 | `GET /api/v1/ai/model-options` | The job, both regions, both models with name and region, the currency. No address | Folder S37 |
| 6 | An unknown region or job | 422 `unknown_region`, `unknown_ai_role`, nothing written | Folder S37 |
| 6 | AI limited to one region, and a model in another region or in none | Refused at the start of a run | `TestResolve` |

After the requests, the kit reads the database: two versions for tenant A, one for tenant B, one audit entry per change, and nothing of the refused requests.

## Isolation check

Tenant B's administrator gets 404 for tenant A's model, to read and to change, and tenant A's gets 404 for tenant B's. Both have a model for the same job. Tenant B's settings stay as they were.

## The stack

- **`deploy/compose/ai/ai.yaml`** is the installation's AI configuration ([operator page](../../operator/ai-models.md)): two regions, the currency, and the models `standard` (with a price) and `large` (without). The kit checks that `nava-core` and `nava-worker` read the same file.
- **`fake-model`** answers for both models. It calls no AI, and only the stack's internal network reaches it. The kit sends it one request from `nava-worker`. It answers only what a script tells it to, so without one it refuses: that is expected. To see an answer:

```sh
docker compose exec -T fake-model sh -c 'printf "%s" "[{\"reply\":{\"text\":\"hello\"}}]" >/tmp/s.json && printf "PUT /fake/script HTTP/1.0\r\nContent-Length: %s\r\n\r\n%s" "$(wc -c </tmp/s.json)" "$(cat /tmp/s.json)" | nc 127.0.0.1 8089'
docker compose exec -T nava-worker wget -q -O - --header 'Content-Type: application/json' \
  --post-data '{"model":"fake-standard","messages":[{"role":"user","content":"hi"}]}' http://fake-model:8089/v1/chat/completions
```

The first prints `204 No Content`, the second an answer with `"content":"hello"`.

## Where it runs

- **GitHub workflow `acceptance-s37`:** both make targets, on pull requests into the story branch. On pull requests into `main`, only when the kit or its workflow changes.
- **Stack case `s37_ai_models`** (`deploy/compose/test/cases`): the kit alone, in the full tier of the `ci` workflow.

## Differs from the story

Check 2 says that an address which redirects to a private one gives 422. Saving sends no request to the address, so a redirect can't be seen then. The refusal comes when the model is called: no redirect is followed.

## Not included

- Keys of a customer's own provider, and deleting a model: S86 (TICK-1662).
- The screen: TICK-1872. The first AI job that calls a model: S38.
