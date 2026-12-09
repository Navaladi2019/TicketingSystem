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

**Known open item (TICK-1378):** Enter on "Sign out" and "Switch tenant" does nothing until the fix lands (see `docs/acceptance/S46/README.md`, "Known limits").
