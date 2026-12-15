# S60 acceptance kit: category-driven forms

Story TICK-1456 · task TICK-1467 (P15-07) · ADR-015 D4, D5, D11 · CI-C5, CI-C8.

**Result: not yet run on a fresh stack.** The journey also runs in GitHub Actions (`console_e2e` stack case, full runs).

## What you can now do

In the portal and the workspace, pick a category and the form shows that category's fields: Hardware shows "Device model", Software shows "App name". A required one left empty shows an error on the field. On a saved ticket, changing to a category with a missing required field keeps the new category on screen, with the error on the field; the ticket is saved once it is filled in. Changing back brings the old values back. A field you may not read is not on the page.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
npm ci
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh
sh scripts/acceptance/s60.sh | tee docs/acceptance/S60/fresh-stack-run.txt
```

You should see `PASS` on every line and a closing `s60: PASS`. Screenshots go to `evidence/`.

## The seed

`console/e2e/category/seed.ts` publishes, on tenant A, the type **Incident by category** (`incident_by_category`, prefix `IBC`): Category (hardware, software, network); "Device model" is required for hardware, "App name" for software. S59's `category_incident` is left alone.

| User (password as in the seeded realm) | Use |
| --- | --- |
| `admin@tenant-a.test` | the fulfiller: reads and edits every ticket of the type |
| `requester-emea@tenant-a.test` | raises and edits their own tickets |
| `requester-apac@tenant-a.test` | may not read **Category** |
| `requester-germany@tenant-a.test` | may not read **Device model** |

## The checks

| # | Check | How the kit tests it |
| --- | --- | --- |
| AC1 | Portal and workspace create forms follow the category; keyboard; the change is announced | `category-stack.spec.ts`: portal (keyboard type-ahead in Chromium) and the journey's New ticket |
| AC2 | Hardware without "Device model" is refused on that field, form and API; nothing is saved | the journey's first step, and the API test |
| AC3 | A device model typed, then hidden by Software, is not sent | the portal test reads the POST body |
| AC4 | A saved Hardware ticket to Software and back keeps its device model | the CI-C8 journey |
| AC5 | A user who may not read Category, or "Device model", gets no value, no label on the page, no key in any record response and none in the type's capabilities | the two AC5 tests, and the canary walk. The type's definition (`form_schema`, `categories`) is configuration, as `schema` is, and is not checked: whether a masked user may get it is for the security review |
| AC6 | The widget | not this kit: `make widget-test` |
| Isolation | Tenant B has no such type | `category-stack.spec.ts`: tenant B's `bob` gets 404 for the type and no form in the portal |
