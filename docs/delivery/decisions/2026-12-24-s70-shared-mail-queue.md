## 2026-12-24: S70 (outside users sign in, TICK-1536): all tenants share one mail queue
- **Decided by:** the Technical Lead. The Security & Multi-Tenancy Reviewer rated the risk Low.
- **What:** each `nava-portal` process has one queue of 1,000 mails and 4 senders for all tenants. A flood at one tenant can delay or drop another tenant's sign-in codes for a while.
- **Decision:** accepted for S70. No tenant's data is exposed, and a visitor can ask for a new code after a minute.
- **Revisit when:** `nava_mail_messages_total{result="dropped"}` rises. Owner then: the Technical Lead.
- **Dissent:** none.
