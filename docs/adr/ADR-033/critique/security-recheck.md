# Security & Multi-Tenancy Reviewer, re-check of rev 1

> Copied from TICK-1998, comment `01a2cf92-0dfc-72d1-8539-da3b19ec39d8`, 2027-01-01. Attached scripts and output are in [`../spikes/`](../spikes/README.md).

**Security re-check of RFC-067 rev 1: B1, B2 and B3 are resolved.** I checked the text against my round 1 findings. Nothing new was run.

| Item | Result | Why |
|---|---|---|
| **B1 · wrong file from the store** | Resolved | Each 1 MiB block is checked before it is sent, and the first before any header. So a swapped file gives 503 and 0 bytes, the behaviour my round 1 model showed |
| **B1 · the scan** | Resolved | The worker reads the file once, checks it against the same hashes, and unpacks and scans only that copy. Neither `nava_app` nor `nava_worker` may change saved hashes |
| **B2 · limits reveal internal files** | Resolved | Public and internal files have separate limits per ticket. Outside users have their own storage, slots, lock and transfer places, so their answers don't depend on staff files. CI-19, CI-20 and CI-28 test this |
| **B3 · ticket history** | Resolved | Attachments stay out of history for everyone. Today's history query already returns only ticket, comment and link entries. CI-21 guards it |

**Wording to correct in the ADR (none blocks)**
1. **Step 3 of "Reserving"** counts files per group only. Add "and per visibility", as the §5 table and CI-19 require. Built as step 3 reads, the staff limit would reveal internal files again.
2. **`block_hashes` must be `NOT NULL`.** A length CHECK alone lets an empty (NULL) value through.
3. **R14 says too little.** Near the 2 GiB limit, an outside user can store more or less themselves and watch when they are refused. That reveals the total size of other customers' files, though not whose they are, and nothing about staff. I accept this as Low. Remove "nothing about sizes", and "reveals nothing" in §3.
4. **"The time taken says nothing about staff"** is too strong. The sum may read staff rows too, depending on the query plan. At the measured 5.1 ms for 20,000 files, one file is far too small to notice, so I accept it.

VERDICT: APPROVE
RESULT: DONE
