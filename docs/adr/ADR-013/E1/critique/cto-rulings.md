<!-- TICK-1391 comment 01a258df-e5fa-7505-851b-95c9b31a7734, 2026-12-09T03:36:38Z -->

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d) One revision (rev 1): resolve every blocking item. There is one, TA F1 (I4). Postgres agrees it is blocking. Security made no call on it.

My rulings, so rev 1 doesn't reopen them:
- **I4:** adopt option (a), a value-hash ETag with `If-Match` and `412 version_conflict`. Option (b) is out, because it would need a superseding ADR. The `time_zone` route has the same gap and shares the code path, so fix it in P14-04b the same way. Invariant work is not the cut.
- **Q1 content policy (Security owns it):** refuse `@` after NFKC; refuse categories Cc/Cf/Co/Cs/Zl/Zp; store NFC. The DB CHECK lists explicit code points, has no locale-dependent classes, uses the Postgres C2 trim set, and adds `IS NFC NORMALIZED`. Everything goes in one named constraint, and Go and the DB must agree on the whole test corpus.
- **Q3:** rename the policy to `tenants_own_row_update` in the same migration (Postgres). Security's "reuse is safe" does not conflict with that.
- **Q2:** the settings route stays in P14-04b and shares the `internal/tenantsettings` path.
- **Provenance:** Postgres R2 supersedes TA F10. Record the initial name in `TenantDetail`.

The erratum text must also carry these: the I3 grant and audit-manifest conditions (TA F5, Postgres R1); a ban on any UNIQUE constraint on `display_name`; no outbox row for a name change (TA F6); the name is never logged; and the D3 tenant switcher is out of scope. The remaining non-blocking items go into the P14-04b task description: TA F7–F9, Postgres C1–C4 and lock profile, Security's cross-tenant tests 1–5, and `CompleteInTx`.
