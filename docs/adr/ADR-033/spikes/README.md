# Checks behind ADR-033

All were functional, on 2027-01-01, in throwaway containers or as small programs. No load was involved. Code is kept inside Markdown files; copy the block to run it.

| File | Question | Answer |
|---|---|---|
| [`solution-architect/daily_limit.sql`](solution-architect/daily_limit.sql.md), [output](solution-architect/daily_limit.txt.md) | **The daily limit as decided.** Does upload-and-delete stop, also for uploads that never finish, and with the same answers with and without a legal hold? | Yes, in cases A to E. PostgreSQL 16.10, simplified tables, one connection, a shifted clock. Uploads at the same time weren't tried |
| [`solution-architect/zip_walk.go`](solution-architect/zip_walk.go.md), [output](solution-architect/zip_walk.txt.md) | **The header check as decided.** Does it refuse the archives that cost too much memory? | Yes, without allocating per entry. It also showed that few entries with long names cost 33.8 MiB, so the directory gets a limit of 1 MiB. Go 1.27.5 |
| [`technical-architect/recheck-evidence.md`](technical-architect/recheck-evidence.md) | How much memory can an allowed archive use? What does `--fsync` flush? How is Versity's admin socket reached? | 59.3 MiB for 257,003 entries, before they can be counted. Writes are flushed, deletes aren't. Only with signed calls over the socket |
| [SP-F1 and SP-F3](../critique/technical-architect-round1.md), in the critique and its appendix | Do both stores do what we need? Does ClamAV stop what it should? | Both stores pass; Versity has less to attack. ClamAV calls EICAR in a Zip64 archive clean |
| [`postgres/recheck.txt`](postgres/recheck.txt.md) | Do rev 1's purge rules keep a held tenant's files? Can someone fill the disk? | Yes, and yes: 200 uploads accepted, 5,000 MB kept |
| [`postgres/round1.txt`](postgres/round1.txt.md) | Do rev 0's tables hold? | Tenants stay apart. Three blocking points, all settled |
| [`security/store-swap_test.go`](security/store-swap_test.go.md) | What does a person get if the store returns another tenant's file? | Rev 0: 26,181,632 bytes of it. With a hash per block: 0 |
| [`sp-f2/`](sp-f2/README.md) | **SP-F2.** Do 32 file transfers at once slow down creating tickets? | **Yes: FAIL, in one process and in two.** p95 343 to 998 ms against a line of 50 ms. The store's flushes on PostgreSQL's disk come first, CPU second |

**Not checked:** the real program and tables (nothing is built), the limits kept apart for staff and outside users, a real power cut with `--fsync`, and speed beyond SP-F2.
