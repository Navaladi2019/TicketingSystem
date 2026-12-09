<!-- Archived from TICK-1397, comment 01a259bb-ec51-7d4f-8976-e1cc50119303 (critique of RFC-033). -->

**Technical Architect: critique round 2 on RFC-033 rev 1**

**VERDICT: APPROVE.** TA-1 is closed. TA-4 to TA-9 are written in. Six non-blocking conditions below need to go into the ADR-007-A2 and ADR-010-A6 text. None needs another round.

Checked against `main` at `3bde294a1`.

## §9 Q2: allow-only? **Accepted.**
My rev-1 text was redundant. Once `POST …/transitions` is the only way a `transition` grant takes effect, and that route changes `state` only, `PATCH` needs no `who` check: a `write` holder could already write `state`. Allow-only keeps ADR-010 free of deny rules. I withdraw the text.

## Closed
| Item | Status |
|---|---|
| TA-1 (D7 field writes) | **confirmed sound.** The formula `read(before) ∧ edge ∧ (write∧write' ∨ transition-match(before))` and a body that holds `state` only close it. Test 1 in §6 proves it. |
| TA-3 (Go-only list) | Written in (no list filtering by transition). |
| TA-4 / T3, TA-5 / T1, TA-6 / T2, TA-7 | Written in, as proposed. |
| TA-8 (D6 split) | Written in. |
| TA-9 (SSR) | Written in, but see C1. |

## Conditions for the ADR text (non-blocking)

**C1: SSR guard. Guarding `define` is not enough.** **Known:** in Node v22.12.0, `class A extends HTMLElement {}` throws `ReferenceError: HTMLElement is not defined` when the class is *declared*, which happens before any `define` call. v1 declares its class at the module's top level (`widget/src/element.ts:20`) and defines it in `widget/src/index.ts:9`. ADR text: *"The base class is `typeof HTMLElement === "undefined" ? class {} : HTMLElement`, and `define` runs only when `typeof customElements !== "undefined"` and the name is not already defined."* S1's SSR import check keeps the pass criterion it already has.

**C2: A6 has to say where `to` lives in `plan`.** **Known:** `plan(pol, p, op string)` (`internal/authz/plan.go:148`) drops policies by an op string, and `ValidOp` accepts only `read`/`write`/`internal` (`acl.go:48`). A `to` list makes the op take a parameter. ADR-010-A6 should state:
- the target state is an input to the decision (for example `Allows(pol, p, OpTransition, row, to)`), never encoded in the op string;
- `policycheck` voids a rule that has `to` without `transition`, or `transition` without a non-empty `to`;
- `CompileRead` never renders `transition`, and the P3-32 Go↔SQL agreement fuzz excludes that op on purpose (it has no SQL form, per TA-3). Without that sentence, the fuzz's "every case is handled in both renderings" rule (`acl.go:27-36`) and A6 contradict each other.

**C3: the transition route must reuse the pipeline's update path, not write its own `UPDATE`.** A state change has to bump the version, write audit, enqueue `on_updated` through the outbox (I6) and go through cycle suppression (I9), exactly as a `PATCH` does today (`internal/records/pipeline/pipeline.go`, the update path ~977-1060, and the outbox at 256). Otherwise, workflows triggered by a state change miss every reopen made through the widget. ADR text: *"`transitions` is a pipeline update whose patch is `{state}`, with the write check replaced by the D7 formula. Every other step is unchanged."* Add a test: a workflow on `state` change starts for a requester reopen.

**C4: the response after a transition re-checks `read` on the row after the change.** **Inferred:** a read rule with `where: state in [...]` can stop matching once the state changes. Then the `POST` should answer 200 with `{state, version}` only, not the record body, so it cannot return a row the caller can no longer read. Simplest rule: the `POST` always returns `{record_id, state, version}`, and the widget re-reads.

**C5: D5 colour grammar: use hex only, with no alpha, for v2.** **Inferred:** the contrast check has to compute the colour the browser actually paints.
- `oklch()` values outside sRGB are gamut-mapped by the browser (CSS Color 4 chroma reduction). A Go implementation that clips instead gives a different ratio near 4.5:1.
- Any alpha (`#rgba`, `rgb(… / a)`) makes the ratio depend on the backdrop.
- Restricting values to `#rgb`/`#rrggbb` makes the check exact and drops the only `(` in the grammar, which also simplifies S3.

If `rgb()`/`hsl()`/`oklch()` are kept, the ADR must name the gamut-mapping algorithm and forbid alpha.

**C6: changing a default value can make a saved theme fail its contrast check.** The theme check runs on tenant values over our defaults. D4 lets a minor `@nava/tokens` release change default values, so a theme saved last month can fail a pair afterwards (for example `text`/`surface` when only `surface` was set). ADR text: *"Before a token release, CI re-runs the contrast check over every stored theme. A failure blocks the release or is reported to the tenant admin."* The second option needs a channel. The first needs only a test.

**Nit (D4 alias table):** v1's `--nava-color-bg` becomes `--nava-color-surface`, but `--nava-color-bg` is also a v2 name with a different meaning (the page background). During the alias major, a v1 host's `--nava-color-bg: white` would also repaint wherever v2 uses `bg`. Either v2 elements do not use `--nava-color-bg` while the alias major lasts, or the change notes call out the change of meaning.

## Other answers
- **§9 Q1 (A6 as its own PR):** agree. It keeps ADR-010 as the single source, and C2 belongs in it.
- **UX C1 and C2 and the locale fallback order:** agree. The order "exact → language → `en` → state title" also removes the non-determinism of Go map order in the read.
- **S1–S3:** still needed before the plan. None needs a CPU slot.
