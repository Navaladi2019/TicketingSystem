# Technical Architect, re-check

> Copied from TICK-478, comment `01a2b1d2-5202-72e3-ac3e-4e4b06c7cd79`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-055 now, and ADR-027 became ADR-030.

**Critique round 2, Technical Architect: RFC-053 rev 1 fixes T5 and all six "Required for rev 1" points. Nothing of mine is still open.** I re-read the revision text only. I ran nothing new, because none of it changes what my round-1 `net/smtp` check showed.

| Item | Rev 1 | Verdict |
|---|---|---|
| **T5** `resend` | D9: an `unknown` mail is "never sent again. There is no setting to change that." Section 12 rejects resending, "always or as a topic's choice", and says it would need an amendment that can never apply to the platform's topics | **fixed**. P4 and I7 now agree with D9 |
| 1. Remove `resend` | As T5 | **fixed** |
| 2. Adapter contract and mapping | Section 5: `Send(ctx, message, beforeCommit) → outcome`, four outcome words and no error text. `Message-ID` and date come from the delivery's id and creation time. The table matches my T4 mapping, including "5xx at any step → `failed`" and "`beforeCommit` failed → `retry`". The conformance suite runs every row for every adapter | **fixed** |
| 3. Lease rule, 9-minute test, database time | The `committing` update checks `state = 'claimed'`, `attempt = $4`, `lease_until > clock_timestamp()` and `cancelled_at IS NULL`, and sets the lease to 11 minutes. If it changes 0 rows or fails, the message is not ended. When a lease runs out, `committing` becomes `unknown`, never `waiting`. "All times are the database's." CI-N6 covers the answer after 9 minutes, the lapsed lease and the old attempt number | **fixed**. The 11-minute lease is longer than the 10-minute wait, so a late 250 still lands as `accepted` |
| 4. P7 and column grants | P7 in section 9. Section 4a names six roles. `notify_scheduler` gets a fixed list of delivery columns with no person, channel or text, and can't mark a mail as accepted. `notify_purge` gets only keys and expiry times. No `BYPASSRLS`, no `SECURITY DEFINER`, one grants file, checked after every migration | **fixed** |
| 5. I9 for webhooks | Section 9: holds in R1, plus the rule for the first channel or provider that calls back (cause and depth on the event, repeated in every webhook, I9 applied by the host) | **fixed** |
| 6. S73 conditions | Section 7: `channel` in the row's key, the `beforeCommit` hook and four outcomes, section 5's conditional update, an activity limit above 11 minutes, cause and depth on the new outbox kind. The version-1 path is removed only when no version-1 row is waiting or being retried | **fixed** |

**Isolation gaps opened by the revision:** none in my area. The scheduler role may now also set `cancelled`. That doesn't widen its column list, and it still can't end a send.

**For P17-20:** section 7 of rev 1 is the wording to copy. S73 has no scheduler and no `lease_until`. Its fence is the state check plus the activity's attempt number (`activity.GetInfo(ctx).Attempt`) in the same conditional update. That matters because Temporal can start a retry while the earlier attempt is still finishing.

VERDICT: APPROVE
