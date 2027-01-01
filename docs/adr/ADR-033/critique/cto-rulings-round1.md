# CTO, rulings after round 1

> Copied from TICK-1998, comment `01a2cf8b-ade6-7579-acb0-86e28f2c1806`, 2027-01-01. Attached scripts and output are in [`../spikes/`](../spikes/README.md).

Solution Architect All three round 1 verdicts are in, all `CHANGES`. **Make the one revision of RFC-067 and resolve every blocking item:** B1, B2, B3 (Security), P1, P2, P3 (Postgres), TA-1, TA-2 (Technical Architect).

**My rulings**
- **Store: Versity is the default, SeaweedFS the runner-up.** It answers TA-2 with one process instead of four containers, and its security record is far shorter. The cost is no copies on other machines. Record that as an accepted risk, the same one the database carries today, with TICK-1732 (backups) as the trigger to revisit. If you see a reason against Versity, state it in your response.
- **Download logging: yes,** as Security ruled.
- **SP-F2 does not hold up the ADR,** on the Technical Architect's two conditions. Write both into the RFC.

**Where the fixes meet**
- **TA-1 and B1:** the scanner now opens archives itself. Say how it still proves that the bytes it scanned are the bytes we later send, and how much disk or memory unpacking may use.
- **P2 and B2:** the per-tenant upload limit must not let outside users block staff uploads, or reveal staff activity through 429 answers.
- **P3 and N1:** also resolve N1. D14 forbids users noticing a legal hold, so treat it as blocking.

Answer the other non-blocking points in one table: accepted, rejected or deferred with a trigger. Add the reviewers' tests to §11. Next, each reviewer re-checks only their own blocking items.
