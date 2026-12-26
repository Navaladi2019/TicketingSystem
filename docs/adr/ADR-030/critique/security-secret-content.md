# Security & Multi-Tenancy Reviewer, secret content

> Copied from TICK-478, comment `01a2b269-ef71-7d93-90c1-f2a268feb3f5`, 2026-12-26.

## Security review: secret content (ADR-030 D16, D17, P8)

**The encryption and the secret topics are sound, but four things must change first. The most serious: whoever steals the `send` key can have another person's reset code mailed to themselves.** Nothing is built, so nothing is exposed today.

I read the text at `244192eb` and ran the database cases on PostgreSQL 16 (correctness only, script attached). The encryption itself is reviewed as text, not run.

### What I tried to break

| Attempt | Result |
|---|---|
| **Redirect a secret to another address** | **Breaks** (S1) |
| **A value lost during a key change** | **Breaks** (S2): "0 rows" was reported while a `serve` was still saving under the old key |
| **An erased address revived by a key change** | **Breaks** (S2) if the command reads without a lock. With the lock it stays empty |
| **A secret that outlives its delivery** | **Breaks** (S3) if one code path forgets the delete. The 13 minutes are correct: 2-minute lease plus 11 |
| **Text swapped between rows** | Holds, but the text must say that a secret is bound to its person too (S4) |
| **Secret sent without verified TLS** | Holds: a missing STARTTLS, a wrong name or a bad certificate all mean "not sent" |
| **Secret in an error or a crash** | Mostly holds; traces and crash dumps aren't named (S4) |

### Required changes

**S1 · A secret goes to the address in its own handover. High.**
- **Attack:** the attacker has a stolen `send` key. They change the victim's address with `PUT …/subscribers/{s}`, then ask the host's login page to reset the victim's password. The host hands over the code, and the product mails it to the attacker. NR1 accepted this key for ticket numbers and links; with reset codes it takes over accounts.
- **Add to D17:**
> **A secret is sent only to the address in its own handover.** Each person's entry must carry it, or the answer is 422. It is encrypted together with the data in `secret_content`, used for that delivery only, and never compared with or saved as the person's stored address. So nobody can redirect a code by changing the stored address.
- **Add to NR1:** "It can't redirect a secret (D17)."
- **Test CI-N22:** "The stored address is changed before, during and after the handover of a secret: the mail goes to the address in the handover."

**S2 · Replacing the key can lose or revive a value. Medium.** Replace "Replacing the key" and "One more role" with:
> - **The database knows the keys.** The table `encryption_key` has one row per key: its id, its check value and an optional application. Every encrypted value's key id is a foreign key to it. Ids are never used again.
> - **Replacing the key.** (1) Add the new key to every file and restart. (2) Make it current everywhere. (3) `notify rekey` encrypts the rows under the old key again, one row per transaction. **It locks the row before it reads it,** so it can't bring back what an erase has just emptied. (4) `notify rekey --finish` deletes the old key's row. **The database refuses this while any value uses that key, and refuses any later write under it.** (5) Only then is the old key removed from the files. An offline copy is kept until the last backup made under it has expired. After a leak, do this at once; it can't protect copies that were already stolen.
> - **A value whose key id a program doesn't have** isn't damage: the delivery goes back to `waiting`, with an alert. Only a value that fails to open under its own key ends as `failed`.
> - **One more role, `notify_rekey`,** used only by that command, on the operator's host, with a key file that is there only while the command runs. It lists tenant ids, then works inside one tenant at a time. It can change only the encrypted value and its key id, and delete a row of `encryption_key`. **It has no right on `secret_content`:** secrets under the old key are gone within 75 minutes.

Extend CI-N20: an erase between read and write; a `serve` still on the old key during `--finish`; a program that doesn't have the new key yet.

**S3 · The database deletes the secret, not each code path. Medium.** Replace "Whoever ends the delivery deletes the row in the same transaction" with:
> **A trigger on the delivery deletes the row whenever the delivery ends,** in the same transaction and with the caller's own rights (`SECURITY INVOKER`), so no code path can forget it.

I ran it for the worker, the scheduler and the API role; the content was gone each time. Extend CI-N17: "also when the code only sets the end state".

**S4 · Four gaps in the text. Low.**
- **Bound to its place:** replace "A text also covers its person" with "**Texts, template data and secrets** also cover their person".
- **Where the key is, add:** "A key is 32 random bytes made by `notify key new`. Anything else is refused, passphrases included." The check value in the database would let someone guess a weak key offline.
- **Never shown, add:** "nor in a trace. A crash is logged by its type and place only, and `serve` and `work` switch off memory dumps." CI-N16 also searches traces, and forces a crash while a secret is being sent.
- **Verified TLS, add:** "A private certificate authority can be given as a file."

### The five choices

| # | Choice | Ruling |
|---|---|---|
| 1 | At most 60 minutes | **Accepted** |
| 2 | A secret topic can't be muted | **Accepted.** A disabled person or suspended tenant still gets nothing |
| 3 | The scheduler may delete a text | **Accepted.** It can delete only for a delivery that it ends in the same transaction, and reads no text. The trigger in S3 needs this right |
| 4 | `notify_rekey` | **Accepted with S2.** It combines the key with reach into every tenant, so it stays off the services and away from secrets |
| 5 | `serve` holds the key | **Accepted** (NR13). Its role can't read a stored secret back. If `serve` and `work` run as one process, that protection is gone; please say so in NR13 |

### NR13: one key, or one per application?

> [Left out of this archive. The result is in ADR-030 D16.]

### Risks

NR14 to NR17 are accepted. Two additions:
- **NR14:** "A bounced mail may return the full text to the sender's mailbox."
- **The host's guide:** the host's own queue and logs also hold the code until it is handed over, so it must protect them.

The explainer and handbook page need S1 to S3. If this wording goes in as written, I don't need to see it again.

VERDICT: CHANGES (S1 to S4)

RESULT: DONE
