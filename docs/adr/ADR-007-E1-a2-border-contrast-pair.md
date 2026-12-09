---
type: adr-erratum
id: ADR-007-E1
title: "Erratum E1 to ADR-007-A2 § Theme: drops the 3:1 pair `border`/`surface`, adds `border-strong`/`bg`, and `border` is decorative only"
status: ACCEPTED
accepted: 2026-12-09
date: 2026-12-09
issue: TICK-1402 (found while exporting the tokens); plan TICK-1398 (PLAN-008-A2)
rfc: none (an erratum; the evidence is the ratio check in docs/adr/ADR-007/E1/)
supersedes: "the 3:1 pair `border`/`surface` in [[ADR-007-A2-requester-widget-v2]] § Theme, Contrast check on PUT"
amends: "[[ADR-007-A2-requester-widget-v2]] § Theme (contrast pairs) and § Token names (usage rule for `color-border`)"
source: UX Design Lead, TICK-1402 comment 01a25a5e-01ca-79a8-a495-e40d2818d476 (ratio table, recommendation)
deciders: "Solution Architect (author; verdict after critique); Technical Architect (critique); UX Design Lead (raised it); CTO (tie-break only if contested)"
---

# ADR-007 erratum E1: the border contrast pair

> **Status: ACCEPTED (2026-12-09).** Technical Architect critique: APPROVE on TICK-1402 (no blocking findings; both nits applied: clearer title and "In plain words", dead code removed from `ratio.py`). Verdict by the Solution Architect; no tie-break was needed.
>
> **Invariants source.** The project description defines no invariants, so the invariant check is **incomplete** against the project. Checked against [[ADR-001-platform-blueprint]] §1 I1–I9: this erratum touches none of them (it changes one design-token contrast rule, no data, no tenancy, no authorisation).

## In plain words

- **Problem:** ADR-007-A2 requires the default and every tenant theme to pass a 3:1 contrast check between the `border` colour and the `surface` colour. Our own `Final` design fails it in both modes (1.28:1 light, 1.30:1 dark). The rule was written as if `border` outlined controls. It does not: `border` draws hairline dividers and card edges, and every control outline already uses `border-strong`.
- **Decision:** in the 3:1 group, drop the pair `border`/`surface` and add `border-strong`/`bg` (`border-strong`/`surface` is already there), and write down that `color-border` is decorative only.
- **Effect:** the check now guards what WCAG 1.4.11 cares about, control boundaries, on both backgrounds a tenant can recolour. The design keeps its light hairlines.

## Decision

| # | Rule |
|---|---|
| **E1-1** | In ADR-007-A2 § Theme, *Contrast check on PUT*, the 3:1 group reads: `focus`/`surface`, `focus`/`bg`, `border-strong`/`surface`, `border-strong`/`bg`. The pair `border`/`surface` is removed. The 4.5:1 group is unchanged. |
| **E1-2** | **`color-border` is decorative only.** It may draw dividers, card and panel edges, and table rules. Any line that identifies a control or its state (inputs, selects, checkboxes, radios, chips, buttons with an outline, dialog edges) uses `color-border-strong`, `color-focus` or `color-danger`. This is a rule of the `@nava/tokens` 1.0 contract, written into the package README by P8A2-02 (TICK-1403). |
| **E1-3** | `color-border` stays on the tenant theme allow-list. It is still bound by the value grammar (hex, no alpha). No contrast check applies to it. `color-border-strong` stays off the allow-list, so a tenant can only move the control-outline contrast by changing `surface` or `bg`, and both of those pairs are checked. |
| **E1-4** | Everything that reads the pair list follows: `contrastPairs` in `@nava/tokens` (`src/contrast.ts`, plan C2), the server check on `PUT …/theme` (P8A2-05), `nava-themecheck` (the release gate), and the admin theme screen's preview (P8A2-10). They share one list, so this is one edit in `@nava/tokens` plus the Go list it generates. |

## Evidence

WCAG 2.x ratios of the `Final` defaults, from the UX draft export (`nava.tokens.DRAFT.json`, TICK-1402), recomputed by the Solution Architect with `docs/adr/ADR-007/E1/ratio.py`:

| Pair | Needs | Light | Dark | Today |
|---|---|---|---|---|
| `border` (#E1E4E8 / #2A2F37) on `surface` | 3 | 1.28 | 1.30 | required, fails |
| `border-strong` (#858C97 / #6B7380) on `surface` | 3 | 3.39 | 3.65 | required, passes |
| `border-strong` on `bg` (#F6F7F9 / #0F1114) | 3 | 3.16 | 3.95 | not checked today; added |

The UX Design Lead confirmed from the Design System file that Text field, Select, Checkbox, Radio, Filter chip and Dialog outline with `border-strong`.

**Why `border-strong`/`bg` is added and not only `border` dropped:** a control can sit straight on the page background, and a tenant can recolour `bg`. Without this pair, a tenant could set a mid-grey `bg` that makes every input outline disappear, and the server would accept it.

## Consequences

- P8A2-01 (TICK-1402) is unblocked on contrast: the defaults pass every pair after E1-1. Its acceptance criterion "every default pair passes" refers to the list as amended here.
- P8A2-02 (TICK-1403) writes `contrastPairs` from E1-1 and the E1-2 usage rule in the package README.
- P8A2-07/08 (TICK-1408, TICK-1409): the widget's `input` part and outlined `button`s fall back to `--nava-color-border-strong`. One widget test checks the computed border colour of the `input` part against that token.
- A2 test 9 ("every failing contrast pair → 422") runs over the amended list.
- No migration, no API shape change, no new risk row. `AR-TICK-1397-01` is unchanged.

## Competitive Gate (ADR-008)

**Result:** N/A. A correction to one contrast rule of the theme check in ADR-007-A2; it moves no competitive axis and adds no tier limit.
1. **Axis moved:** none. ADR-007-A2's X2 claim (tenant branding by configuration) is unchanged.
2. **Pain points:** none new. A tenant theme still gets a typed 422 `theme_contrast` before any write; the check now guards control outlines on both tenant-settable backgrounds.
3. **Measured by:** the ratio check in `docs/adr/ADR-007/E1/` and the Technical Architect's grey sweep on TICK-1402; A2 test 9 runs over the amended list.
4. **Parity:** I1–I9 unchanged (see Invariants).

## Invariants

| | Effect |
|---|---|
| I1–I9 | Not touched. The check stays server-side and fails closed (422 before any write). |

## Options rejected

| Option | Why not |
|---|---|
| Darken `border` to about #959BA4 so it passes 3:1 | Every divider and card edge becomes as heavy as a control outline. That changes the `Final` look the ADR names as the default, to satisfy a rule WCAG 1.4.11 does not ask of decorative lines. |
| Only drop `border`/`surface`, add nothing | Leaves control outlines on the page background unchecked while `bg` is tenant-settable. |
| Take `color-border` off the tenant allow-list | Tenants lose a harmless brand lever (dividers in brand tint). Nothing is gained, because no check depends on it after E1-2. |
| Add `border-strong`/`surface-sunken` too | Light is 3.02:1, so it passes today, but no control is drawn on `surface-sunken` in the boards, and `surface-sunken` is not tenant-settable. Revisit if a control is placed on it. |

## Residuals

None new. If a future component uses `color-border` for a control outline, E1-2 is broken. The widget test in TICK-1408 and design review are the guards.
