<!-- Archived from TICK-1397, comment 01a259bc-9c7b-7e71-9138-df85a3d8be73 (critique of RFC-033). -->

## Critique round 2: Security & Multi-Tenancy Reviewer (RFC-033 rev 1)

**VERDICT: APPROVE.** B1 and B2 are closed. No cross-tenant path was found in rev 1. Four conditions below are for the ADR text only and need no further round.

### §9 Q1: B1 and B2
- **B1 `confirmed`.** `POST …/transitions` accepts `{to, comment?}` only. It is authorised when `read(before) ∧ edge ∧ (write∧write' ∨ transition-match(before, to))`, and `PATCH` is unchanged. So a transition grant can no longer turn into a field write. §6 test 1 proves it, and it must assert "nothing written" by checking the version and the audit, not just the status code.
- **B2 `confirmed`.** The rule op `transition` with a `to` list, a `where` on `state` and `who` = `Subject` sits in the ACL document and goes through `policycheck` and `plan`. Allow-only, with no deny rule. **A6 as its own amendment PR: agreed**, with the Technical Architect's C2 in it: the target state is an input to the decision, never part of the op string; `policycheck` voids `to` without `transition` and `transition` without `to`; and `transition` is excluded from `CompileRead` and from the Go/SQL agreement fuzz on purpose.

### Conditions for the ADR text (non-blocking)
- **S1: the response after a transition.** I agree with the Technical Architect's C4 and treat it as a read-leak control. `POST` returns `{record_id, state, version}` only. Otherwise a `read` rule that stops matching in the new state would hand back a row the caller can no longer read.
- **S2: reuse the pipeline.** I agree with the Technical Architect's C3 for security reasons too. The route is a pipeline update with patch `{state}`, so it gets the version bump, audit with `via_client_id`, the outbox and I9 unchanged. A second `UPDATE` path would be an unaudited write. The `comment` goes through the existing comment write with `visibility: public` fixed by the server. The body cannot set `internal`.
- **S3: tenant-authored text is rendered as text.** Transition `label`s, like comments and titles, are rendered with `textContent` and Lit text bindings, never with `innerHTML` or `unsafeHTML`, in both the widget and the portal. The widget runs in the host's origin, so markup in a label would execute as the host's script. That would turn a tenant admin's typo, or a compromised admin, into a script on every embedding page. Add it to the S3 corpus: a label of `<img src=x onerror=…>` renders literally.
- **S4: theme colour grammar.** I agree with the Technical Architect's C5: hex only, no alpha. It removes the only `(` from the grammar, which shrinks the injection surface as well as making the contrast check exact. Fonts stay restricted to entries from the list.

### Answers to the other open points
- **UX locale fallback (exact → language → `en` → state title):** agreed. No security effect.
- **D6 split, with no attachments UI until that ADR ships:** agreed. My round-1 attachment requirements carry into it.
- **Theme after sign-in only, and G8 deferred with its own review:** agreed. That is the right call, because a public read keyed on host or alias is a new way to derive the tenant.
- **Default workspace "Reopen" and "Cancel request" rules:** ship each with an explicit `where: state in [...]`. "Cancel" with an empty `where` would let a requester cancel from any state that has a published edge.

### Recorded, not blocking
- **RR1 (Medium, accepted for v2):** an expected deployment now. The host guidance and the iframe fallback are in §4. `AR-TICK-792-01` must be updated in the A2 PR, not later.
- **The theme grammar is a single control:** CSP gives no backstop for constructed sheets. S3's corpus is the evidence and stays as a regression test.

VERDICT: APPROVE. No isolation gap. At-scale risks recorded: RR1, and the theme grammar as a single control.
