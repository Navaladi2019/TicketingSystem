# Browser canary for field masks (CI-C5)

ADR-013 D5, PLAN-014 contract C4, TICK-1379. The canary checks that a masked field never reaches the
browser, on every console screen, as a role that cannot read it.

## What it checks

`seedCanary(stack)` puts a record on an entity type whose ACL masks `secret` from the masked role. The
record has `secret` = `CANARY-M-<uuid>` and a readable sibling `visible` = `CANARY-V-<uuid>`, and the
canary is also in its history, an audit diff and the export range. `walk(page, canary)` opens every
registered screen as the masked role. A screen fails when:

- `CANARY-M` is in any response body, request, download body, DOM (form values included) or browser
  storage. It is looked for as plain text, JSON `\u`-escaped, URL-encoded (upper- and lower-case hex) and
  base64 (also at byte offsets 1 and 2 of a larger value, such as a JWT segment).
- the key `secret` is in a record-carrying response (`/api/v1/records/...`). It may still be in the
  schema, capabilities and `masked_field`. An audit diff may keep the op's path only with the value
  `{"redacted":"mask"}`, or a `remove` op with no value. A response body the browser cannot read is a violation unless the status is 3xx.
- `CANARY-V` is not on the screen. This is the positive control: a screen that never loaded the record
  cannot pass.

## Registering a screen (every screen task)

Add one `registerScreen` call per screen to `screens.ts`:

```ts
registerScreen(
  "workspace: incident detail",                     // unique name, shown in the violation
  (c) => `/workspace/${c.type}/${c.recordId}`,     // the console path, built from the canary
  async (page, c) => {
    // Do what a user does on this screen: open each tab, expand each panel, download the export.
    // Then wait until the screen has settled, and assert CANARY-V in each part that shows the record
    // (detail, history, audit), so one failed call cannot hide behind another. A failed assertion turns
    // the walk red. The walk also waits for network idle.
    await page.getByRole("tab", { name: "History" }).click()
    await eachShows(page, c, ["history-list"])
  },
)
```

- The screen must render the canary record's data. If it does not show `visible`, the walk fails, so
  open the screen on `c.recordId` (or filter a list down to it).
- Trigger every download the screen offers in `steps`. The walk reads each download body (see Downloads), and the
  steps should require CANARY-V in the file, so an empty export cannot pass.
- A part with copy-id buttons (history and comment rows): call `copyEveryId(page, part)`. It clicks each one and
  requires that it copied a principal id. Check several parts with `eachShows(page, c, parts)`: it checks each part
  on its own and names every part without CANARY-V.
- Each route of `src/routes/router.tsx` needs a screen here, or a one-line reason in `NO_RECORD_ROUTES`
  (`routes.ts`) for a route that loads no record data. Otherwise the spec is red.
- Never weaken a check or skip a screen to get green. A red walk is a mask leak, or a screen that does
  not load the record.

## Fixtures and red-path tests (permanent)

`canary.spec.ts` runs the walk on the production build (`dist`, the bundle nava-core serves) against
`stubCanaryStack(fixture)` (`stub-stack.ts`), which answers as nava-core does for the masked role:

| Test | Fixture | Must be |
|---|---|---|
| the masked role's walk is green | `masked` | green |
| mask removed turns the walk red | `mask removed`: the server returns `secret` | red: `CANARY-M` and the key are found, on every screen that loads the record, and in both export files |
| record not loaded turns the walk red | `record not loaded`: the record is a 404 | red: `CANARY-V` is missing |
| a failed record call alone turns the walk red | `record get fails`: only `GET /records/{type}/{id}` fails; lists, history, comments and audit still load | red: the request view's and the ticket's own check that their details part shows `CANARY-V` |
| every console route has a canary screen or a reason | the route table of `router.tsx` | green; red for a route added with neither (`routes.ts`) |
| a download is unpacked before the leak check | gzip, zip and xlsx bodies | `CANARY-M` found inside; a file that is not UTF-8, gzip or zip is unread |
| the production bundle has no test-only route | `dist/`, and a bundle that holds the marker | `dist/` clean, the marked bundle flagged |

