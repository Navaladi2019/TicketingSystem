---
type: adr-erratum
id: ADR-007-E2
title: "Erratum E2 to ADR-007-A2 § Theme: adds the 4.5:1 pair `on-accent`/`accent-hover`"
status: ACCEPTED
date: 2026-12-17
accepted: 2026-12-17
issue: TICK-1411 (found in the review of PR #1347); story TICK-1401 (S52)
rfc: none (an erratum; the evidence is the ratio check in docs/adr/ADR-007/E2/)
supersedes: none
amends: "[[ADR-007-A2-requester-widget-v2]] § Theme (the 4.5:1 contrast pairs; and, for the new pair only, the repair rule in 'When defaults change'), as already amended by [[ADR-007-E1-a2-border-contrast-pair]]"
source: Technical Lead, TICK-1411 comment 01a2842f-95b8-7a24-99e1-5c51bc138976
deciders: "Solution Architect (author; verdict after critique); Technical Architect (critique); Technical Lead (raised it); CTO (tie-break only if contested)"
---

# ADR-007 erratum E2: button text must stay readable on hover

**What changes:** when a company (a "tenant") saves its own colours for our request portal, we also check that the text on the main buttons is readable while the mouse is over them. If it is not, the colours cannot be saved, and the screen says which two colours clash.
**Why:** today we check the button only at rest. A company that picks a yellow button with black text passes every check, but under the mouse the button turns our standard dark blue, and black on dark blue is hard to read.
**What you'll see when it's done:** on the Portal theme screen, on the Light tab, set the button colour to `#ffd400` (yellow) and its text to `#000000` (black). The screen reports the pair `on-accent/accent-hover` (button text on the button under the mouse) at 2.38:1 and Save stays off until you also pick a lighter hover colour.
**Codes used below:** A ratio such as `2.38:1` = how far apart two colours are in lightness, from 1:1 (the same) to 21:1 (black on white); text needs 4.5:1. `color-` in front of a name = the same colour, as it is written in a saved theme. `ADR-007-A2` = the design of the portal theme. `E1` = the first correction to its list of colour pairs. `on-accent` = the main button's text colour; `accent` = its background; `accent-hover` = its background under the mouse. `S52` / `TICK-1401` = the story that builds the theme screen; `TICK-1411` = that screen's task. `@nava/tokens` = our shared package of named colours and sizes. `nava-themecheck` = the command that re-checks saved themes before a release.

> **Status: ACCEPTED (2026-12-17).** Technical Architect critique: APPROVE on TICK-1411, with no blocking findings. Its two wording fixes (the repair step in E2-5, the release checklist) and its optional numbers (Residuals) are applied. Verdict by the Solution Architect; no tie-break was needed.
>
> **Invariants source.** The project description defines no invariants, so the invariant check is **incomplete** against the project. Checked against [[ADR-001-platform-blueprint]] §1 I1–I9: none is touched.

## Decision

| # | Rule |
|---|---|
| **E2-1** | In ADR-007-A2 § Theme, *Contrast check on PUT*, the 4.5:1 group gains `on-accent`/`accent-hover`, listed directly after `on-accent`/`accent`. The list then has 15 pairs: 11 at 4.5:1 and 4 at 3:1. Nothing else in the list changes. |
| **E2-2** | The check runs on final values, as for every pair: a token the tenant did not set uses our default for that mode. We do not derive a hover colour. A tenant whose button text does not suit our default hover colour sets `color-accent-hover` too. |
| **E2-3** | `contrastPairs` in `@nava/tokens` and the server's Go list change in one PR (`TestPairsMatchTokens` fails otherwise). `nava-themecheck` and the admin screen read those lists and need no logic change. |
| **E2-4** | That PR merges into the S52 story branch before S52 goes to `main`, so no release has the theme screen without this check. |
| **E2-5** | A theme saved earlier through the API keeps being served as it is; we never rewrite a tenant's colours. `nava-themecheck` names it before the next release and blocks that release, as A2 already says. A2's rule "When defaults change" then repairs the failure by changing our default colours, because we have no channel to notify tenants. **E2 amends that repair for this pair only:** do not change our defaults to repair a theme that fails it, because no usable default hover colour suits both our button text and the opposite one (see Evidence). The Technical Lead asks the tenant's admin to set `color-accent-hover`. The release stays blocked until then; if the admin does not act, the Technical Lead takes it to the CTO. |

## Evidence

`docs/adr/ADR-007/E2/ratio.py`, over the defaults on `main`:

| Light theme | 14 pairs (today) | 15 pairs (E2) |
|---|---|---|
| Our defaults (white on `#00479c`: 8.82; dark mode 7.52) | pass | pass |
| `accent` `#ffd400`, `on-accent` `#000000` | **pass** | **fails**: `on-accent`/`accent-hover` 2.38 |
| The same, plus `accent-hover` `#e6bf00` | pass | pass |
| `accent` `#0b5cad`, `on-accent` `#ffffff` (the S50 tests) | pass | pass |
| `accent` `#0f766e` only (the S52 browser tests) | pass | pass |

**Why new defaults cannot repair a saved theme (E2-5).** Our default hover colour must also pass with our own button text. The ratio depends only on lightness, so greys stand for every colour. Greys that reach 4.5:1 with both (Technical Architect's check, recomputed in `ratio.py`, part 6):

| Mode, our button text | Tenant's button text | Default hover that suits both |
|---|---|---|
| Light, `#ffffff` | `#000000` | only `#757575` and `#767676`, a mid-grey for every tenant |
| Light, `#ffffff` | `#111111` | none |
| Dark, `#0f1114` | `#ffffff` | none |

The hover colour is really painted: `ui/src/components/ui/button.tsx` uses `hover:bg-nava-accent-hover` and leaves the text at `on-accent`. WCAG 1.4.3 (text contrast) applies in every state except disabled.

## Consequences

- **Code, one PR into `TICK-1401/s52-branded-portal-actions`:**
  - `tokens/src/contrast.ts` and `internal/tenantsettings/theme/contrast.go`: the pair.
  - `tokens/test/contrast.test.ts` (10 → 11) and `internal/tenantsettings/theme/theme_test.go` (14 → 15): the counts.
  - `console/test/component/theme.test.tsx`: "All 14 contrast pairs pass" becomes 15. This file arrives with PR #1347, so this PR goes second.
  - `docs/quality/release-checklist.md`: after "no tenant notification channel", add "Exception (ADR-007-E2): for `on-accent/accent-hover`, the Technical Lead asks the tenant's admin to set `color-accent-hover`."
- **Tests that must fail first:**
  - Go and TypeScript: the yellow theme above gives exactly one failure, `on-accent/accent-hover`, 2.38; adding `accent-hover` `#e6bf00` gives none.
  - HTTP: `PUT` of the yellow theme returns 422 `theme_contrast` naming that pair, and writes nothing.
- **Admin screen:** the error appears under `color-accent-hover`, because the screen already reports every `on-accent` pair under its background colour.
- **Handbook (TICK-1413):** `system/design-system.md` (pair table, and the line saying the list does not cover hover colours) and `system/tenant-theme.md` (the E2-5 exception under "When our defaults change"). The page for E2 itself is in this PR.
- No migration and no API shape change. The existing 422 body carries the new pair name.

## Competitive Gate (ADR-008)

**Result:** N/A. A correction to one contrast rule of the theme check in ADR-007-A2; it moves no competitive axis and adds no tier limit.
1. **Axis moved:** none. ADR-007-A2's X2 claim (tenant branding by configuration) is unchanged.
2. **Pain points:** none new. A tenant theme still gets a typed 422 `theme_contrast` before any write.
3. **Measured by:** the ratio check in `docs/adr/ADR-007/E2/` and the tests listed under Consequences.
4. **Parity:** I1–I9 unchanged (see Invariants).

## Invariants

| | Effect |
|---|---|
| I1–I9 | Not touched. The check stays on the server and refuses before any write. |

## Options rejected

| Option | Why not |
|---|---|
| Leave it; the list checks colours at rest | S52 promises to catch unreadable button text, and a common brand (dark text on a bright button) fails it. |
| Derive the hover colour from `accent` when the tenant sets none | The painted colour would be one the tenant never chose and the `GET` does not return. It also needs the same mixing rule in Go, TypeScript and CSS. |
| Make the hover keep `accent` when the tenant sets only `accent` | Same hidden rule, and the button loses its hover cue. |
| Warn on the screen but allow saving | The server check is the control; an API caller would never see the warning. |
| Require only 3:1, as for outlines | It is text, so WCAG asks 4.5:1. |

## Residuals

- **Tenants who set a bright `accent` now have to set a hover colour as well.** The screen names the field. This is the cost of E2-2.
- **Outline buttons in dark mode** have a see-through background (`border-strong` at 30%, 50% on hover), which no pair covers. Default text is fine there (11.38 and 8.38). The dimmest grey `color-text` that passes the list would drop to 4.04 and 2.97. No fix now: it needs a body text colour chosen right at the limit, and the remedy is a solid colour in the button component, not a pair. **Trigger:** the first report of it, or the next change to the outline button.
- **`text` on `surface-sunken`** (outline button hover in light mode, hovered rows) has no pair. With the default `accent-subtle`, every theme in the grey sweep (`ratio.py`, part 4) that passes the list is at least 4.81:1 there. A tenant who also sets `accent-subtle` can go lower: 4.12 in light mode (`text` `#767676` with `accent-subtle`, `surface` and `bg` near white) and 3.42 in dark mode. Same trigger as the outline button.
