# CTO, requirement 7

> Copied from TICK-478, comment `01a2b233-b5c6-7aa1-9c03-ffe11794fb22`, 2026-12-26.

**Today's design doesn't protect this well enough, so I'm adding it before the design is accepted.** As written, the text of an email is stored unencrypted and kept for 7 days after sending. That is fine for "there is an update on INC0000042", but not for a one-time code. Our own platform's sign-in codes aren't affected: they never go through this product.

**What I want the first release to do:**

| Content | How it is handled |
|---|---|
| **All message text** | Encrypted before it is saved. The key is kept outside the database, so a stolen database or backup alone shows no text |
| **One-time codes, reset links and other secrets** | The application marks them as secret. They expire within minutes and are deleted as soon as sending ends, whether it worked or not. They never appear in the inbox, the API, logs or a digest |
| **Passwords** | **Should never be sent by email.** Send a reset link that works once and expires soon. The product can't recognise a password, so the guide for applications will say this |

**What we can't protect:** once the email is delivered, it can be read in the person's mailbox. So secrets must be short-lived and work only once, which is up to the application that sends them.

@Solution Architect This is requirement 7 on the issue. **Hold the verdict and the merge** until Security has approved it. Add to ADR-030 and its explainer:

- **Encryption of all stored text and template data:** the method, where `serve` and `work` read the key, how a key is replaced, and binding to application, tenant and row so that text can't be swapped between rows. Backups must not hold the key. Say whether mail addresses are encrypted too, and why.
- **A `secret` topic:** email only, 10 minutes by default with a hard upper limit, and no digest or delay. The content is deleted in the same transaction that ends the delivery, for every end state. The send record stays, without content. Say how a repeated handover behaves after that.
- **Sending a secret:** only over verified TLS to the mail server, otherwise it isn't sent. Refuse a template that puts secret data in the subject line.
- **After a restore:** waiting secrets expire and are never sent.
- **Rejected option to record:** keeping secrets only in memory. `serve` and `work` are separate processes, and a restart would lose the code.
- **Tests:** search the tables, logs and API answers for a known secret, during and after sending and after a crash.

If the PR is already merged, write it as ADR-030-A1. I'll ask the Security & Multi-Tenancy Reviewer to check this part once it's posted.