`gaps.spec.ts` holds the harness probes: a leak behind a redirect or a reset, a failed history or comments call,
and three downloads (cut off mid-transfer, binary, a gzip hiding `CANARY-M`). Each must be a violation.

These tests are registered as `Browser` paths in `internal/tenancy/isolation`
(`console_paths.go`). `TestBrowserPathsExist` fails if one is renamed, removed or skipped.

## Registered screens

Every M1 screen is registered in `screens.ts`:

- **Portal (S47):** My requests; the raise form (it is submitted, so the `POST /records` response is read); the
  request view (CANARY-V in the details, the history and the comments, each on its own; every copy-id button in the
  history and comment rows copies a principal id).
- **Workspace (S48, S76):** the queue and its No group view (CANARY-V in the listed ticket's summary); New ticket
  (submitted, then the queue lists CANARY-V again); the ticket (CANARY-V in the details, the conversation and the
  history, each on its own; the copy-id buttons in the conversation and history rows; the details must not name the
  masked field).
- **Admin (S49):** the type's Fields page (CANARY-V in a field title; it reads the schema, not a record); the audit
  log (the canary's record entry, its diff showing CANARY-V and `{"redacted":"mask"}` for `secret`) and the export,
  downloaded as JSON Lines and as CSV, each file holding CANARY-V.
- **Admin (S61):** the type's Categories tab. Like the Fields page it reads the definition, never a record, so the
  "mask removed" red path leaves both out.

## Types with categories (S60)

The Raise form, New ticket and the ticket page are also walked on a type with categories (screens named
`categories: ...`), with the canary in the category field `secret`: once with that field masked, once with the
category masked. `Canary.hidden` lists the field names that must be in no API response and nowhere on the page; the
entity-type response is configuration, as `schema` is, and is exempt. Each variant has its own red path. These run on
the stub stack; the real-stack check of the same masks is `category-stack.spec.ts` (AC5).

The routes that load no record data are listed, each with its reason, in `NO_RECORD_ROUTES` (`routes.ts`): `/`, the
type picker, the types list, new type, edit type and the access page. The drafts routes are not read: that build is
not one nava-core serves.

## The test-only route (retired)

S46's test-only route `/__canary/$type/$id` and the canary build (`vite build --mode canary`, `dist-canary/`) were
removed in TICK-1389. Each check it made is now made by a real screen: the record (request view, ticket), its history
(request view, ticket) and the audit diff (audit log). The walk now runs on the production bundle itself.
`canaryRouteHits` (`bundle.ts`) and `consolebundle.Check` still refuse a bundle that holds `nava-canary-test-route`,
so the route cannot come back unseen.

## Downloads

Each download is read from disk. A gzip body is gunzipped and a zip archive (an xlsx too) is unpacked entry by entry,
nested up to three deep, before the `CANARY-M` check. A download that failed, could not be read, or is not UTF-8,
gzip or zip (stored or deflate entries) is recorded as unread. That is a violation: an unread file is an unchecked
file. Today the export offers JSON Lines and CSV, both text. A new binary format in another container (7z, a PDF)
turns the walk red until `downloadText` learns to read it.

## The real stack

`real-stack.spec.ts` (Playwright projects `canary-stack-chromium`, `canary-stack-firefox` and `canary-stack-webkit`
for the green walk, and `canary-stack-red-<engine>` for the red path, run by the `console_e2e` stack case through
`make console-e2e-stack`) walks every registered screen on the real stack. The red projects depend on all three green
projects. The audit log lists every type in the tenant, so a red path that removes one engine's mask while another
engine's green walk is still on the audit screen would show that walk the first engine's unmasked entries.
`real-stack.ts` is its `CanaryStack`. Through the public API, as tenant A's admin, it publishes the engine's canary
type (`portal_canary`, `portal_canary_firefox` or `portal_canary_webkit`, a new version each run, titled with the run's
canary). It then puts an access policy on the type whose mask hides `secret` from everyone but a separate writer
(`alice@tenant-a.test`), the admin included. The writer is the mask's only reader and writer: the API refuses a mask
writer who cannot read the field (R3) and an id from outside the tenant. As the writer, it creates a record whose
requester is `requester-emea@tenant-a.test`, routed to one of the admin's groups, and changes `visible` and `secret`
(history and audit). It adds a public comment with CANARY-V,
and creates a second record with no group for the No group view. The portal screens are walked as the requester. The
workspace and admin screens, the audit diff and both export bodies are walked as the admin, each signed in through
Keycloak (`walk-all.ts`).

The red path removes the mask with `PUT /entity-types/<type>/access` and requires the walk to turn red on CANARY-M,
for both users and in the export. `test.afterEach` puts the mask back, so a test that timed out cannot leave it off.
Each engine has its own type, so one engine's red path never runs under another engine's green walk. A green walk
that turns red here is a mask leak, not a test to relax.

## Responses the walk cannot read (N4)

Every response is read in a route handler before the page sees it. A request whose own fetch fails is
recorded as unreadable, and so is a response to a request Playwright does not route (every target of a
redirect, 1.65.2) when its `response` event gives no body. A 3xx has no body and is an exception. The
spec has a failed-fetch case and a redirect-leak case through `checkScreen`.

The other exception is a page load that WebKit never finished and the walk opened once more (WebKit 327297,
`e2e/guards/stall.ts`, TICK-1597). The page got nothing from the abandoned request, so its unread body is no violation
and the walk does not wait for it. If the walk did read that body, it is checked, and so is the whole second load.
`e2e/canary-stall-stub.spec.ts` covers both.

What the page sends follows the same rule (TICK-1429). A write (any method but GET, HEAD and OPTIONS) whose body the
browser does not give is a violation, because it was not checked. Routing makes the body visible for every call the
console makes, in all three engines; a Blob or beacon body in WebKit is the known exception. A write with no body at
all looks the same: a screen that needs one has to change `unreadRequest` in `harness.ts`. `gaps.spec.ts` submits the
raise form with `CANARY-M` in it and requires the request to be named.

Each screen starts from `about:blank`, so a previous page's requests still in flight (a sign-in landing's prefetches)
are not answered under the screen's watch. The identity provider's own requests (`/realms/...`, the silent sign-in
on each page load) are passed to the browser as they are: a request the harness re-sends lacks the browser's
Keycloak session cookie in WebKit. Their bodies are still read and checked through the `response` event. The wait
for network idle is bounded at 15 s: a polling page must not hang the walk, and `stop()` still waits for every routed
request.

## Running it

```sh
npm run e2e -w @nava/console     # builds dist, then the stub and canary projects
cd console && npx playwright test --project canary   # canary only, after the build
```

CI runs it in the console job (`make console-e2e`), and the real-stack walk in the `console_e2e` stack case.

## Access change requests (S55, TICK-1429)

`approvals:` screens (the requests list and one request) hold rules and counts about masked fields. The stub serves one
pending request, and the requester's display name carries CANARY-V. Under "mask removed" its bodies carry CANARY-M, so
both screens turn red. They are stub only, like `categories:`: a request on the real stack needs a second admin's
approval path the single seeded admin cannot file. `/admin/settings/two-person` shows one setting, no record, and is in
`NO_RECORD_ROUTES`.

## Workflow runs (S89, TICK-1947)

The `runs:` screen is the run page (`/admin/workflow-runs/$id`). It shows the record's number and title, so it has a
screen and no `NO_RECORD_ROUTES` entry. The stub serves one run whose record title is CANARY-V. Under "mask removed" the
title also holds CANARY-M, and under "record not loaded" the run is a 404. It is stub only, like `categories:` and
`approvals:`: the real canary stack starts no workflow run.

`runs: workflow board (S88)` is the board (`/admin/workflows/$key/board`). Its lists show record numbers and titles, so
it has a screen too: the stub serves one failed run on that same record, with the same two red fixtures.
