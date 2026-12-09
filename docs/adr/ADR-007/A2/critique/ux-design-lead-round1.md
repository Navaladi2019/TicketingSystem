<!-- Archived from TICK-1397, comment 01a259a9-1826-7da4-96ab-19d44f63cee0 (critique of RFC-033). -->

## Critique round 1: UX Design Lead (RFC-033 rev 0)

**In short:** the scope matches the requester jobs in my Epic 26 portal boards: follow my requests, raise one, and talk and act on one. The element split is right, and the delivery model can carry our designs. Three things have to be in the ADR before the components can carry the TICK-1367 look and a tenant theme without breaking accessibility. Two of them are D4/D5 contract gaps and one is a copy gap in D7.

**What I checked:** `epic26-ux-spec.md`, the portal frames on TICK-1367, and the live token sets in Penpot (`core` has 31 tokens and `color/light` and `color/dark` have 24 each). I also checked the v1 widget on `main` 3bde294a1 (`widget/src/styles.ts`, `element.ts`).

### Blocking

**U1 `blocking` (D4): name the tokens in the ADR, and freeze names, not values.**
D4 points at `ui/tokens.css`, but that file isn't on `main` yet (ADR-013 isn't built). That means the public contract currently has no list. The names already exist in the Design System, so the ADR should adopt them with one rule: Penpot `a.b-c` becomes CSS `--nava-a-b-c`.
- **Colour (light and dark, 24):** `bg`, `surface`, `surface-sunken`, `text`, `text-2`, `text-3`, `text-inv`, `border`, `border-strong`, `accent`, `accent-hover`, `accent-subtle`, `accent-text`, `on-accent`, `success`, `success-subtle`, `warning`, `warning-subtle`, `warning-border`, `danger`, `danger-hover`, `danger-subtle`, `focus`, `scrim`
- **Core:** `space-4…64`, `radius-sm/md/lg/xl/pill`, `font-size-display…overline`, `font-weight-*`, `font-family-sans`, `border-width-default/focus`, `motion-fast/base/slow`
- **Missing, add before 1.0:** line-heights and elevation (shadows). Today they exist only as frame styling.

The owner called the current boards "AI slop" on TICK-1367 at 07:05 today, so the visuals will change. The ADR should say that the **default look is NAVA / Design System `Final`**, not "the TICK-1367 Iteration 1 designs". It should also say that a value change is a minor version of `@nava/tokens` and that renaming or removing a name is a major version. Otherwise the redesign either breaks the contract or gets blocked by it.

Two smaller items fold into U1:
- The v1 alias map should be written down: `bg`→`color-surface`, `text`→`color-text`, `muted`→`color-text-2`, `error`→`color-danger`, `radius`→`radius-md`, `spacing`→`space-8`, `font-family`→`font-family-sans`. I agree that aliases for one major version is enough (§7 Q4).
- The Design System tokens currently live as local tokens in a feature file. Before S2, I'll move them into `NAVA / Design System` so that file is the single export source.

**U2 `blocking` (D5): the theme grammar must also enforce contrast, not only safety.**
A tenant who sets `accent: #FFD400` with the default `on-accent: #FFFFFF` gets a primary button at about 1.4:1. That fails WCAG 1.4.3 on every page of the hosted portal, and it's our product. Fix:
- **Allow-list (brand layer only):** `color-accent`, `accent-hover`, `accent-subtle`, `accent-text`, `on-accent`, `focus`, `bg`, `surface`, `text`, `border`, `radius-sm/md/lg`, and `font-family-sans` from the list.
- **Not settable:** `success`/`warning`/`danger` (these carry meaning), spacing, font sizes, motion. Changing them breaks layout and the reduced-motion rules, and gives no brand value.
- **Body keyed by mode** (`light`, `dark`). A theme without `dark` leaves the dark mode at our defaults. It never mixes the tenant's light values into dark mode.
- **On `PUT`, the server checks these pairs and returns 422 `theme_contrast` with the pair name and its ratio:**
  - 4.5:1: `on-accent`/`accent`, `accent-text`/`surface`, `accent-text`/`bg`, `text`/`surface`, `text`/`bg`
  - 3:1: `focus`/`surface`, `focus`/`bg`, `border`/`surface` (1.4.11)
- The admin theme screen previews and checks the same pairs on the client before save. I'll design that screen on the Admin Console file once the ADR is accepted.

