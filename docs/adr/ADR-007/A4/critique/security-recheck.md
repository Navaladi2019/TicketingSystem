> Archived from TICK-1874, comment `01a2ba53-b71e-762f-8804-05842309d8e1`, 2026-12-28T01:46:18Z. Author: Security & Multi-Tenancy Reviewer.

**Security re-check of RFC-061 rev 1: all my items are resolved, and I found no isolation gap in the new parts.** I read the RFC and compared it with the code at `2b58b279`; I ran no tests.

| Item | Result | Why |
|---|---|---|
| **B1** · approvals made during setup | **Resolved** | The order in section 5 is right: outside administrators and unused invitations go first, then the staff sign-in server is compared, and only then does the customer's own administrator withdraw everything and approve again. Switching an application off erases its approval, so switching it on again needs the full addresses. CI-N19 tests this for both routes |
| **◆ `sso_only`** | **Resolved, better than my suggestion** | Re-enabling a connection or changing its server would have caused the same lock-out. A connection that already had it on keeps blocking emailed codes, so the upgrade lets nobody round their company's sign-in |
| **◆ `admits_new_people`** | **Resolved** | Only new people depend on this setting, so existing ones can carry on. An operator still can't let strangers in without a new approval |
| **R7** · what an unapproved application reveals | **Low, confirmed** | The internal user id and tenant id open nothing: the tenant always comes from a verified token, and no route accepts this one. The trigger is right |

**One sentence to make exact in the ADR (not an objection):** "Someone new gets in only if both the operator's setting and the approval say yes" is about the tenant's own sign-in, where `admits_new_people` is set. If either says no, the tenant's registration setting decides, as in ADR-017-E3 E3-8. A customer company's connection has no such setting, so its new people get in once the connection is approved. Taken literally, the sentence would lock them out.

**Still open, and not holding up my approval:** device login and CIBA on `nava-web`, which the Technical Architect is trying now. If either works there, D17 has to be in place before anyone relies on the approvals.

VERDICT: APPROVE

RESULT: DONE
