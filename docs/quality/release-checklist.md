# Release checklist

Manual checks that run once per release, not on every pull request. Each one says what to do, what passes, and where the result goes. CI covers everything that can run headless. This list holds only what CI cannot.

## Console: screen-reader pass (PLAN-014 D-14-9, ADR-013 D6)

CI runs axe on every console e2e state, plus a keyboard-only journey (CI-C7, `make console-e2e`). axe cannot tell whether a screen reader announces things in an order and wording a person can follow. Once per release, a person does this pass:

| Reader | Browser | Platform |
|---|---|---|
| NVDA (current release) | Firefox and Chrome | Windows |
| VoiceOver | Safari | macOS |

On a fresh stack (`docs/acceptance/S46/README.md`, "Try it"), as `alice@tenant-a.test`, using the keyboard and the reader only:

1. Sign in through Keycloak. The username and password fields and the sign-in button are announced with their labels. An error is read out when it appears.
2. In the console, the landmarks are announced: banner (header), navigation ("Main navigation"), main. The account menu button is read as "<name>, account menu".
3. Open the account menu. Its items are announced as menu items, and arrow keys move between them. Choose "Workspace": the new area's heading is announced.
4. Open a URL that does not exist. The not-found state is announced as a status message with its heading.
5. Sign out in a second tab. Back in the first tab, the signed-out state is announced.
6. Every state of a screen added in this release, as its task lists them (later P14 tasks add rows here).

**Passes when** every step is announced with a clear name and role, the focus is never lost or trapped, and nothing is announced twice. **Record** the reader and browser versions, the date, and each step's result in the release's acceptance notes. A failed step becomes a fix task before the release ships.

## `@nava/tokens` release: stored tenant themes (ADR-007-A2 TA-C6, PLAN-008-A2 D-8A2-10)

A new default colour can leave a theme that a tenant saved while it passed below a contrast pair. CI re-runs the check over the release fixtures (`tokens/test/theme-fixtures.json`, the `tokens` job). CI has no production data, so once per `@nava/tokens` release a person also runs it over a dump of production themes:

1. Dump every stored theme as an operator (`tenant_theme`, one row per tenant that set one) into a JSON array of `{"tenant": "<tenant id>", "theme": <body>}`, where `<body>` is the row's `body`. Keep the file off the repository and delete it afterwards.
2. From the release commit, run `go run ./cmd/nava-themecheck --themes <dump.json>`.

**Passes when** it prints `nava-themecheck: N theme(s) pass` and exits 0. Exit 1 names each failing tenant and pair (never a colour value): the release is blocked and the defaults are fixed, because there is no tenant notification channel. Exception (ADR-007-E2): for `on-accent/accent-hover`, the Technical Lead asks the tenant's admin to set `color-accent-hover`. Exit 2 means the dump could not be read. **Record** the date, the release and the result in the release's acceptance notes.

