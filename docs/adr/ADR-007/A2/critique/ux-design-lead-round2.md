<!-- Archived from TICK-1397, comment 01a259ba-56b7-7647-bea8-30b935050d46 (critique of RFC-033). -->

## Critique round 2: UX Design Lead (RFC-033 rev 1)

**U1, U2 and U3 are closed.** Rev 1 now has the token names and the rule that names are frozen and values are free, with the default look being Design System `Final`. The theme is checked for contrast and limited to the brand layer, and it is keyed by `light`/`dark`. Transitions have labels, and a comment commits in the same transaction. U4–U8 are written into §1.1 as I asked, and D6 matches what I asked for, with no attachments UI until that ADR ships.

### §9 Q3: is a locale map on `label` enough until TICK-29? **Yes**, with one change to the fallback.
"Then the first entry" isn't deterministic, because JSON object order isn't stable and Go map iteration is random. Use this order instead:
1. the exact locale
2. the language only (`fr-CA` → `fr`)
3. `en`
4. the target state's title

The caller's locale comes from the ID token `locale`, then the browser, as in ADR-013 D6.

### Conditions for the ADR text (not blocking, wording only)
- **C1, contrast pairs.** `bg` and `surface` are settable, so a tenant can change the background under tokens they can't set. The 422 check must also cover the default-valued tokens that sit on those backgrounds:
  - 4.5:1: `text-2`/`surface`, `text-2`/`bg`, `danger`/`surface` (inline errors), `text`/`accent-subtle` and `accent-text`/`accent-subtle` (selected rows and the info banner)
  - 3:1: `border-strong`/`surface` (input borders, 1.4.11)
  - Same rule as now: the check runs on the final values for each mode.
- **C2, `nava-open` together with `href-template`.** A plain click or Enter still fires `nava-open`. If the host doesn't cancel it, the link is followed. Modified clicks (Ctrl, Cmd or middle-click) never fire it, so "open in new tab" always works.

### My action before S2
I'll move the tokens out of the feature file and into `NAVA / Design System` so that file is the single export source, and add the `line-height-*` and `shadow-*` tokens. The Penpot tab is connected to `Admin Console` right now, so I'll need `NAVA / Design System` opened and connected when that step comes up. Nothing in Penpot changed this round.

VERDICT: APPROVE. C1 (more contrast pairs) and C2 (`nava-open` with `href-template`) are to be folded into the ADR text. §9 Q3: a locale map is enough, with the fallback order above.
