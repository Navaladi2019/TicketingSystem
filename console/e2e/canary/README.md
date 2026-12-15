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
    await expect(page.getByTestId("history-list")).toBeVisible()
  },
)
```

- The screen must render the canary record's data. If it does not show `visible`, the walk fails, so
  open the screen on `c.recordId` (or filter a list down to it).
- Trigger every download the screen offers in `steps`. The walk reads each download body.
- Never weaken a check or skip a screen to get green. A red walk is a mask leak, or a screen that does
  not load the record.

## Fixtures and red-path tests (permanent)

`canary.spec.ts` runs the walk against `stubCanaryStack(fixture)` (`stub-stack.ts`), which answers as
nava-core does for the masked role:

| Test | Fixture | Must be |
|---|---|---|
| the masked role's walk is green | `masked` | green |
| mask removed turns the walk red | `mask removed`: the server returns `secret` | red: `CANARY-M` and the key are found |
| record not loaded turns the walk red | `record not loaded`: the record is a 404 | red: `CANARY-V` is missing |
| a failed record call alone turns the walk red | `record get fails`: only `GET /records/{type}/{id}` fails; history and audit still load | red: the screen's own check that `canary-record` shows `CANARY-V` |
| the production bundle has no test-only route | `dist/` and `dist-canary/` | `dist/` clean, `dist-canary/` flagged |

These tests are registered as `Browser` paths in `internal/tenancy/isolation`
(`console_paths.go`). `TestBrowserPathsExist` fails if one is renamed, removed or skipped.

## Registered screens

The portal screens (S47) are registered in `screens.ts`: My requests, the raise form (it is submitted, so
the `POST /records` response is read), and the request view (CANARY-V in the record, the history and the
comments, each on its own). The workspace screens (S48) are the queue (CANARY-V in the listed ticket's
summary) and New ticket (the form is submitted, so the `POST /records` response is read, then the queue
lists CANARY-V again) and the ticket (CANARY-V in the details, the conversation and the history, each on
its own; the details must not name the masked field). The type picker (`/portal/raise`) is left out on purpose: it lists type names
and carries no record data, so it cannot show CANARY-V, and the walk's positive control would fail it.

## Types with categories (S60)

The Raise form, New ticket and the ticket page are also walked on a type with categories (screens named
`categories: ...`), with the canary in the category field `secret`: once with that field masked, once with the
category masked. `Canary.hidden` lists the field names that must be in no API response and nowhere on the page; the
entity-type response is configuration, as `schema` is, and is exempt. Each variant has its own red path. These run on
the stub stack; the real-stack check of the same masks is `category-stack.spec.ts` (AC5).

## The test-only route

The first registered screen is the test-only route `/__canary/$type/$id`
(`src/canary/route.tsx`). It loads the record, its history and its audit entries through `@nava/sdk` and
renders every key and value returned. It exists only in `vite build --mode canary`, which writes to
`dist-canary/`. Every other build compiles `__NAVA_CANARY__` to `false` and drops the route. Two checks
stop it from shipping:

- `canaryRouteHits(dist)` (`bundle.ts`), in the spec above.
- `consolebundle.Check`, which refuses any bundle that holds `nava-canary-test-route`. `task
  console:embed` and nava-core at start-up both run it.

The portal screens (P14-10) are registered here. The test-only route can be retired once real screens
cover the record, history and audit. P14-17 walks the rest of the M1 screens and the export body.

## The real stack

`real-stack.spec.ts` (Playwright project `canary-stack`, Chromium, run by the `console_e2e` stack case through
`make console-e2e-stack`) walks the three portal screens on the real stack (TICK-1470). `real-stack.ts` is its
`CanaryStack`: through the public API, as tenant A's admin, it publishes the type `canary_portal` (a new version
each run, titled with the run's canary), puts an access policy on it that masks `secret` from everyone but the admin,
creates a record whose requester is `requester-emea@tenant-a.test`, changes `visible` and `secret` (history), and adds
a public comment with CANARY-V. The walk then runs as that requester, signed in through Keycloak. The test-only route
is not in the bundle nava-core serves, and the requester has no workspace, so only screens named `portal:` are walked. The red path removes
the mask with `PUT /entity-types/canary_portal/access` and requires the walk to turn red on CANARY-M; the mask is put
back in a `finally`. A green walk that turns red here is a mask leak, not a test to relax. Workspace and admin
screens, the export body, the audit diff and the other two engines stay with TICK-1389.

## Responses the walk cannot read (N4)

Every response is read in a route handler before the page sees it. A request whose own fetch fails is
recorded as unreadable, and so is a response to a request Playwright does not route (every target of a
redirect, 1.65.2) when its `response` event gives no body. A 3xx has no body and is the only exception. The
spec has a failed-fetch case and a redirect-leak case through `checkScreen`.

## Running it

```sh
npm run e2e -w @nava/console     # builds dist and dist-canary, then the stub and canary projects
cd console && npx playwright test --project canary   # canary only, after both builds
```

CI runs it in the widget job's console steps (`make console-test`).