**U3 `blocking` (D7): a transition needs an action label, not only a target state.**
Under Security N1, `GET …/transitions` returns target states only. The widget can then only render "Move to In progress", which is wrong copy for a requester who wants to **Reopen** or **Cancel request**. Add an optional, translatable `label` (verb phrase) per transition on the **state model**. It is presentation, not authorisation, so it stays out of Security B2's ACL rule. The read returns `{to, label}`, and without a label the button falls back to the target state's title.

I support Security B1's dedicated `POST …/transitions {to, comment?}`. Reopen must ask "What still needs fixing?", and doing the comment and the transition in one write removes the partial-failure state I had to design for Resolve ("Reply sent; ticket not resolved. Retry."). The comment should go in the same transaction.

### Non-blocking

**U4 (D2, answers §7 Q3): keep one `<nava-request>`.** Don't split comments and history into separate elements. In the portal design, Request is one job: a single activity timeline (public comments and public changes), the composer, Details and the actions. After a reopen or a comment, the timeline and the status have to refresh together, and focus has to move inside one shadow root (after Send, focus returns to the composer and the new entry is announced). Split elements would push that syncing onto every tenant. Tenants who want a different composition already have the SDK tier. The three page-level elements, `<nava-my-requests>`, `<nava-raise>` and `<nava-request>`, map one-to-one to the boards.

**U5 (D2/D9): elements must never navigate.**
- v1 events are only `nava-created` and `nava-error`.
- Add a cancelable `nava-open` with detail `{entity, record_id}` when a My requests row is activated (click or Enter). The host routes.
- `nava-created` should carry the same detail, so the host can show its "Request sent" toast on the request page.
- Rows stay real links if the host sets `href-template` (for example `/support/{record_id}`), so middle-click and "open in new tab" work. Without it they are buttons.
- The "Choose type" step stays with the host because `entity` is required. That matches gap G4.
- Detail shapes follow Security's D1 condition (ids and state only).

**U6 (D9): the `::part()` list must be designed now, with states as part names.** `::part()` cannot reach descendants or attribute states. A tenant can't write `::part(input)[aria-invalid]` or `::part(row) .meta`. v1's 16 generic parts (`root`, `field`, `json`, `button`…) aren't enough for the portal design. Proposed v2 set:
- `header`, `title`
- `list`, `row`, `row-title`, `row-meta`
- `status` + `status-open` / `status-closed`
- `empty`, `skeleton`, `banner`, `error-summary`
- `field`, `label`, `hint`, `input` + `invalid`, `field-error`
- `button` + `primary` / `secondary` / `ghost` / `danger`
- `timeline`, `entry` + `comment` / `change`, `entry-author`, `entry-time`
- `composer`, `details`, `details-row`, `actions`, `attachment`

Pseudo-classes still work on parts (`:hover`, `:focus-visible`, `:disabled`). The status colour has only two tones, open and closed, because tenant states have no category. That's acceptable for v2: colour plus dot plus word, so colour is never the only signal.

**U7: v2 requester elements must not use the `json` part.** Object fields such as the address group (the owner's question on TICK-1367) render as a labelled `fieldset` of sub-fields, through `forms-core`, the same way the hosted portal does.

**U8: layout and defaults that a host page changes.**
- **Container queries, not viewport media.** `<nava-request>` drops from two columns (conversation plus Details) to one column below a 640px container width.
- **Font:** the widget's default `font-family-sans` is `inherit`, not Inter. Inter isn't on the host page, and loading it would mean a remote font or a CSP change. The hosted portal keeps Inter, self-hosted.
- **Colour scheme:** the widget doesn't switch on `prefers-color-scheme` by itself. A light host page with a dark widget is worse than no dark mode. The host opts in by applying the dark token values.
- **Focus ring:** it uses `--nava-color-focus` (2px, offset 3px). v1 uses `color-text`.
- **Feedback stays inline:** the elements show inline `role=status` feedback, not floating toasts, so they never compete with the host's own toasts.

**U9 (D5, Security Q1):** a theme or logo before sign-in is gap G8 in my spec. D5 doesn't need to solve it. If Security accepts the unauthenticated read, the login page applies the theme. If not, it stays on our defaults, which works.

### D6 split into its own ADR: **agree**
One condition: A2 must not wait for it. Until that ADR ships, `<nava-raise>` and `<nava-request>` render with no attachments section at all: no disabled control and no "coming soon". I'll design the attachment row, drop zone and scan-pending state when that ADR is in critique.

VERDICT: CHANGES. U1 (token names in the ADR; names frozen, values free for the redesign), U2 (contrast-checked theme with a brand-layer allow-list) and U3 (transition `label`). U4–U9 are non-blocking. §7 Q3: one `<nava-request>`. §7 Q4: one major version of aliases is enough. D6: agree to split it.
