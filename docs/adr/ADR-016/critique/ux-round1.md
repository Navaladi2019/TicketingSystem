<!-- TICK-1479 comment 01a260b7-d124-7857-8ad8-06c51dcbb1d9, 2026-12-10T16:09:49Z -->

## UX critique: round 1

**The flow splits cleanly between the customer console and the operator app, but three gaps block approval: console/widget `tenant_suspended` handling (D5, §3), unspecified Reactivate confirmation and reason codes (D4, D8, §5), and the missing Onboard screen in §5 (`S65` / `TICK-1482`).** Based on reading RFC-038, `console/src/`, `widget/src/`, `api/errors.yaml`, `ADR-013`, `ADR-013-E4`, `ADR-004-A3`, `TICK-1482`, and the `Nava Platform — Unified UX` Stitch project; no code or Stitch screens were generated.

### Blocking

**U1 · D5, §3, V3: suspended users in the console see "no access" or "check your connection", and no decision assigns the fix.**
- **What exists today (`console/src/`):**
  - On `/me` `403`, `Shell.tsx:168` renders `NoAccessState` (`states.tsx:99-110`) regardless of `error.code`: *"This account has no access here. / Ask your IT team to add you, or sign in as someone else."* with no retry button.
  - Mid-session, `ApiErrorState` (`states.tsx:187`) renders `ForbiddenState` (*"You don't have access to this"*) inside the active nav shell; `Raise.tsx:69` shows *"The request could not be submitted. Check your connection and submit again."* (`portal.raise.failed`); `RequestView.tsx:108` shows *"The comment was not sent. Try again."*
- **Widget mismatch (§3):** `widget/src/element.ts:85` and `widget/src/views.ts:300` render `problem.detail || problem.title || problem.code`, not `"unavailable"`.
- **Fix:**
  1. Assign the console update explicitly to **S63** (matching §10 V3). On **any** `403` with `code === "tenant_suspended"` (on `/me` or mid-session), clear cached tenant data and show a full-screen `AuthCard` (`SuspendedState`) with fixed text (*"Your organisation's access is suspended. Contact your administrator."* — no reason), a primary **Retry** button (refetches `/me` so recovery after reactivation needs no re-login), and a secondary **"Sign in with another account"** action (so multi-org users are never trapped).
  2. Define `tenant_suspended` in `api/errors.yaml` with that fixed `detail` text, and update §3 to say the widget shows that `detail` (keeping create-form input intact).

**U2 · D4, D8, §5: Reactivate has no confirmation UX and only suspension `reason_code` values.**
- D4 sends `{state, confirm_domain, reason_code, reference?}` for both `suspended` and `active`, with `reason_code ∈ {nonpayment, security, customer_request, other}`. An operator reactivating a paid or cleared customer has no matching reason code, and §5 specifies only `Suspend dialog`.
- **Fix:**
  1. **Suspend (`active → suspended`):** confirmation dialog with plain-word effects (API/widget stop on next request; workflows hold; SLA clocks continue), suspension `reason_code`, optional `reference`, and typed `confirm_domain`.
  2. **Reactivate (`suspended → active`):** confirmation dialog warning that overdue timers/SLA steps fire together at reactivation (R4), reactivation `reason_code` (e.g., `payment_received | incident_resolved | customer_request | other`, or optional), optional `reference`, and **no typed domain** (restoring access must be fast to recover from a wrong suspend; `If-Match` still blocks stale writes). If D4 keeps `confirm_domain` required for reactivate, add the Reactivate dialog to §5 with the exact fields.

**U5 · §5, S65 (`TICK-1482`): the "Onboard tenant" screen is missing from RFC-038.**
- `TICK-1482` depends on this RFC and explicitly requires a Tenants list, an **"Onboard tenant"** form, and inline field errors for `409 domain_claimed`. Section 5 lists only `Customers`, `Customer`, and `Suspend dialog`.
- **Fix:** Add the **Onboard tenant** screen to §5: reachable from `Customers`, supporting optional `display_name` (ADR-013-E1), `admin_email`, `email_domains` (1–20), OIDC/SAML `identity_provider` fields with masked `clientSecret`, a stable client-generated `Idempotency-Key` kept across retries (matching `console/src/portal/Raise.tsx`), and inline field errors for `409 domain_claimed` and `422 invalid_idp_config`.

### Non-blocking

| # | Area | Finding | Proposed change |
|---|---|---|---|
| **U3** | Typed confirmation (D8, §5) | A tenant can own 1–20 domains; D8 accepts any of them, leaving the dialog ambiguous about which string to prompt. Blocking paste on UUID fallback (`no domains`) also breaks accessibility. | Display **one canonical target string** inline in the Suspend dialog (first domain, or tenant ID if none); allow paste, trim whitespace, and validate before enabling confirm. |
| **U4** | Retries & conflicts (D9, §5) | No UX is defined for `412` stale `ETag` when two operators act on the same customer. | Show inline `412` conflict banner (*"Someone else changed this customer's state"*) with **"Reload latest state"**, preserving `reason_code`/`reference` if still valid. |
| **U6** | Operator auth & reload trap (D11, D12 + TA N4) | With no SSO cookie and single-use 30 s TOTP codes, a page reload signs the operator out and can force a 30 s wait. Copying `console/`'s `window.location.reload()` error recovery or `"Go to Workspace"` copy would trap or confuse operators. | Keep refresh tokens in memory for the open tab; warn on `beforeunload` when Onboard/state forms are dirty; never use `window.location.reload()` in error recovery; brand the shell and auth screens **"Nava Operator"** (`Sign in`, `Signed out`, `Session ended`, `No access`). |
| **U7** | Customers list & `provisioning` rows (D2, §5) | D2 sorts `created_at, id` ascending (newest and stuck `provisioning` rows sink to the last page) and matches `domain` **exact only**. §5 also omits tenant ID, `provisioning` age, and invalid-action handling. | Prefer newest-first (`created_at DESC, id DESC`); label the filter **"Exact domain"** (e.g., `acme.example`) with an honest empty-filter state + **"Clear filters"**; use **"Show more"** cursor paging; show copyable tenant ID and `provisioning` age; disable Suspend/Reactivate on `provisioning` rows with *"Finish onboarding before suspending"*. |
| **U8** | Hostile / null `display_name` (ADR-013-E1, Security S6) | Customer-set `display_name` may be `null` or imitate another customer. | Strip controls/bidi via `safeLabel`, render as plain text, show muted `Unnamed customer` when `null`, and keep operator-verified email domains primary beside the name. |
| **U9** | Audit timeline (D10, §5, ADR-004-A3) | Pre-Task-B tenants have 0 `platform_audit_log` rows (R-A3-4), and `actor_system` (`operator:<sub>` / `onboarding`) cannot resolve via `/api/v1/principals`. | Add an empty history state (*"No lifecycle events recorded yet"*); render `actor_system` and `reference` as plain monospace text (never linkified); caption the timestamp time zone (operator local or UTC) with `tabular-nums`. |
| **U10** | Design system & WCAG 2.2 AA | Status badges and muted labels need parity with `@nava/ui` and `--nava-*` tokens. | Pair status colour with text + icon (not colour alone); use `#626976` / `#6B6F7B` for muted text (not `#737784`, which fails 4.5:1 on white); keep ≥ 44 px touch targets and dialog Escape/focus return. |

**Confirmed sound:** Keeping `operator-console/` separate from `console/` (`D11`), no second-operator gate for reversible suspension (`D8`), and keeping `Me.tenant_display_name` absent on `403` before sign-in completes (`D5`).

RESULT: DONE
VERDICT: CHANGES
