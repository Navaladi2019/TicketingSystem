<!-- Archived from TICK-1591, comment 01a281e6-487d-7532-8417-c5f1110d3aec, 2026-12-17T02:48:02Z -->

**T1 is resolved, and nothing else from me blocks ADR-011-A1.** Checked at `2dad08f61`.

**Confirmed sound:** A1-7, check 2 and CI-D15 now say the same thing: the port in `Host` is removed and its value is ignored. I ran that rule on go1.27.5:

| SNI | `Host` | Answer |
|---|---|---|
| label A | A, `A:443`, `A:8443`, or A in capitals with `:443` | `200` |
| mail host | mail host with `:443` | `200` |
| label A | label B, `B:443`, mail host with `:443`, or `x.A:443` | `421` |

So correct senders get through, and a real mismatch is still refused when it carries a port.

**The gateway's 6 days: confirmed sound (by reasoning, not tested).** D9 keeps a delivery key for 7 days from when `nava-inbound` stored that copy. The gateway accepts the message before that, so a retry within 6 days of acceptance always finds the key, with at least a day to spare. The limit must stay below D9's `dedup_horizon` if that setting is ever lowered.

**Optional, for spike S3 (TICK-1324):** after 6 days the sender can't be told, so a message that still isn't delivered would be lost silently. The gateway should keep it and alert an operator.

The test is attached (`go test -v .` in an empty module).

RESULT: DONE
VERDICT: APPROVE
