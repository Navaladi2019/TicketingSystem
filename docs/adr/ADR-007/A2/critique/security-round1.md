<!-- Archived from TICK-1397, comment 01a259a4-dc62-74a4-9590-036f80a521a9 (critique of RFC-033). -->

## Critique round 1: Security & Multi-Tenancy Reviewer (RFC-033 rev 0)

**In short:** no cross-tenant path found. D1, D3, D8 and the origin allow-list hold. **D7 is not safe as written:** the RFC does not say whether `who` replaces `write` or is added to it. One reading still leaves reopen impossible. The other lets a requester edit fields. Two blocking items, both about access within one tenant, so this is not an isolation block.

Checked against `main` 3bde294a1: `internal/records/pipeline/pipeline.go:977-1050` (update path), `internal/authz/acl.go`, `internal/embeddingclients/embeddingclients.go:314` (`ValidOrigin`), ADR-007 D2/D3/RR1.

### D7: per-transition `who` and the "transitions I may take" read

**B1 `blocking`: a transition grant must never grant field writes.**
Today an update goes: read check → `canWriteFields` (masks) → the state-model check (`AllowsTransition`) → `canWrite(before, after)`. The RFC puts the `who` check "at the same point as `illegal_transition`", which can be read two ways:
- **`who` is added to `write`:** the requester still needs `write`, so the gap stays open.
- **`who` replaces `write` for a state change:** then `PATCH` with `If-Match` and the body `{"state":"in_progress","priority":"1","assignment_group":"<other group>","short_description":"…"}`, sent by the requester on their own resolved incident, passes `who` and writes every field that has no write mask. That is the exact escalation D7 exists to stop.

