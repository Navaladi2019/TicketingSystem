# S60 acceptance kit: category-driven forms

Story TICK-1456 · task TICK-1467 (P15-07) · ADR-015 D4, D5, D11 · CI-C5, CI-C8.

**Result (2026-12-16): PASS, all six criteria, on fresh stacks.**

| Run | Product code | Result | Log |
| --- | --- | --- | --- |
| AC1 to AC5 and isolation, Chromium | story branch at `1f0913217` | 6 of 6, canary walk 28 of 28 | `fresh-stack-run.txt` |
| AC6, Chromium, Firefox and WebKit | the same images, volumes deleted again | 12 of 12 | `widget-run.txt` |

The images carry the tag `aabf65525e78`: `1f0913217` plus this kit's own scripts and tests. Later commits changed only kit files and the handbook. AC1 to AC5 also run in three engines in GitHub Actions (`console_e2e` stack case, full runs).

**An earlier run failed once.** On the story branch at `22e26a507`, AC1 to AC5 passed and the canary walk had 27 of 28: "the masked role's walk is green" did not find the New ticket form within 5 s. It was not a leak. The trace shows that sign-in alone took longer than 5 s, with two test workers on a host that also ran the stack. The same test then passed 3 of 3 alone, and the kit now runs the walk with one worker.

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
sh scripts/acceptance/s60-widget.sh | tee docs/acceptance/S60/widget-run.txt
```

You should see `s60: PASS` and `s60-widget: PASS`. Screenshots go to `evidence/`. The image build takes 10 to 20 minutes, `s60.sh` about 8 and `s60-widget.sh` about 3. `s60-widget.sh` runs once per fresh stack and needs port 5174 free.

**The embedded form by hand,** after `s60-widget.sh`:

1. `PLATFORM_URL=http://localhost:18080 CONFIG=.s26-kit/host-config.json PORT=5174 node examples/host-app/server.mjs`
2. Open `http://localhost:5174`, choose **Sign in to Kit A** and sign in as `agent@kit-a.test` (the password is in `.s26-kit/kit-tenants.jsonl`).
3. Change the end of the address to `#view=create&entity=incident_by_category`. Changing only the part after `#` keeps you signed in.
4. Pick Hardware: "Device model" appears. Pick Software: it goes, and "App name" appears. Pick Hardware, fill in both fields and choose **Create**: you see "Created IBC…".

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
| AC6 | The embedded create form on the S26 sample host shows "Device model" for Hardware and hides it for Software, and a Hardware ticket saves | `widget/e2e/kit/s60.spec.ts`, run by `scripts/acceptance/s60-widget.sh` |
| Isolation | Tenant B has no such type | `category-stack.spec.ts`: tenant B's `bob` gets 404 for the type and no form in the portal |

## AC6: what the embedded-form run does

`s60-widget.sh` restarts nava-core with S26's `NAVA_ENV=dev` file, so a tenant may allow `http://localhost:5174`; S26's README lists everything that changes. It then sets up S26's tenants and host app, and publishes two types on **Kit A**, because the seeded tenants cannot sign in through a host page:

- `incident_by_category`: the same definition as the seed above. Kit A's agent may read and set every field.
- `incident_category_ro`: the agent may read Category but not set it.

| Check, in each engine | Screenshot (Chromium) |
| --- | --- |
| Hardware shows "Device model"; Software hides it and shows "App name" | `ac6-embedded-hardware.png`, `ac6-embedded-software.png` |
| A Hardware ticket saves, and the stored ticket has the device model | `ac6-embedded-saved.png` |
| Hardware without "Device model": the server's 422 shows on that field | `ac6-embedded-required.png` |
| A device model typed, then hidden by Software, is not sent or stored | |
| Category readable but not settable: no category field is shown or sent, and the ticket saves (PR #1328) | `ac6-embedded-category-not-settable.png` |

## Evidence

In `evidence/`: `journey-1` to `journey-5` (AC1, AC2, AC4), `ac1-*` and `ac3-*` (portal), `ac5-*` (masked users), `isolation-tenant-b.png`, and `ac6-*`.

## Not included

- The admin screen for setting up categories: S61 (TICK-1471).
- Hiding a layout section whose fields are all hidden: TICK-1428.

## Known limits

- The embedded form does not mark a category's required field with "(required)" as the portal and workspace do. TICK-1467 planned it so: the server's error shows on the field instead.
- If a category requires a field type the form cannot draw, the ticket cannot be saved and the message is misleading. Only a category set up through the API can cause it; it is on TICK-1472.
- No browser test opens New ticket or the ticket page on the real stack as a user with a masked category. The stub canary walk and the server tests cover those pages; the Security & Multi-Tenancy Reviewer accepted this on TICK-1456.
