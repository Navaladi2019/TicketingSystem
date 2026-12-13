# S59 acceptance kit: category fields

Story TICK-1460 · task TICK-1465 (P15-05) · ADR-015 D1–D12.

**Result: PASS** on a fresh stack (images `572d6e6fa77f` (story head after the `main` merge with S76), 2026-12-13), twice in a row; the first run is in `fresh-stack-run.txt`. The Bruno folder `S59` passes too (25 requests, 50 tests).

## What you can now do

A tenant administrator gives a ticket type categories, each with its own fields, through the API (`definition.categories`). A ticket carries only the fields of its category; changing category sets the others aside and brings them back when the ticket returns. The server reads the type back with `categories` and a ready-made `form_schema`. Category fields are off unless the operator sets `NAVA_CATEGORIES_ENABLED=true`; the acceptance stack sets it.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh
sh scripts/acceptance/s59.sh | tee docs/acceptance/S59/fresh-stack-run.txt
```

You should see `PASS` on every line and a closing `s59: PASS`. The same steps are in the Bruno folder `S59` of `docs/acceptance/guide/bruno` (run it with `tools/api-test.sh S59`), except the switch-off half of step 5, which needs a restart of `nava-core`. Both can run twice.

The kit makes its own type, `category_incident` with number prefix `CIN`: S54's kit gives the seeded Incident a plain-text `category`, which cannot become a list of choices.

## The checks

| # | Check | How the kit tests it |
| --- | --- | --- |
| AC1 | Publishing Hardware (Device model required, Serial number) and Software (App name required) answers with the categories and `form_schema` | `POST /entity-types` (or `…/versions` on a second run), then `GET /entity-types/category_incident` |
| AC2 | A Hardware ticket without Device model, and a Software ticket carrying it, are refused with 422 naming the field; correct ones are saved, in one list and one `CIN-` series | `POST /records/category_incident` four times, then the list |
| AC3 | Hardware to Software to Hardware brings Device model back without sending it; while Software, a filter on it does not find the ticket | two `PATCH`es, then `filter[device_model]=X1` |
| AC4 | With Category masked from Alice, she sees no category field in the ticket, the list or the history; filtering is 400 and setting is 422 | an access change with a mask on `category`, then Alice's reads. The mask is removed at the end. |
| AC5 | Two tenants with the same fields and different categories are each checked by their own; with the switch off, publishing categories is 422 `categories_not_enabled` while saves, reads and a publish that omits `categories` still work | tenant B publishes other categories; the script then restarts `nava-core` with `NAVA_CATEGORIES_ENABLED=false`, checks, and restarts it with `true` |

## Known limits

- Tenant B's admin is added with `docs/acceptance/S18/tools/kit.mjs admin-b` and one group sync (the realm has none).
- The access rule the kit publishes names the admin and Alice by user id; it replaces any rule an earlier run left on `category_incident`.
- The audit log and export checks of AC4 read as `auditor@tenant-a` (Alice is no auditor); a positive control as the admin shows the field is there to hide.