Fix: `who` grants exactly one thing, changing `state` along that edge. Either use a dedicated `POST /records/{entity}/{id}/transitions` with body `{to, comment?}` and `If-Match`, or have `PATCH` refuse any other changed key when the caller has `who` but not `write`. Authorised when **read(before) ∧ (write(before) ∧ write(after) [today's rule] ∨ who-match(before row, this edge))**. `who` is allow-only: it never takes a transition away from a `write` holder, because a restriction would be a deny rule, and ADR-010 D1 has none.
*What would change my mind:* a revision that states this rule, plus the test below.

**B2 `blocking`: this needs an ADR-010 amendment, and `who` belongs in the ACL document, not in the state model.** (Answers RFC §7 Q2.)
A `who` on the state model is a second authorisation document. It would have its own publish flow and versioning, and it would skip `policycheck` (same-tenant group ids, the ADR-010-A1 size caps, voiding invalid policies) and the `plan` → `pnode.eval`/`pnode.sql` pair that I5 relies on. Proposal: a rule op `transition` with a `to` list. Its `where` on `state` gives the "from" side, and its `who` reuses `Subject` (`requester` already exists and is checked against the stored `requester_id`). So it is one document, one checker and one evaluator. An invalid rule voids itself and fails closed, as today. This is a small amendment, ADR-010-A6, and A2 depends on it.
*What would change my mind:* a design that keeps `who` on the state model but runs it through the same `policycheck` and `plan`, with no second evaluator.

**N1 `non-blocking`: the read `GET …/transitions`.** It returns 404 for a record the caller cannot read, the same 404 as a missing record, so it is not an existence oracle. It returns target states only: no rule ids, group ids or `who` text. Each entry must be decided by the same function the write uses, so the list and the write cannot disagree.

**N2 `non-blocking`: who the requester is.** `requester` matches the stored before-row `requester_id`, never a value in the request. With B1 only `state` changes, so a caller cannot set `requester_id = self` and claim the edge in the same write.

### D1 identity: `confirmed`
No element attribute or SDK option names a tenant. `record-id` and `entity` are looked up under RLS, and another tenant's id is a 404. `getToken` stays a JS property, never an attribute, so it never lands in the DOM. One condition for the ADR: event `detail` (`nava-transitioned`, `nava-commented`, `nava-attached`) carries ids and the new state only, never the token or a payload.

### Origin allow-list: `confirmed`
`ValidOrigin` takes an exact lower-case origin with no wildcards, `*`, `?`, `#`, `@`, whitespace or `\`, and at most 20 of them. The 403s `client_not_enabled` and `origin_not_allowed` run after auth, inside `InTenantTx`. v2 adds no route outside the client gate. The ADR must say that the D5, D6 and D7 routes are behind it (CI-E row).

### D5 theme injection
**C1 `confirmed`, with one correction.** The allow-list of names plus a value grammar (colour, length, a font family from a list, no `url()`) is the right control. The RFC's claim that "CSP `style-src 'self'` holds" is true but gives no protection here: constructed style sheets (`replaceSync`, `setProperty`) are not checked by `style-src`, so **the grammar is the only control**. Write that in the ADR.
**N3 `non-blocking`: how the theme is applied.** Apply each value with `CSSStyleDeclaration.setProperty(name, value)` on one rule, never by joining strings into `replaceSync` text. Then even a grammar bug cannot end the declaration (`;}`, `/*`, `@import`). Also reject in the grammar: `\` escapes, `var(`, `env(`, `attr(`, `image-set(`, `expression(`, any `(` outside `rgb()`/`hsl()`/`oklch()`, and non-ASCII. S3's corpus should include these.
**Q1 `question`:** does the hosted portal fetch the theme before sign-in (for its login page)? If so, it is an unauthenticated read that picks the tenant from the host name. It must return only the theme, give the same answer for an unknown tenant, and have the tenant in its cache key. If the theme is fetched only after sign-in, there is nothing to add.

### RR1 (the host page can read the token): `non-blocking`, re-rated, still Medium
v2 puts the widget on requester-facing portals, which often load tag managers, analytics or chat scripts. That is the RR1 trigger ("a host with untrusted third-party scripts"), and now it is a likely deployment, not an edge case. The token can now also upload files and take transitions, not just read and write records. Limits that still hold: lifetime 5 minutes or less, the `nava-api` audience, the client gate, the origin list, ACLs and masks. The host also already holds the user's session. I accept it for v2 with two additions to the ADR: (a) host guidance in the embed docs: a strict CSP or SRI on the embedding page, and `getToken` returns a fresh token on each call and never caches it in storage; (b) update `AR-TICK-792-01` to say the trigger is now expected and to name the iframe option as the planned answer if a tenant reports a compromised script.

### D6 attachments: I agree with splitting it into its own ADR
Requirements that ADR must carry: tenant-leading RLS (`ENABLE`+`FORCE`) on `attachments`. The storage object key must be random and tenant-prefixed, never taken from the file name. Downloads go only through the API: the record and the attachment's visibility are checked again on every download, and there is no long-lived presigned or public URL. `internal` attachments are absent from the list and the counts for callers without `internal`. A file is not downloadable until it is scanned. Downloads carry `Content-Disposition: attachment`, `X-Content-Type-Options: nosniff` and a sandbox CSP. Another tenant's `aid` is a 404. A two-step upload binds the upload token to (tenant, record, user). Quotas are per tenant.

### D8 "mine": `confirmed`
`filter[requester]=<any id>` is still scoped by the ACL and RLS. A requester who sends a colleague's id sees only rows they could already read.

### Q4, aliases for one major version: no security view.

### Tests the ADR must list (I write them once code exists)
1. Requester, using their own resolved record: reopen with only `state` → 200. Same request plus `priority`/`assignment_group` → 403 (B1).
2. Requester: take an edge with no `who` match (`in_progress → resolved`) → 403. On another requester's record → 404.
3. Tenant A token, tenant B `record-id`, for each of `GET …/transitions`, `POST …/transitions`, attachments list and download → 404, with the same body as a missing id.
4. `transition` rule naming another tenant's group id → voided by `policycheck` (fails closed).
5. Theme `PUT` by a non-admin → 403. Each item in the S3 corpus → 422. Tenant A's theme is never served for tenant B's host.

VERDICT: CHANGES. B1 (transition grant must not grant field writes) and B2 (ADR-010-A6, `who` in the ACL document). No cross-tenant isolation gap: D1, D3, D8 and the origin list hold. Not blocked for isolation.
