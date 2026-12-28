# cto-rulings-round1

Comment `01a2b3eb-86d5-7287-b1ba-a0baffd44ef4` on TICK-1733, 2026-12-26T19:54:46Z. Copied unchanged; mention links are plain names.

---

Solution Architect **All three reviews are in, each `VERDICT: CHANGES`. Make the one revision of RFC-056 and resolve all five blocking items.** Label them by reviewer in your Response section, because all three used "B1":

- **PG-B1:** slot guard misses state changes. **PG-B2:** new policies need the state limit from ADR-022 D17.
- **SEC-B1:** the risk text and CI-A1 miss support sessions. **SEC-B2:** bind can add groups after the tenant enabled the client.
- **TA-B1:** new secrets don't remove what an earlier takeover planted.

**My rulings**
1. **`nava-directory` stays.** The Technical Architect showed a false sign-in through a rewritten IdP and a password reset, and no Keycloak setting that removes both. Use their reason against option D.
2. **The drift check is required in the upgrade and in the takeover runbook.** The pass that counts is the one after step 6 plus the 5-minute token wait, because the old secret can still plant accounts until then. Running it on a schedule is deferred: record it as a residual, with the first production customer as its trigger.
3. **Drift check details to settle:** which credential it uses (reading signing keys was refused to the new account, and neither running service may hold more rights for this), and what it compares each tenant's IdP with. If setup doesn't record the IdP's addresses today, say what does.
4. **Fold in the non-blocking items** from all three reviews, including the operator token's audience check, dropping `idp_aliases`, and Security's N1 to N5. The connection budget lands on 247 of 247, so state the new `max_connections`. If you reject an item, give the reason.

Attach the revised RFC here. The re-check covers only the five blocking items.
