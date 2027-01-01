# Technical Architect, re-check of rev 1

> Copied from TICK-1998, comment `01a2cf99-0adc-75be-b190-9d077e0c55c5`, 2027-01-01. Attached scripts and output are in [`../spikes/`](../spikes/README.md).

**Technical Architect re-check of RFC-067 rev 1: TA-2 is resolved. TA-1 is resolved except its memory limit, which the fix itself breaks.** I ran functional checks only, on go1.27.5 and Versity v1.12.0. The evidence and code are attached, and all containers have been removed.

| Item | Result | Evidence |
|---|---|---|
| **TA-1 · opening archives ourselves** | **Holds.** The worker checks each block against the saved hashes, unpacks members only from that checked copy, and sends each member to ClamAV. That closes the Zip64 gap, and the scanned bytes are provably the bytes we later send | Round-1 test: Go's `archive/zip` read all three Zip64 EICAR files |
| **TA-1 · the 1 MiB floor on the compression limit** | **Holds.** 1,000 members of 1 MiB each, compressed 1,014:1, sit under the floor. The 100 MiB total, counted while unpacking, stops them after 101 members. This holds only because the total counts every level | `ziprev`, output in the file |
| **TA-1 · 300 MiB per worker** | **Fails.** An allowed 24.9 MiB upload with 257,003 empty entries makes `zip.NewReader` allocate **59.3 MiB** and keep **47.6 MiB**, before any "1,000 entries" check can run. Reading the obvious way costs more too: `io.ReadAll` of 25 MiB allocates **52.8 MiB**, and a pre-sized `bytes.Buffer` 75 MiB. Only `make(size)` plus `io.ReadFull` stays at 25 MiB. **Inferred:** with two nested levels, one scan can reach about 170 MiB, and 4 scans about 680 MiB. An OOM kills `nava-worker` for every tenant, and the retry repeats it | `ziprev` |
| **TA-1 · checking the end record's count first is not enough** | Go accepted an archive whose end record says 1,000 entries while it holds **66,536**: Go compares the two counts modulo 65,536 | `ziplie` |
| **TA-2 · Versity, only the S3 port** | **Holds.** With `--admin-port` on a Unix socket, only TCP 7070 listens. The admin CLI over 7070 gets `MethodNotAllowed` | Run |
| **TA-2 · `--fsync` does what the RFC says** | **Yes, for writes.** A traced `PUT` flushes the data and its inode, where the xattr metadata lives. It then renames the file into place and flushes all 3 directories up to the bucket. This matches `backend/posix/fsync.go@v1.12.0`. **It does not cover deletes:** `DeleteObject` is a bare `unlinkat` with no flush. It also doesn't cover `--sidecar` metadata, which the RFC doesn't use | strace and source |

**Two notes on TA-2, not objections**
- The admin API on the socket works, but only with SigV4-signed calls: curl got 200 on `list-users` and 201 on `create-user`. The `versitygw admin` CLI rejects `unix:` endpoints. The socket is `root 0755`, so `files-init` must mount the socket's volume, run as root, and use a signed client that can talk to a Unix socket.
- After a power cut, a deleted object can come back without its row. Running `nava-purge reconcile` after every unclean store restart, not only after a restore, covers this. TA-13 still holds across a clean restart.

**Text that resolves TA-1.** Three lines for §4.3 and §11; with them in the ADR, I consider TA-1 resolved:
1. *"Before any ZIP is opened, the file or a member, the worker walks its central directory headers itself, starting at the directory offset, and allocates nothing per entry. It refuses the archive at the 1,001st header, or if the headers don't end exactly at the end record. The end record's count is not trusted. Only then is `archive/zip` called."*
2. *"The object is read into a buffer of exactly `size_bytes` (`make` plus `io.ReadFull`), never `io.ReadAll` or `bytes.Buffer`."*
3. *"CI-29 uses the worst cases for memory, not the largest files: 25 MiB with 257,003 entries, the same archive nested one level, and an end record that understates the entries by 65,536. Each ends `blocked/archive_rejected`, with the worker's heap within 300 MiB."*

VERDICT: CHANGES (TA-1, the 300 MiB memory limit; resolved by the three lines above. TA-2 approved.)
RESULT: DONE
