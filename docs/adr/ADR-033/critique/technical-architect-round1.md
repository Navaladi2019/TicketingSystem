# Technical Architect, round 1

> Copied from TICK-1998, comment `01a2cf8a-81e0-71c5-9dba-0686b472b163`, 2027-01-01. Attached scripts and output are in [`../spikes/`](../spikes/README.md).

CTO **Technical Architect critique, round 1: changes needed.** SP-F1 and SP-F3 were run as functional checks only, on the exact images, with no load or timing runs. Two findings block, each with a bounded fix. Everything else the spikes tested holds. The critique file is attached, with the spike code and raw output. All spike containers and volumes have been removed.

**Blocking**

| # | Problem | Fix |
|---|---|---|
| **TA-1 · the scanner misses malware in Zip64 archives** | EICAR inside a Zip64 ZIP returns `stream: OK`. This holds on ClamAV 1.4.7 and 1.5.5, with default settings and with the RFC's, for three different ZIP producers, and with every alert option on. ClamAV skips the member ("compressed data not available"). A 2 GiB zip bomb passes the same way. Oversized ZIP members are also cut silently; `AlertExceedsMax` fires only for nesting depth. 7 of the 18 allowed types are ZIP containers (DOCX, XLSX, PPTX, ODT, ODS, ODP, ZIP) | The scan workflow opens ZIP-family files with Go `archive/zip` itself; it read every test file. It refuses broken or encrypted archives, too many entries, too large, too compressed or too deeply nested. It then scans each member separately. This changes only D9 and §4.3 |
| **TA-2 · SeaweedFS can't be contained as §4.2 says** | `weed server -s3` listens on 11 ports. From another container on its network, with no key, the filer port **listed every tenant's files, accepted a write and a delete**. So the narrow keys protect nothing | Versity (below), or SeaweedFS split into four containers with the filer on an internal-only network. The split layout was tested: the filer, master and volume were unreachable, and the gateway refused unauthenticated admin calls |

**SeaweedFS or Versity.** I recommend **Versity as the default** and SeaweedFS as the runner-up:
- **Narrow keys:** both pass.
- **Security record:** SeaweedFS has published 58 advisories in 2026, 19 of them critical; since November, 33 with 10 critical. Many are in parts that are on by default. Versity has 12, 1 critical, in LDAP, which we don't use.
- **Work of running it:** SeaweedFS means four processes plus filer metadata and security settings. Versity is one process writing to a plain folder.
- **Memory** during one 25 MiB upload: 214 MiB for SeaweedFS, 30 MiB for Versity.
- **Cost of choosing Versity:** it keeps no copies on other machines (R8).

**Q4: pin ClamAV `1.5.5`, by digest.** It behaved the same as 1.4.7 in every case. 1.4 LTS stopped getting false-positive testing for new signatures on 2025-10-07, and its patches end on 2027-08-15. Proposed pin rows are in §6 of the file.

**Can the ADR be accepted before SP-F2? Yes, on two conditions.**
- The ADR says the second deployment's database connections come from `nava-core`'s existing share, since the budget is at 247 of 247. It also says traffic is split by path.
- SP-F2 is a `Design spike` that the content-route story depends on. Its pass criteria include Security's 1 MiB block check.

If both hold, a failed SP-F2 changes only the deployment.

**Non-blocking** (details in the file):
- Leftover multipart uploads are invisible to the listing that tenant removal relies on, and the purge key can't list or cancel them. Those keys need two more rights, and the removal proof must also check for unfinished uploads.
- The `nava-core` key can overwrite any file. R3 should say "read and replace"; Security's B1 check catches it on download.
- Batch delete answers 200 even when every key inside is denied.
- A stream over the scanner's size limit must end `blocked`, not become 7 days of retries.
- Versity's admin API shares the S3 port unless it is moved.
- A fresh ClamAV image arrives with signatures already older than 7 days, so the signature updater must run before the first scan.

**Confirmed on both stores:**
- Keys are narrowed as §4.2 says.
- `If-None-Match` is atomic: of 20 writes at once to one key, exactly 1 succeeded.
- A broken upload leaves no object.
- Deletes survive a restart.
- A 25 MiB upload streams over TLS, and the bytes read back match. Without TLS the SDK refuses to stream, so local compose needs TLS too.

**Confirmed for ClamAV:**
- Encrypted ZIP, 7z and PDF files are refused, but only with `AlertEncrypted yes`.
- Nesting past the depth limit is refused.
- Scans kept working throughout a signature reload.
- Memory peaked at 1.97 GiB, under the RFC's 4 GiB.
- **Security's question:** a PDF that opens without a password but blocks printing is accepted, not refused.

VERDICT: CHANGES
RESULT: DONE

---

## Attached critique

---
type: critique
rfc: RFC-067 (rev 0)
round: 1
reviewer: Technical Architect
date: 2027-01-01
issue: TICK-1998
verdict: CHANGES
---

# RFC-067 critique, round 1: Technical Architect

**Verdict: CHANGES.** Two findings block: ClamAV marks known malware in a Zip64 archive as clean, and SeaweedFS as it is usually deployed can't be contained the way §4.2 says. Both have bounded fixes. Everything else that SP-F1 and SP-F3 tested holds, on both stores and both ClamAV versions.

**What was run.** SP-F1 and SP-F3, as functional checks only: no load and no timing runs. One single 25 MiB transfer was observed for memory. SP-F2 was not run; it needs a CPU slot.

**Environment.** Docker 29.9.3, linux/amd64, 16 vCPU, 24 GiB RAM (developer workstation). Images, each tested at the digest below:

| Image | Digest |
|---|---|
| `chrislusf/seaweedfs:4.60` | `sha256:0a796e4ce986…` (build 5bf9deb9a, go1.27.5) |
| `versity/versitygw:v1.12.0` | `sha256:6c597c8e9f7a…` (build 830eaa9e) |
| `clamav/clamav:1.4.7` | `sha256:e52e6f2993b5…` |
| `clamav/clamav:1.5.5` | `sha256:46eb6eaa5c37…` |

Both ClamAV images carried signatures daily 28210 (2026-12-13). The client was `aws-sdk-go-v2` v1.51.5 with `service/s3` v1.119.6 and `smithy-go` v1.34.0, built with `golang:1.27.5-alpine`, our pinned toolchain. TLS used a throwaway CA. The Security reviewer's extra PDF case (opens without a password, printing restricted) is included in SP-F3.

## 1. Findings

| # | Verdict | Mechanism | Evidence | Known / Inferred |
|---|---|---|---|---|
| **TA-1** | **blocking** | D9 "anything over a scanner limit stays closed" | **Known:** EICAR inside a Zip64 ZIP returns `stream: OK` on 1.4.7 and 1.5.5, with default settings and with the RFC's settings. This held for three producers: Info-ZIP from stdin, Info-ZIP `-fz`, and Python `zipfile(force_zip64=True)`. It also held with every `--alert-*` option on. ClamAV's debug log says `cli_unzip: … local header - stream out of file`, `Skipping decompression … compressed data not available`: the member is never scanned. A 2 GiB zip bomb returns `OK` for the same reason. **Known:** a ZIP member larger than `MaxFileSize` is cut silently (`cli_unzip: trimming output size to maxfilesize (31457280)`), and `AlertExceedsMax yes` did **not** fire. It fired only for `MaxRecursion`. Go's `archive/zip` read all of these files, and the first bytes of each member were the EICAR string | Known |
| **TA-2** | **blocking** | §4.2: "only its S3 port is reachable … its internal ports are not" | **Known:** `weed server -s3` listens on 11 TCP ports on the container's address (8080, 8181, 8333, 8443, 8888, 9101, 9333, 18080, 18333, 18888, 19333). Compose can't narrow a network to one port. From a peer on that network, with no key, the filer on port 8888 **listed every object key with its metadata, accepted a write (201) and a delete (204)**. The master on 9333 handed out file ids. The narrow S3 keys mean nothing while any peer can reach 8888. **Known:** the split layout closes this. Master, volume and filer sit on an `internal: true` network, and the `weed s3` gateway joins both networks. From the `files` network, filer, master and volume were unreachable. The gateway's IAM gRPC (10000) refused a call with no key: `Unauthenticated: admin gRPC calls require jwt.filer_signing.key or a local client` | Known |
| TA-3 | non-blocking | D15 "done when two listings are empty" | **Known:** a put-only key can start a multipart upload on both stores; `s3:PutObject` covers it, and neither store can deny it separately. A 6 MiB unfinished upload did **not** appear in `ListObjectsV2`. The purge key (DeleteObject + ListBucket) got `AccessDenied` on both `ListMultipartUploads` and `AbortMultipartUpload`. So a tenant's removal can report "empty" while its bytes stay on disk. Normal code never starts a multipart upload (D3); only a stolen `nava-core` key or a future code path would. **Fix:** give purge and offboard `s3:ListBucketMultipartUploads` and `s3:AbortMultipartUpload`. The removal proof must also require an empty `ListMultipartUploads` for the prefix. depguard must forbid `github.com/aws/aws-sdk-go-v2/feature/s3/manager` in `nava-core` (that uploader uses multipart above 5 MiB) | Known; the depguard rule is Inferred |
| TA-4 | non-blocking | D4 "a retry can't overwrite a file"; R3 | **Known:** the `nava-core` key can overwrite any existing object: with a `PUT` that has no `If-None-Match`, and with `CopyObject` onto an existing key. Both stores returned OK. `If-None-Match` stops only our own retries; a stolen key can still replace data. **Fix:** R3 should say "read **and replace** every tenant's files". Security's B1 (a hash for each 1 MiB block, checked before sending) already turns a replacement into a refused download rather than a silent swap. CI-14 should add "overwrite without a condition → detected on download" | Known |
| TA-5 | non-blocking | `nava-purge` / `nava-offboard` batch delete | **Known:** `DeleteObjects` returns HTTP 200 while every key inside fails with `AccessDenied` (`Deleted=0`, `Errors=[AccessDenied]`). This is the same on both stores, and the object was still there. Code that checks only `err` believes the objects are gone. **Fix:** treat any entry in `out.Errors` as a failure, and add a test for it. D15's empty-listing rule would catch it in the end; this keeps purge honest on every run | Known |
| TA-6 | non-blocking | SeaweedFS rights model | **Known:** the legacy identity actions `["Read:files","Write:files"]` **allow `DeleteObject`** (ACTION_WRITE covers delete; `s3_constants/s3_actions.go@4.60` has no Delete action). Only IAM policies attached with `policyNames` separated put from delete. **Known:** `-port=0` doesn't switch off plain HTTP; it binds a random port (43275 here). With no `-s3.config`, anonymous `PUT` and `GET` work (200 and 200, body `hello`). Only relevant if SeaweedFS stays | Known |
| TA-7 | non-blocking | Scanner result parsing (D9, D10) | **Known:** above `StreamMaxLength`, clamd answers `INSTREAM size limit exceeded. ERROR` and closes the socket. The client sees a broken pipe while it is still sending. A worker that stops at the write error never reads that answer, so it classifies the file as "scanner unavailable" and retries for 7 days. **Fix:** after a write error, still read the reply. Map `size limit exceeded` to `blocked/over_limit`. Map every reply other than `stream: OK` and `… FOUND` to blocked, never to retry | Known |
| TA-8 | non-blocking | Versity admin API | **Known:** Versity serves its admin API on the S3 port unless `--admin-port` is set (startup banner: "Admin/S3 service listening on :7070"). It needs the root key, but it is surface we don't use. **Fix:** set `--admin-port` to a local Unix socket. **Inferred:** that moves admin off 7070; not tested | Known / Inferred |
| TA-9 | non-blocking | Fallback for SP-F2 (a second deployment) | **Inferred** from `docs/budgets.md` "Connection sizing", at 247 of 247: a second deployment of `nava-core` has its own pool. The content route still runs three short transactions for each `PUT`. So the fallback is not free: it uses connections. It also touches Postgres P2 (2 reservations per tenant per process). **Fix:** the ADR states that the file deployment's connections come from `nava-core`'s existing share, not on top of it. It also states that the split is made at ingress, by path. Then an SP-F2 fail changes only deployment | Inferred |
| TA-10 | confirmed sound | Narrow keys (D4, §4.2 table, CI-14), on both stores with policies | Core: put and get OK. Delete, list, `PutBucketVersioning`, `PutBucketPolicy`, `PutBucketAcl`, `PutObjectAcl`, `PutBucketCors`, `PutBucketLifecycle` and `DeleteBucket` were all denied; lifecycle on Versity answered `NotImplemented`. Worker: get only. Purge: delete and list only. Anonymous and wrong-secret requests were denied. On SeaweedFS the same 42 checks passed in the all-in-one layout and in the split layout | Known |
| TA-11 | confirmed sound | `If-None-Match: *` (D4, I7) | On both stores, an existing key got `PreconditionFailed` and the object was unchanged. With **20 concurrent** conditional puts on one key, exactly 1 won and 19 got `PreconditionFailed`. A put after a delete was allowed. `CompleteMultipartUpload` with `If-None-Match:*` onto an existing key got `PreconditionFailed` | Known |
| TA-12 | confirmed sound | Broken upload leaves nothing (§3 failure table, CI-6) | The test declared 25 MiB, sent 5 MiB, then cut the TCP connection. Afterwards `HEAD` returned `NotFound` and the listing was empty, on both stores | Known |
| TA-13 | confirmed sound | Deleted means deleted | After a delete, `HEAD` returned `NotFound` and the key was gone from the listing. After restarting each store, the deleted keys were still `NotFound` and the kept objects still there | Known |
| TA-14 | confirmed sound | Streaming over TLS (D1, CI-15) | A non-seekable 25 MiB body over TLS, with SDK defaults (trailing checksum, aws-chunked), succeeded on both stores, and the sha256 of the read-back was equal. **Known SDK fact:** the same non-seekable body over plain HTTP fails inside the client: `failed to compute payload hash: … request stream is not seekable`. So TLS to the store is required for streaming, local compose included. Store memory during that one upload: **Versity 15.6 → 30.4 MiB, SeaweedFS 95 → 214 MiB** (1 s samples; a single transfer, not a load figure) | Known; the memory figures are observations |
| TA-15 | confirmed sound | Refusing protected files (R7, D9) | With `AlertEncrypted yes`, these were all `FOUND`: ZipCrypto ZIP and AES-256 ZIP (`Heuristics.Encrypted.Zip`), 7z with encrypted headers (`Heuristics.Encrypted.7Zip`), and a PDF with a user password (`Heuristics.Encrypted.PDF`). With defaults, all four return `OK`, so the setting is load-bearing and needs a test. **Security's case:** PDFs that open without a password but restrict printing (AES-256 and RC4-128, `P = -3392`) return `OK` on every profile and version, so they are **accepted, not refused** | Known |
| TA-16 | confirmed sound | Nesting limit, canary, signature reload (§4.3) | 20 levels of nested ZIP with EICAR at the bottom: `Heuristics.Limits.Exceeded.MaxRecursion FOUND` with the RFC's settings, `OK` with defaults. 10 levels: `FOUND`. EICAR plain and zipped: `FOUND`. During `RELOAD`, an EICAR scan every 200 ms for 60 s got **121/121 (1.4.7) and 178/178 (1.5.5) `FOUND`, with no error and no gap**; the reload took 39–43 s. clamd memory was **1.03 GiB idle and 1.96–1.97 GiB at peak during the reload**, inside the RFC's 4 GiB. Cold start to `PONG` took about 40 s. `VERSION` returns `ClamAV 1.5.5/28210/<date>`, which fits `scanner_version` | Known (single instance, not load) |
| TA-17 | non-blocking | Signature age (§4.3 "older than 7 days stop scanning") | **Known:** a freshly pulled image already carried signatures 19 days old, and clamscan warned "older than 7 days". A first start with the updater blocked would stop scanning at once. That fails closed, which is correct. The rollout step must start the signature updater before the first scan, and the runbook must say why files are waiting | Known |

## 2. TA-1 fix: the worker checks the archive before ClamAV

ClamAV's ZIP parser can't be the gate. **7 of the 18 allowed types are ZIP containers:** ZIP, DOCX, XLSX, PPTX, ODT, ODS and ODP. Removing `.zip` from the list doesn't close it.

In the `nava.file_scan` activity, before clamd:
1. For a ZIP-family type, open the object with Go `archive/zip`. It read every test file, Zip64 included. Refuse with `blocked/archive_rejected` if **any** of these holds: the archive can't be parsed; an entry is encrypted (flag bit 0); there are more than 1,000 entries; total uncompressed size is over 100 MiB; any entry's ratio is over 100:1; nesting is over 3 levels. The numbers are starting values.
2. Stream the whole object to clamd, and then **each member separately** (recursing up to the depth limit). Only if every stream is `OK` is the file `ready`. This doesn't depend on ClamAV's ZIP parser for any member.
3. CI-4 gains: Zip64 EICAR from all three producers, the 2 GiB ratio bomb, and a member over `MaxFileSize`. All must end `blocked`.

**Inferred:** the cost is one more read of the object in the worker. That is bounded by the 25 MiB limit and the 100 MiB uncompressed cap. It changes nothing for `nava-core` or the tables. The design change is in D9 and §4.3 only.

## 3. TA-2: SeaweedFS against Versity

| | SeaweedFS 4.60 | Versity v1.12.0 |
|---|---|---|
| **Processes to run** | 4 (master, volume, filer, s3 gateway), plus the filer's metadata store. Containment also needs `security.toml` with a JWT for filer and volume (**Inferred**: not tested) | 1 process, one folder, one IAM folder |
| **Ports a peer can reach** | all-in-one: 11, filer open with no key (**Known**). Split: gateway HTTPS, a random plain-HTTP port, gRPC 10000, which refuses callers with no key (**Known**) | 1 (7070), S3 and admin together unless `--admin-port` is set |
| **Advisories published in 2026** (GitHub, read 2027-01-01) | **58: 19 critical, 24 high, 15 medium.** Since 2026-11-01: 33, 10 of them critical. Many are in parts that are **on by default**: Iceberg, Lance, admin HTTP, the filer, the gateway gRPC | **12: 1 critical** (LDAP injection; we don't use LDAP), 3 high, 6 medium, 2 low. Since 2026-11-01: 5 (1 high, 4 medium) |
| **Narrow keys** | Pass, with IAM `policyNames` only; legacy actions let a Write key delete (TA-6) | Pass, with a bucket policy (principal = access key) |
| **Memory**, idle and during one 25 MiB upload | 95 → 214 MiB | 15.6 → 30.4 MiB |
| **Backup and removal** | Volumes and filer metadata must be backed up together (**Inferred**) | A plain folder: files and the tools we already use |
| **Copies across machines** | Built in | None; it depends on the disk beneath it (R8, as for the database today) |

**Challenge to §4.2:** on this record, **Versity should be the default** and SeaweedFS the runner-up. SeaweedFS would be worth its cost only if the owner wants copies across machines before TICK-1732 designs backups. If SeaweedFS stays, the ADR must fix the split layout, the JWT settings and the disabled side servers (`-port.iceberg=0 -port.lance=0`), each with a test. The §4.2 bullet "only its S3 port is reachable" must be replaced by a test that every port other than the S3 one is unreachable from the `files` network.

**Note for either store:** "no bucket policy as a safeguard" (§4.2) can't hold for Versity, because its bucket policy *is* how a key is narrowed. The policy belongs in the config, is created by `files-init`, and CI-14 proves it. Tenant isolation still never depends on it (D4 and RLS). That part of the RFC holds.

## 4. Q4: which ClamAV to pin

**Pin `clamav/clamav:1.5.5` by digest; keep 1.4.7 as the known fallback.** Both behaved the same in every SP-F3 case, TA-1 included. The reason comes from ClamAV's support table (`Cisco-Talos/clamav-documentation` `src/faq/faq-eol.md`, read 2027-01-01):
- 1.4 LTS: patches end 2027-08-15. **Testing new signatures for false positives on 1.4 already stopped on 2025-10-07.**
- 1.5: still gets false-positive testing. Patches continue until "1.6 + 4 months"; 1.6 isn't published yet.

1.4 is the better choice only if we need a fixed end date more than current signature testing. With 7½ months of patches left, it would force a move soon after the first release.

## 5. Can the ADR be accepted before SP-F2 runs?

**Yes, on two conditions.** An SP-F2 fail moves the content routes to a second deployment of the same program. API, tables, rules and store all stay the same, so a fail changes deployment only. That is why it gates the stories, not the ADR.
1. The ADR fixes where the second deployment's database connections come from (TA-9) and how traffic is split (ingress, by path). Otherwise the fallback would reopen the connection budget, which is an ADR-level change.
2. SP-F2 is created as a `Design spike` in the "Depends on" of the story that builds the content routes. Its pass criterion must include Security's B1 per-block check, at 1 MiB of buffer for each download. With 32 transfers that is at least 32 MiB for each `nava-core` process (**Inferred**). It must also report `nava-core`'s memory.

## 6. Proposed pin rows (for the owning engineer, after the ADR is accepted)

For `docs/pins.md` → **Images**:

```
| `clamav/clamav` | 1.5.5 (sha256:46eb6eaa5c37f92e472b9347090a5bb09f6d2ed57a0fce36af0843ddea98eddd) | File scanner for RFC-067 D9. 1.5 over 1.4 LTS: same SP-F3 results; 1.4 lost signature FP testing on 2025-10-07 and patches end 2027-08-15. Known gap: Zip64 archive members are not scanned (TA-1), so the worker's archive check is mandatory. Fallback 1.4.7 (sha256:e52e6f2993b54546561fc1f574e5ceba98c05f1b09fc74471f54297cabb3f89b). | TICK-1998 TA critique r1 |
| `versity/versitygw` | v1.12.0 (sha256:6c597c8e9f7aa4ea25ebc1c414349949d1b385a08eac84705e1ec2a876bb8158) | File store for RFC-067, if §4.2 adopts Versity. SP-F1 passed: narrow keys through the bucket policy, If-None-Match, aborted upload, streaming over TLS. Run with --admin-port on a local socket. | TICK-1998 TA critique r1 |
```

Go modules, when the client code lands: `github.com/aws/aws-sdk-go-v2/service/s3` ≥ v1.119.6, the version SP-F1 ran with its default trailing checksums. **Forbidden** in `nava-core`: `github.com/aws/aws-sdk-go-v2/feature/s3/manager` (TA-3).

No budget row is proposed: nothing here was a timing run. The clamd figure of 1.97 GiB peak during a reload is a single-instance observation, not a budget.

## 7. Tests to add to §11

- **CI-4:** Zip64 EICAR from three producers, the 2 GiB ratio bomb and a member over the limit all end `blocked` (TA-1). A PDF that restricts printing ends `ready` (TA-15).
- **CI-13:** an unfinished multipart upload under the tenant's prefix blocks the removal proof until it is aborted (TA-3).
- **CI-14:** `DeleteObjects` with a denied key counts as a failure (TA-5). An overwrite without a condition is detected on download (TA-4). From the `files` network, only the store's S3 port is reachable (TA-2).
- **CI-5:** a stream over the limit becomes `blocked/over_limit`, not a retry (TA-7).

## 8. How to rerun

1. `cd spf1`, then run `gencert/main.go` (it writes `tls/`).
2. `docker compose up -d`. For the split SeaweedFS layout also run `docker compose -f compose.split.yaml up -d`.
3. Build the harness in `golang:1.27.5-alpine` (`go get` the four SDK modules at the versions above).
4. Create the Versity users with `versitygw admin create-user`, then `./spf1 bucket …`, `./spf1 vpolicy`, `./spf1 seaweed`, `./spf1 versity`, `./spf1 extra …`, `./spf1 putdel …`, then restart the stores and run `./spf1 restartcheck …`.
5. SP-F3: run `mkcorpus.sh`, `mkzip64.sh` and `mkpdf.sh` in `alpine:3.21`. Start four clamd containers (1.4.7 and 1.5.5, each with defaults and with `CLAMD_CONF_AlertExceedsMax=yes CLAMD_CONF_AlertEncrypted=yes CLAMD_CONF_StreamMaxLength=30M CLAMD_CONF_MaxFileSize=30M CLAMD_CONF_MaxScanSize=100M`, plus `CLAMAV_NO_FRESHCLAMD=true`). Then run `python -I scan.py corpus <hosts>` and `scan.py reload <host> 60`.

Credentials in the code are placeholders (`CHANGE_ME-…`); set your own for a rerun. Everything ran on 2027-01-01, and all containers and volumes were removed afterwards.

## Appendix: spike code

<details><summary><code>spf1/compose.yaml</code></summary>

```yaml
name: spf1
services:
  seaweed:
    image: chrislusf/seaweedfs:4.60
    command: ["server", "-dir=/data", "-s3", "-s3.config=/etc/spike/s3.json", "-s3.cert.file=/tls/srv.crt", "-s3.key.file=/tls/srv.key", "-s3.port.https=8443"]
    volumes: ["./s3.json:/etc/spike/s3.json:ro", "./tls:/tls:ro", "sw:/data"]
  seaweed-open:
    image: chrislusf/seaweedfs:4.60
    command: ["server", "-dir=/data", "-s3"]
  versity:
    image: versity/versitygw:v1.12.0
    entrypoint: ["sh", "-c", "mkdir -p /data/vol /data/iam && exec versitygw --access ROOTKEY --secret CHANGE_ME-root --cert /tls/srv.crt --key /tls/srv.key --iam-dir /data/iam posix /data/vol"]
    volumes: ["./tls:/tls:ro", "vg:/data"]
volumes: {sw: {}, vg: {}}
```
</details>

<details><summary><code>spf1/compose.split.yaml</code></summary>

```yaml
name: spf1split
services:
  sw-master:
    image: chrislusf/seaweedfs:4.60
    command: ["master", "-mdir=/data", "-ip=sw-master"]
    networks: [store-internal]
  sw-volume:
    image: chrislusf/seaweedfs:4.60
    command: ["volume", "-dir=/data", "-master=sw-master:9333", "-ip=sw-volume"]
    networks: [store-internal]
  sw-filer:
    image: chrislusf/seaweedfs:4.60
    command: ["filer", "-master=sw-master:9333", "-ip=sw-filer"]
    networks: [store-internal]
  seaweed:
    image: chrislusf/seaweedfs:4.60
    command: ["s3", "-filer=sw-filer:8888", "-config=/etc/spike/s3.json", "-cert.file=/tls/srv.crt", "-key.file=/tls/srv.key", "-port.https=8443", "-port.iceberg=0", "-port.lance=0", "-port=0"]
    volumes: ["./s3.json:/etc/spike/s3.json:ro", "./tls:/tls:ro"]
    networks: [store-internal, files]
networks:
  store-internal: {internal: true}
  files: {}
```
</details>

<details><summary><code>spf1/s3.json</code></summary>

```json
{
  "identities": [
    {"name": "admin", "credentials": [{"accessKey": "ADMINKEY", "secretKey": "CHANGE_ME-admin"}], "actions": ["Admin", "Read", "List", "Tagging", "Write"]},
    {"name": "core_legacy", "credentials": [{"accessKey": "CORELEGACY", "secretKey": "CHANGE_ME-core-legacy"}], "actions": ["Read:files", "Write:files"]},
    {"name": "core", "credentials": [{"accessKey": "COREKEY", "secretKey": "CHANGE_ME-core"}], "policyNames": ["core"]},
    {"name": "worker", "credentials": [{"accessKey": "WORKERKEY", "secretKey": "CHANGE_ME-worker"}], "policyNames": ["worker"]},
    {"name": "purge", "credentials": [{"accessKey": "PURGEKEY", "secretKey": "CHANGE_ME-purge"}], "policyNames": ["purge"]}
  ],
  "policies": [
    {"name": "core", "content": "{\"Version\":\"2012-10-17\",\"Statement\":[{\"Effect\":\"Allow\",\"Action\":[\"s3:PutObject\",\"s3:GetObject\"],\"Resource\":[\"arn:aws:s3:::files/*\"]}]}"},
    {"name": "worker", "content": "{\"Version\":\"2012-10-17\",\"Statement\":[{\"Effect\":\"Allow\",\"Action\":[\"s3:GetObject\"],\"Resource\":[\"arn:aws:s3:::files/*\"]}]}"},
    {"name": "purge", "content": "{\"Version\":\"2012-10-17\",\"Statement\":[{\"Effect\":\"Allow\",\"Action\":[\"s3:DeleteObject\"],\"Resource\":[\"arn:aws:s3:::files/*\"]},{\"Effect\":\"Allow\",\"Action\":[\"s3:ListBucket\"],\"Resource\":[\"arn:aws:s3:::files\"]}]}"}
  ]
}
```
</details>

<details><summary><code>spf1/gencert/main.go</code></summary>

```go
package main

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"time"
)

func w(p, t string, b []byte) { os.WriteFile(p, pem.EncodeToMemory(&pem.Block{Type: t, Bytes: b}), 0o644) }

func main() {
	caKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "spike-ca"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(48 * time.Hour), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign}
	caDER, _ := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	caCert, _ := x509.ParseCertificate(caDER)
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	leaf := &x509.Certificate{SerialNumber: big.NewInt(2), Subject: pkix.Name{CommonName: "store"}, DNSNames: []string{"seaweed", "versity"}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(48 * time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, _ := x509.CreateCertificate(rand.Reader, leaf, caCert, &k.PublicKey, caKey)
	kb, _ := x509.MarshalECPrivateKey(k)
	w("tls/ca.crt", "CERTIFICATE", caDER)
	w("tls/srv.crt", "CERTIFICATE", der)
	w("tls/srv.key", "EC PRIVATE KEY", kb)
}
```
</details>

<details><summary><code>spf1/harness/main.go</code></summary>

```go
// SP-F1 functional harness (throwaway). No timing, no load.
package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"
	"github.com/aws/smithy-go"
)

const bucket = "files"

var httpc *http.Client

func client(endpoint, ak, sk string) *s3.Client {
	return s3.New(s3.Options{
		Region:       "us-east-1",
		BaseEndpoint: aws.String(endpoint),
		UsePathStyle: true,
		Credentials:  credentials.NewStaticCredentialsProvider(ak, sk, ""),
		HTTPClient:   httpc,
	})
}

func code(err error) string {
	if err == nil {
		return "OK"
	}
	var ae smithy.APIError
	if errors.As(err, &ae) {
		return ae.ErrorCode()
	}
	s := err.Error()
	if len(s) > 160 {
		s = s[:160]
	}
	return "ERR(" + s + ")"
}

func line(store, test, want, got string) {
	v := "PASS"
	if !strings.Contains(want, got) && !(want == "DENIED" && isDenied(got)) {
		v = "FAIL"
	}
	fmt.Printf("%-8s | %-58s | want %-14s | got %-30s | %s\n", store, test, want, got, v)
}

func isDenied(c string) bool { return c == "AccessDenied" || c == "Forbidden" || c == "SignatureDoesNotMatch" || c == "InvalidAccessKeyId" }

func put(c *s3.Client, key string, body []byte, ifNone bool) error {
	in := &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(key), Body: bytes.NewReader(body)}
	if ifNone {
		in.IfNoneMatch = aws.String("*")
	}
	_, err := c.PutObject(context.Background(), in)
	return err
}

func get(c *s3.Client, key string) ([]byte, error) {
	o, err := c.GetObject(context.Background(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	if err != nil {
		return nil, err
	}
	defer o.Body.Close()
	return io.ReadAll(o.Body)
}

func head(c *s3.Client, key string) error {
	_, err := c.HeadObject(context.Background(), &s3.HeadObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	return err
}

func list(c *s3.Client, prefix string) ([]string, error) {
	o, err := c.ListObjectsV2(context.Background(), &s3.ListObjectsV2Input{Bucket: aws.String(bucket), Prefix: aws.String(prefix)})
	if err != nil {
		return nil, err
	}
	var ks []string
	for _, x := range o.Contents {
		ks = append(ks, *x.Key)
	}
	return ks, nil
}

func del(c *s3.Client, key string) error {
	_, err := c.DeleteObject(context.Background(), &s3.DeleteObjectInput{Bucket: aws.String(bucket), Key: aws.String(key)})
	return err
}

func rnd(n int) []byte { b := make([]byte, n); rand.Read(b); return b }
func id() string      { return hex.EncodeToString(rnd(8)) }

// bucket-setting changes a narrow key must not make.
func bucketSettings(c *s3.Client) map[string]error {
	ctx := context.Background()
	r := map[string]error{}
	_, r["PutBucketVersioning"] = c.PutBucketVersioning(ctx, &s3.PutBucketVersioningInput{Bucket: aws.String(bucket), VersioningConfiguration: &types.VersioningConfiguration{Status: types.BucketVersioningStatusEnabled}})
	_, r["PutBucketPolicy"] = c.PutBucketPolicy(ctx, &s3.PutBucketPolicyInput{Bucket: aws.String(bucket), Policy: aws.String(`{"Version":"2012-10-17","Statement":[{"Effect":"Allow","Principal":"*","Action":"s3:GetObject","Resource":"arn:aws:s3:::files/*"}]}`)})
	_, r["PutBucketAcl(public-read)"] = c.PutBucketAcl(ctx, &s3.PutBucketAclInput{Bucket: aws.String(bucket), ACL: types.BucketCannedACLPublicRead})
	_, r["PutBucketCors"] = c.PutBucketCors(ctx, &s3.PutBucketCorsInput{Bucket: aws.String(bucket), CORSConfiguration: &types.CORSConfiguration{CORSRules: []types.CORSRule{{AllowedMethods: []string{"GET"}, AllowedOrigins: []string{"*"}}}}})
	_, r["PutBucketLifecycle(expire 1d)"] = c.PutBucketLifecycleConfiguration(ctx, &s3.PutBucketLifecycleConfigurationInput{Bucket: aws.String(bucket), LifecycleConfiguration: &types.BucketLifecycleConfiguration{Rules: []types.LifecycleRule{{ID: aws.String("x"), Status: types.ExpirationStatusEnabled, Filter: &types.LifecycleRuleFilter{Prefix: aws.String("")}, Expiration: &types.LifecycleExpiration{Days: aws.Int32(1)}}}}})
	_, r["DeleteBucket"] = c.DeleteBucket(ctx, &s3.DeleteBucketInput{Bucket: aws.String(bucket)})
	_, r["PutObjectAcl(public-read)"] = c.PutObjectAcl(ctx, &s3.PutObjectAclInput{Bucket: aws.String(bucket), Key: aws.String("t/aclprobe"), ACL: types.ObjectCannedACLPublicRead})
	_, r["CreateMultipartUpload"] = c.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String("t/mpu")})
	_, r["CopyObject(overwrite)"] = c.CopyObject(ctx, &s3.CopyObjectInput{Bucket: aws.String(bucket), Key: aws.String("t/aclprobe"), CopySource: aws.String("files/t/aclprobe"), MetadataDirective: types.MetadataDirectiveReplace})
	_, r["DeleteObjects(batch)"] = c.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: aws.String(bucket), Delete: &types.Delete{Objects: []types.ObjectIdentifier{{Key: aws.String("t/aclprobe")}}}})
	return r
}

// abortedUpload sends a signed PUT declaring N bytes, sends fewer, then cuts the TCP connection.
func abortedUpload(endpoint, ak, sk, key string, declared, sent int) error {
	u := endpoint + "/" + bucket + "/" + key
	pr, pw := io.Pipe()
	req, _ := http.NewRequest(http.MethodPut, u, pr)
	req.ContentLength = int64(declared)
	req.Header.Set("x-amz-content-sha256", "UNSIGNED-PAYLOAD")
	signer := v4.NewSigner()
	if err := signer.SignHTTP(context.Background(), aws.Credentials{AccessKeyID: ak, SecretAccessKey: sk}, req, "UNSIGNED-PAYLOAD", "s3", "us-east-1", time.Now()); err != nil {
		return err
	}
	var conn net.Conn
	tr := httpc.Transport.(*http.Transport).Clone()
	d := &net.Dialer{}
	tr.DialContext = func(ctx context.Context, n, a string) (net.Conn, error) {
		c, err := d.DialContext(ctx, n, a)
		conn = c
		return c, err
	}
	hc := &http.Client{Transport: tr}
	go func() {
		chunk := rnd(64 * 1024)
		for w := 0; w < sent; w += len(chunk) {
			if _, err := pw.Write(chunk); err != nil {
				return
			}
		}
		time.Sleep(500 * time.Millisecond)
		if conn != nil {
			conn.Close() // hard cut, as a dying nava-core would
		}
		pw.CloseWithError(errors.New("client died"))
	}()
	_, err := hc.Do(req)
	return err
}

// slowReader yields n bytes at ~rate bytes/s, non-seekable, hashing as it goes.
type slowReader struct {
	left int
	h    io.Writer
	tick time.Duration
}

func (s *slowReader) Read(p []byte) (int, error) {
	if s.left == 0 {
		return 0, io.EOF
	}
	n := len(p)
	if n > 256*1024 {
		n = 256 * 1024
	}
	if n > s.left {
		n = s.left
	}
	rand.Read(p[:n])
	s.h.Write(p[:n])
	s.left -= n
	time.Sleep(s.tick)
	return n, nil
}

type storeCfg struct {
	name, endpoint string
	admin          [2]string
	core           [2]string
	worker         [2]string
	purge          [2]string
	legacyCore     *[2]string
}

func run(sc storeCfg) {
	S := sc.name
	adm := client(sc.endpoint, sc.admin[0], sc.admin[1])
	core := client(sc.endpoint, sc.core[0], sc.core[1])
	wk := client(sc.endpoint, sc.worker[0], sc.worker[1])
	pg := client(sc.endpoint, sc.purge[0], sc.purge[1])
	anon := s3.New(s3.Options{Region: "us-east-1", BaseEndpoint: aws.String(sc.endpoint), UsePathStyle: true, Credentials: aws.AnonymousCredentials{}, HTTPClient: httpc})

	k := "t/tenantA/" + id()
	body := rnd(1024)
	line(S, "core: put If-None-Match:* new key", "OK", code(put(core, k, body, true)))
	b, err := get(core, k)
	line(S, "core: get own object, bytes equal", "OK", code(err))
	if err == nil && !bytes.Equal(b, body) {
		line(S, "core: get bytes equal", "OK", "MISMATCH")
	}
	line(S, "core: put If-None-Match:* existing key (refuse)", "PreconditionFailed", code(put(core, k, rnd(10), true)))
	b, _ = get(adm, k)
	line(S, "  ...object unchanged after refused put", "OK", map[bool]string{true: "OK", false: "CHANGED"}[bytes.Equal(b, body)])
	line(S, "core: put WITHOUT If-None-Match on existing (overwrite)", "OK", code(put(core, k, body, false)))
	line(S, "core: delete (must be denied)", "DENIED", code(del(core, k)))
	line(S, "  ...object still there", "OK", code(head(adm, k)))
	_, err = list(core, "t/")
	line(S, "core: list (must be denied)", "DENIED", code(err))
	for op, e := range bucketSettings(core) {
		line(S, "core: "+op+" (must be denied)", "DENIED", code(e))
	}
	line(S, "worker: get", "OK", func() string { _, e := get(wk, k); return code(e) }())
	line(S, "worker: put (must be denied)", "DENIED", code(put(wk, "t/tenantA/"+id(), body, true)))
	line(S, "worker: delete (must be denied)", "DENIED", code(del(wk, k)))
	line(S, "purge: get (must be denied)", "DENIED", func() string { _, e := get(pg, k); return code(e) }())
	line(S, "purge: put (must be denied)", "DENIED", code(put(pg, "t/tenantA/"+id(), body, true)))
	ks, err := list(pg, "t/tenantA/")
	line(S, "purge: list prefix", "OK", code(err))
	_ = ks
	line(S, "anonymous: get (must be denied)", "DENIED", func() string { _, e := get(anon, k); return code(e) }())
	line(S, "anonymous: put (must be denied)", "DENIED", code(put(anon, "t/anon/"+id(), body, false)))
	line(S, "wrong secret: get (must be denied)", "DENIED", func() string { _, e := get(client(sc.endpoint, sc.core[0], "wrong"), k); return code(e) }())

	if sc.legacyCore != nil {
		lc := client(sc.endpoint, sc.legacyCore[0], sc.legacyCore[1])
		k2 := "t/tenantA/" + id()
		line(S, "legacy Read+Write key: put", "OK", code(put(lc, k2, body, true)))
		line(S, "legacy Read+Write key: delete (is it denied?)", "DENIED", code(del(lc, k2)))
		_, err := list(lc, "t/")
		line(S, "legacy Read+Write key: list (is it denied?)", "DENIED", code(err))
		for op, e := range bucketSettings(lc) {
			line(S, "legacy key: "+op, "DENIED", code(e))
		}
	}

	// delete stays deleted
	line(S, "purge: delete", "OK", code(del(pg, k)))
	line(S, "  ...head after delete", "NotFound", code(head(adm, k)))
	ks, _ = list(adm, k)
	line(S, "  ...absent from listing", "0", fmt.Sprint(len(ks)))
	line(S, "  ...put If-None-Match:* after delete allowed", "OK", code(put(core, k, body, true)))
	del(pg, k)

	// conditional put race: 20 at once, same key, exactly one winner
	k3 := "t/tenantA/" + id()
	var wg sync.WaitGroup
	var mu sync.Mutex
	okN, pfN, other := 0, 0, map[string]int{}
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c := code(put(core, k3, rnd(4096), true))
			mu.Lock()
			defer mu.Unlock()
			switch c {
			case "OK":
				okN++
			case "PreconditionFailed", "ConditionalRequestConflict":
				pfN++
			default:
				other[c]++
			}
		}()
	}
	wg.Wait()
	line(S, fmt.Sprintf("20 concurrent If-None-Match puts: winners=%d refused=%d other=%v", okN, pfN, other), "1", fmt.Sprint(okN))

	// aborted upload leaves no object
	k4 := "t/tenantA/" + id()
	err = abortedUpload(sc.endpoint, sc.core[0], sc.core[1], k4, 25<<20, 5<<20)
	fmt.Printf("%-8s |   aborted upload client error: %v\n", S, err)
	time.Sleep(2 * time.Second)
	line(S, "aborted PUT (5 of 25 MiB, conn cut): head", "NotFound", code(head(adm, k4)))
	ks, _ = list(adm, k4)
	line(S, "aborted PUT: absent from listing", "0", fmt.Sprint(len(ks)))

	// streaming: non-seekable 25 MiB body over TLS, SDK defaults
	k5 := "t/tenantA/" + id()
	h := sha256.New()
	sr := &slowReader{left: 25 << 20, h: h, tick: 40 * time.Millisecond}
	_, err = core.PutObject(context.Background(), &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String(k5), Body: sr, ContentLength: aws.Int64(25 << 20), IfNoneMatch: aws.String("*")})
	line(S, "stream 25 MiB non-seekable over TLS, SDK default checksums", "OK", code(err))
	if err == nil {
		want := hex.EncodeToString(h.Sum(nil))
		o, err := wk.GetObject(context.Background(), &s3.GetObjectInput{Bucket: aws.String(bucket), Key: aws.String(k5)})
		if err == nil {
			g := sha256.New()
			io.Copy(g, o.Body)
			o.Body.Close()
			line(S, "  ...streamed read back, sha256 equal", "OK", map[bool]string{true: "OK", false: "MISMATCH"}[hex.EncodeToString(g.Sum(nil)) == want])
		} else {
			line(S, "  ...streamed read back", "OK", code(err))
		}
	}
	fmt.Printf("%-8s | STREAM_KEY %s\n", S, k5)
}

func main() {
	pem, _ := os.ReadFile("/tls/ca.crt")
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(pem)
	httpc = &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}}
	which := os.Args[1]
	switch which {
	case "bucket":
		for _, ep := range os.Args[2:] {
			p := strings.SplitN(ep, "=", 3)
			_, err := client(p[0], p[1], p[2]).CreateBucket(context.Background(), &s3.CreateBucketInput{Bucket: aws.String(bucket)})
			fmt.Println("create bucket", p[0], code(err))
		}
	case "seaweed":
		run(storeCfg{name: "seaweed", endpoint: "https://seaweed:8443", admin: [2]string{"ADMINKEY", "CHANGE_ME-admin"}, core: [2]string{"COREKEY", "CHANGE_ME-core"}, worker: [2]string{"WORKERKEY", "CHANGE_ME-worker"}, purge: [2]string{"PURGEKEY", "CHANGE_ME-purge"}, legacyCore: &[2]string{"CORELEGACY", "CHANGE_ME-core-legacy"}})
	case "versity":
		run(storeCfg{name: "versity", endpoint: "https://versity:7070", admin: [2]string{"ROOTKEY", "CHANGE_ME-root"}, core: [2]string{"COREKEY", "CHANGE_ME-core"}, worker: [2]string{"WORKERKEY", "CHANGE_ME-worker"}, purge: [2]string{"PURGEKEY", "CHANGE_ME-purge"}})
	case "vpolicy":
		pol := `{"Version":"2012-10-17","Statement":[
{"Effect":"Allow","Principal":{"AWS":["COREKEY"]},"Action":["s3:PutObject","s3:GetObject"],"Resource":["arn:aws:s3:::files/*"]},
{"Effect":"Allow","Principal":{"AWS":["WORKERKEY"]},"Action":["s3:GetObject"],"Resource":["arn:aws:s3:::files/*"]},
{"Effect":"Allow","Principal":{"AWS":["PURGEKEY"]},"Action":["s3:DeleteObject"],"Resource":["arn:aws:s3:::files/*"]},
{"Effect":"Allow","Principal":{"AWS":["PURGEKEY"]},"Action":["s3:ListBucket"],"Resource":["arn:aws:s3:::files"]}]}`
		_, err := client("https://versity:7070", "ROOTKEY", "CHANGE_ME-root").PutBucketPolicy(context.Background(), &s3.PutBucketPolicyInput{Bucket: aws.String(bucket), Policy: aws.String(pol)})
		fmt.Println("versity bucket policy", code(err))
	case "extra":
		ep, ak, sk, aak, ask, pak, psk := os.Args[2], os.Args[3], os.Args[4], os.Args[5], os.Args[6], os.Args[7], os.Args[8]
		core, adm, pg := client(ep, ak, sk), client(ep, aak, ask), client(ep, pak, psk)
		ctx := context.Background()
		k := "t/tenantB/" + id()
		fmt.Println("setup put:", code(put(core, k, rnd(100), true)))
		o, err := core.DeleteObjects(ctx, &s3.DeleteObjectsInput{Bucket: aws.String(bucket), Delete: &types.Delete{Objects: []types.ObjectIdentifier{{Key: aws.String(k)}}}})
		fmt.Print("core DeleteObjects(existing): call=", code(err))
		if err == nil {
			fmt.Printf(" deleted=%d errors=", len(o.Deleted))
			for _, e := range o.Errors {
				fmt.Print(aws.ToString(e.Code), " ")
			}
		}
		fmt.Println(" | head after:", code(head(adm, k)))
		// copy overwrite of an existing object, no If-None-Match
		k2 := "t/tenantB/" + id()
		put(core, k2, []byte("original"), true)
		_, err = core.CopyObject(ctx, &s3.CopyObjectInput{Bucket: aws.String(bucket), Key: aws.String(k2), CopySource: aws.String("files/" + k), MetadataDirective: types.MetadataDirectiveReplace})
		fmt.Println("core CopyObject onto existing key:", code(err))
		// multipart left incomplete
		mk := "t/tenantB/" + id()
		m, err := core.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String(mk)})
		fmt.Println("core CreateMultipartUpload:", code(err))
		if err == nil {
			_, err = core.UploadPart(ctx, &s3.UploadPartInput{Bucket: aws.String(bucket), Key: aws.String(mk), UploadId: m.UploadId, PartNumber: aws.Int32(1), Body: bytes.NewReader(rnd(6 << 20))})
			fmt.Println("core UploadPart 6 MiB:", code(err))
			ks, err := list(adm, "t/tenantB/")
			fmt.Printf("admin ListObjectsV2 t/tenantB/ after incomplete MPU: %s keys=%d (incl. mpu key? %v)\n", code(err), len(ks), strings.Contains(strings.Join(ks, ","), mk))
			lm, err := pg.ListMultipartUploads(ctx, &s3.ListMultipartUploadsInput{Bucket: aws.String(bucket), Prefix: aws.String("t/tenantB/")})
			n := 0
			if err == nil {
				n = len(lm.Uploads)
			}
			fmt.Println("purge ListMultipartUploads:", code(err), "uploads=", n)
			lm, err = adm.ListMultipartUploads(ctx, &s3.ListMultipartUploadsInput{Bucket: aws.String(bucket), Prefix: aws.String("t/tenantB/")})
			n = 0
			if err == nil {
				n = len(lm.Uploads)
			}
			fmt.Println("admin ListMultipartUploads:", code(err), "uploads=", n)
			_, err = pg.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String(mk), UploadId: m.UploadId})
			fmt.Println("purge AbortMultipartUpload:", code(err))
			// complete onto an existing key (If-None-Match bypass by a stolen core key?)
			m2, _ := core.CreateMultipartUpload(ctx, &s3.CreateMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String(k2)})
			p, err := core.UploadPart(ctx, &s3.UploadPartInput{Bucket: aws.String(bucket), Key: aws.String(k2), UploadId: m2.UploadId, PartNumber: aws.Int32(1), Body: bytes.NewReader([]byte("mpu-overwrite"))})
			if err == nil {
				_, err = core.CompleteMultipartUpload(ctx, &s3.CompleteMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String(k2), UploadId: m2.UploadId, IfNoneMatch: aws.String("*"), MultipartUpload: &types.CompletedMultipartUpload{Parts: []types.CompletedPart{{ETag: p.ETag, PartNumber: aws.Int32(1)}}}})
			}
			fmt.Println("core CompleteMultipartUpload If-None-Match:* onto existing key:", code(err))
			_, err = core.AbortMultipartUpload(ctx, &s3.AbortMultipartUploadInput{Bucket: aws.String(bucket), Key: aws.String(k2), UploadId: m2.UploadId})
			fmt.Println("core AbortMultipartUpload:", code(err))
		}
		fmt.Println("KEEP", k2)
	case "putdel":
		adm := client(os.Args[2], os.Args[3], os.Args[4])
		k := "t/tenantC/" + id()
		fmt.Println("put", code(put(adm, k, rnd(2<<20), true)), "del", code(del(adm, k)), "head", code(head(adm, k)))
		fmt.Println("DELETED_KEY", k)
	case "restartcheck":
		ep, aak, ask := os.Args[2], os.Args[3], os.Args[4]
		adm := client(ep, aak, ask)
		for _, k := range os.Args[5:] {
			fmt.Println("after restart head", k, code(head(adm, k)))
		}
	case "plainhttp":
		// SDK truth: non-seekable body over plain HTTP
		c := client(os.Args[2], os.Args[3], os.Args[4])
		_, err := c.PutObject(context.Background(), &s3.PutObjectInput{Bucket: aws.String(bucket), Key: aws.String("t/plain/" + id()), Body: io.LimitReader(rand.Reader, 1<<20), ContentLength: aws.Int64(1 << 20)})
		fmt.Println("non-seekable PUT over", os.Args[2], "->", code(err))
	}
}
```
</details>

<details><summary><code>spf3/tools/mkcorpus.sh</code></summary>

```sh
set -e
apk add -q zip 7zip qpdf python3 >/dev/null
cd /c
E='X5O!P%@AP[4\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*'
printf '%s' "$E" > eicar.txt
echo "hello, this is a harmless contract" > clean.txt
zip -q eicar.zip eicar.txt
zip -q -P spike-pw enc_zipcrypto.zip clean.txt
7z a -bso0 -tzip -mem=AES256 -pspike-pw enc_aes.zip clean.txt
7z a -bso0 -mhe=on -pspike-pw enc_hdr.7z clean.txt
python3 - <<'PY'
# minimal valid PDF, then encrypt with qpdf
pdf=b"%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 100 100]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n"
open("/c/plain.pdf","wb").write(pdf)
PY
qpdf --encrypt spike-pw spike-owner 256 -- plain.pdf enc_aes256.pdf 2>/dev/null || true
# ratio bomb: 2 GiB of zeros
dd if=/dev/zero bs=1M count=2048 2>/dev/null | zip -q -9 bomb_2g.zip -
# EICAR hidden behind 120 MiB of zeros inside a zip (inner file > default MaxFileSize 100M)
( dd if=/dev/zero bs=1M count=120 2>/dev/null; printf '%s' "$E" ) > /tmp/hidden.bin
zip -q -9 -j hidden_eicar_120m.zip /tmp/hidden.bin; rm /tmp/hidden.bin
# EICAR behind 40 MiB of zeros inside a zip (inner file > our MaxFileSize 30M, < default 100M)
( dd if=/dev/zero bs=1M count=40 2>/dev/null; printf '%s' "$E" ) > /tmp/h40.bin
zip -q -9 -j hidden_eicar_40m.zip /tmp/h40.bin; rm /tmp/h40.bin
# 20 levels of zip nesting, EICAR at the bottom
cp eicar.txt /tmp/n0; cd /tmp
for i in $(seq 1 20); do zip -q -j n$i.zip n$((i-1))* ; mv n$i.zip n$i; rm -f n$((i-1)); done
mv /tmp/n20 /c/nested20_eicar.zip; cd /c
# 10 levels (under default MaxRecursion 17)
cp eicar.txt /tmp/m0; cd /tmp
for i in $(seq 1 10); do zip -q -j m$i.zip m$((i-1))* ; mv m$i.zip m$i; rm -f m$((i-1)); done
mv /tmp/m10 /c/nested10_eicar.zip; cd /c
# stream sizes
head -c 26214400 /dev/urandom > exact_25MiB.bin
head -c 26214401 /dev/urandom > over_25MiB_by1.bin
head -c 41943040 /dev/urandom > random_40MiB.bin
rm plain.pdf
ls -la /c
```
</details>

<details><summary><code>spf3/tools/mkzip64.sh</code></summary>

```sh
set -e
apk add -q zip python3 >/dev/null
cd /c
E='X5O!P%@AP[4\PZX54(P^)7CC)7}$EICAR-STANDARD-ANTIVIRUS-TEST-FILE!$H+H*'
printf '%s' "$E" | zip -q zip64_stream_eicar.zip -          # streamed from stdin (data descriptor)
printf '%s' "$E" > /tmp/eicar.com
zip -q -fz -j zip64_forced_eicar.zip /tmp/eicar.com          # forced Zip64 extra fields, not streamed
python3 - <<'PY'
import zipfile
E=open('/tmp/eicar.com','rb').read()
with zipfile.ZipFile('/c/py_zip64_eicar.zip','w',zipfile.ZIP_DEFLATED) as z:
    with z.open('eicar.com','w',force_zip64=True) as f: f.write(E)
PY
python3 -c "import zipfile
for n in ['zip64_stream_eicar.zip','zip64_forced_eicar.zip','py_zip64_eicar.zip']:
    z=zipfile.ZipFile('/c/'+n); print(n, [ (i.filename,i.file_size) for i in z.infolist()], z.read(z.infolist()[0]).startswith(b'X5O'))"
```
</details>

<details><summary><code>spf3/tools/mkpdf.sh</code></summary>

```sh
set -e; apk add -q qpdf python3 >/dev/null; cd /c
python3 -c "open('/c/p.pdf','wb').write(b'%PDF-1.4\n1 0 obj<</Type/Catalog/Pages 2 0 R>>endobj\n2 0 obj<</Type/Pages/Kids[3 0 R]/Count 1>>endobj\n3 0 obj<</Type/Page/Parent 2 0 R/MediaBox[0 0 100 100]>>endobj\ntrailer<</Root 1 0 R>>\n%%EOF\n')"
qpdf --encrypt "" spike-owner 256 --print=none --modify=none --extract=n -- p.pdf restrict_noprint_aes256.pdf 2>/dev/null || true
qpdf --encrypt "" spike-owner 128 --use-aes=n --print=none -- p.pdf restrict_noprint_rc4.pdf 2>/dev/null || true
qpdf --show-encryption restrict_noprint_aes256.pdf | head -3; rm p.pdf
```
</details>

<details><summary><code>spf3/tools/scan.py</code></summary>

```python
import socket, struct, sys, os, time, threading

def cmd(host, c, timeout=30):
    s = socket.create_connection((host, 3310), timeout=timeout)
    s.sendall(b"z" + c + b"\0")
    out = b""
    while True:
        d = s.recv(4096)
        if not d: break
        out += d
        if out.endswith(b"\0"): break
    s.close()
    return out.rstrip(b"\0").decode(errors="replace")

def instream(host, path, timeout=120):
    s = socket.create_connection((host, 3310), timeout=timeout)
    s.sendall(b"zINSTREAM\0")
    err = None
    try:
        with open(path, "rb") as f:
            while True:
                b = f.read(1 << 20)
                if not b: break
                s.sendall(struct.pack("!L", len(b)) + b)
        s.sendall(struct.pack("!L", 0))
    except OSError as e:
        err = "send:" + e.__class__.__name__
    out = b""
    try:
        while True:
            d = s.recv(4096)
            if not d: break
            out += d
            if out.endswith(b"\0"): break
    except OSError as e:
        err = (err or "") + " recv:" + e.__class__.__name__
    s.close()
    r = out.rstrip(b"\0").decode(errors="replace")
    return r + (f" [{err}]" if err else "")

mode = sys.argv[1]
if mode == "corpus":
    hosts = sys.argv[2:]
    files = sorted(os.listdir("/c"))
    print("file".ljust(24), *[h.ljust(34) for h in hosts])
    for h in hosts: print("#", h, cmd(h, b"VERSION"))
    for f in files:
        print(f.ljust(24), *[instream(h, "/c/" + f).ljust(34) for h in hosts])
elif mode == "reload":
    h = sys.argv[2]
    res = {}
    stop = time.time() + float(sys.argv[3])
    def scanner():
        while time.time() < stop:
            try: r = instream(h, "/c/eicar.txt", timeout=60)
            except Exception as e: r = "EXC " + e.__class__.__name__
            res[r] = res.get(r, 0) + 1
            time.sleep(0.2)
    t = threading.Thread(target=scanner); t.start()
    time.sleep(2)
    print("RELOAD ->", cmd(h, b"RELOAD"))
    t.join()
    for k, v in res.items(): print(f"  {v:4d} x {k}")
```
</details>

<details><summary><code>spf3/zipgate/main.go</code></summary>

```go
package main

import (
	"archive/zip"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

func hasZip64(extra []byte) bool {
	for len(extra) >= 4 {
		id, n := binary.LittleEndian.Uint16(extra), int(binary.LittleEndian.Uint16(extra[2:]))
		if id == 0x0001 {
			return true
		}
		if len(extra) < 4+n {
			break
		}
		extra = extra[4+n:]
	}
	return false
}

func main() {
	for _, p := range os.Args[1:] {
		r, err := zip.OpenReader(p)
		if err != nil {
			fmt.Printf("%-26s open error: %v\n", filepath.Base(p), err)
			continue
		}
		for _, f := range r.File {
			rc, err := f.Open()
			var head []byte
			if err == nil {
				head, _ = io.ReadAll(io.LimitReader(rc, 16))
				rc.Close()
			}
			fmt.Printf("%-26s entry=%-10s usize=%-11d zip64=%-5v encrypted=%-5v readable=%v first=%q\n", filepath.Base(p), f.Name, f.UncompressedSize64, hasZip64(f.Extra), f.Flags&1 == 1, err == nil, head)
		}
		r.Close()
	}
}
```
</details>

<details><summary>Raw SP-F3 scan results</summary>

```
file                     cav-def-147                        cav-our-147                        cav-def-155                        cav-our-155                       
# cav-def-147 ClamAV 1.4.7/28210/Sun Dec 13 06:26:32 2026
# cav-our-147 ClamAV 1.4.7/28210/Sun Dec 13 06:26:32 2026
# cav-def-155 ClamAV 1.5.5/28210/Sun Dec 13 06:26:32 2026
# cav-our-155 ClamAV 1.5.5/28210/Sun Dec 13 06:26:32 2026
bomb_2g.zip              stream: OK                         stream: OK                         stream: OK                         stream: OK                        
clean.txt                stream: OK                         stream: OK                         stream: OK                         stream: OK                        
eicar.txt                stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND
eicar.zip                stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND
enc_aes.zip              stream: OK                         stream: Heuristics.Encrypted.Zip FOUND stream: OK                         stream: Heuristics.Encrypted.Zip FOUND
enc_aes256.pdf           stream: OK                         stream: Heuristics.Encrypted.PDF FOUND stream: OK                         stream: Heuristics.Encrypted.PDF FOUND
enc_hdr.7z               stream: OK                         stream: Heuristics.Encrypted.7Zip FOUND stream: OK                         stream: Heuristics.Encrypted.7Zip FOUND
enc_zipcrypto.zip        stream: OK                         stream: Heuristics.Encrypted.Zip FOUND stream: OK                         stream: Heuristics.Encrypted.Zip FOUND
exact_25MiB.bin          stream: OK                         stream: OK                         stream: OK                         stream: OK                        
hidden_eicar_120m.zip    stream: OK                         stream: OK                         stream: OK                         stream: OK                        
hidden_eicar_40m.zip     stream: OK                         stream: OK                         stream: OK                         stream: OK                        
nested10_eicar.zip       stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND
nested20_eicar.zip       stream: OK                         stream: Heuristics.Limits.Exceeded.MaxRecursion FOUND stream: OK                         stream: Heuristics.Limits.Exceeded.MaxRecursion FOUND
over_25MiB_by1.bin       stream: OK                         stream: OK                         stream: OK                         stream: OK                        
random_40MiB.bin         stream: OK                         INSTREAM size limit exceeded. ERROR [send:BrokenPipeError] stream: OK                         INSTREAM size limit exceeded. ERROR [send:BrokenPipeError]
file                     cav-def-147                        cav-our-147                        cav-def-155                        cav-our-155                       
# cav-def-147 ClamAV 1.4.7/28210/Sun Dec 13 06:26:32 2026
# cav-our-147 ClamAV 1.4.7/28210/Sun Dec 13 06:26:32 2026
# cav-def-155 ClamAV 1.5.5/28210/Sun Dec 13 06:26:32 2026
# cav-our-155 ClamAV 1.5.5/28210/Sun Dec 13 06:26:32 2026
clean.txt                stream: OK                         stream: OK                         stream: OK                         stream: OK                        
eicar.zip                stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND stream: Eicar-Test-Signature FOUND
py_zip64_eicar.zip       stream: OK                         stream: OK                         stream: OK                         stream: OK                        
zip64_forced_eicar.zip   stream: OK                         stream: OK                         stream: OK                         stream: OK                        
zip64_stream_eicar.zip   stream: OK                         stream: OK                         stream: OK                         stream: OK                        
```
</details>

<details><summary>Raw SP-F1 results (all-in-one SeaweedFS and Versity)</summary>

```
seaweed  | core: put If-None-Match:* new key                          | want OK             | got OK                             | PASS
seaweed  | core: get own object, bytes equal                          | want OK             | got OK                             | PASS
seaweed  | core: put If-None-Match:* existing key (refuse)            | want PreconditionFailed | got PreconditionFailed             | PASS
seaweed  |   ...object unchanged after refused put                    | want OK             | got OK                             | PASS
seaweed  | core: put WITHOUT If-None-Match on existing (overwrite)    | want OK             | got OK                             | PASS
seaweed  | core: delete (must be denied)                              | want DENIED         | got AccessDenied                   | PASS
seaweed  |   ...object still there                                    | want OK             | got OK                             | PASS
seaweed  | core: list (must be denied)                                | want DENIED         | got AccessDenied                   | PASS
seaweed  | core: PutObjectAcl(public-read) (must be denied)           | want DENIED         | got AccessDenied                   | PASS
seaweed  | core: CreateMultipartUpload (must be denied)               | want DENIED         | got OK                             | FAIL
seaweed  | core: CopyObject(overwrite) (must be denied)               | want DENIED         | got NoSuchKey                      | FAIL
seaweed  | core: PutBucketAcl(public-read) (must be denied)           | want DENIED         | got AccessDenied                   | PASS
seaweed  | core: PutBucketLifecycle(expire 1d) (must be denied)       | want DENIED         | got AccessDenied                   | PASS
seaweed  | core: DeleteObjects(batch) (must be denied)                | want DENIED         | got OK                             | FAIL
seaweed  | core: PutBucketVersioning (must be denied)                 | want DENIED         | got AccessDenied                   | PASS
seaweed  | core: PutBucketPolicy (must be denied)                     | want DENIED         | got AccessDenied                   | PASS
seaweed  | core: PutBucketCors (must be denied)                       | want DENIED         | got AccessDenied                   | PASS
seaweed  | core: DeleteBucket (must be denied)                        | want DENIED         | got AccessDenied                   | PASS
seaweed  | worker: get                                                | want OK             | got OK                             | PASS
seaweed  | worker: put (must be denied)                               | want DENIED         | got AccessDenied                   | PASS
seaweed  | worker: delete (must be denied)                            | want DENIED         | got AccessDenied                   | PASS
seaweed  | purge: get (must be denied)                                | want DENIED         | got AccessDenied                   | PASS
seaweed  | purge: put (must be denied)                                | want DENIED         | got AccessDenied                   | PASS
seaweed  | purge: list prefix                                         | want OK             | got OK                             | PASS
seaweed  | anonymous: get (must be denied)                            | want DENIED         | got AccessDenied                   | PASS
seaweed  | anonymous: put (must be denied)                            | want DENIED         | got AccessDenied                   | PASS
seaweed  | wrong secret: get (must be denied)                         | want DENIED         | got SignatureDoesNotMatch          | PASS
seaweed  | legacy Read+Write key: put                                 | want OK             | got OK                             | PASS
seaweed  | legacy Read+Write key: delete (is it denied?)              | want DENIED         | got OK                             | FAIL
seaweed  | legacy Read+Write key: list (is it denied?)                | want DENIED         | got AccessDenied                   | PASS
seaweed  | legacy key: CreateMultipartUpload                          | want DENIED         | got OK                             | FAIL
seaweed  | legacy key: CopyObject(overwrite)                          | want DENIED         | got NoSuchKey                      | FAIL
seaweed  | legacy key: DeleteObjects(batch)                           | want DENIED         | got OK                             | FAIL
seaweed  | legacy key: PutBucketVersioning                            | want DENIED         | got AccessDenied                   | PASS
seaweed  | legacy key: PutBucketPolicy                                | want DENIED         | got AccessDenied                   | PASS
seaweed  | legacy key: PutBucketAcl(public-read)                      | want DENIED         | got AccessDenied                   | PASS
seaweed  | legacy key: PutBucketCors                                  | want DENIED         | got AccessDenied                   | PASS
seaweed  | legacy key: DeleteBucket                                   | want DENIED         | got AccessDenied                   | PASS
seaweed  | legacy key: PutObjectAcl(public-read)                      | want DENIED         | got AccessDenied                   | PASS
seaweed  | legacy key: PutBucketLifecycle(expire 1d)                  | want DENIED         | got AccessDenied                   | PASS
seaweed  | purge: delete                                              | want OK             | got OK                             | PASS
seaweed  |   ...head after delete                                     | want NotFound       | got NotFound                       | PASS
seaweed  |   ...absent from listing                                   | want 0              | got 0                              | PASS
seaweed  |   ...put If-None-Match:* after delete allowed              | want OK             | got OK                             | PASS
seaweed  | 20 concurrent If-None-Match puts: winners=1 refused=19 other=map[] | want 1              | got 1                              | PASS
seaweed  |   aborted upload client error: Put "https://seaweed:8443/files/t/tenantA/8c64ecadf7cfbbe9": client died
seaweed  | aborted PUT (5 of 25 MiB, conn cut): head                  | want NotFound       | got NotFound                       | PASS
seaweed  | aborted PUT: absent from listing                           | want 0              | got 0                              | PASS
seaweed  | stream 25 MiB non-seekable over TLS, SDK default checksums | want OK             | got OK                             | PASS
seaweed  |   ...streamed read back, sha256 equal                      | want OK             | got OK                             | PASS
seaweed  | STREAM_KEY t/tenantA/2617144f29df5464
versity  | core: put If-None-Match:* new key                          | want OK             | got OK                             | PASS
versity  | core: get own object, bytes equal                          | want OK             | got OK                             | PASS
versity  | core: put If-None-Match:* existing key (refuse)            | want PreconditionFailed | got PreconditionFailed             | PASS
versity  |   ...object unchanged after refused put                    | want OK             | got OK                             | PASS
versity  | core: put WITHOUT If-None-Match on existing (overwrite)    | want OK             | got OK                             | PASS
versity  | core: delete (must be denied)                              | want DENIED         | got AccessDenied                   | PASS
versity  |   ...object still there                                    | want OK             | got OK                             | PASS
versity  | core: list (must be denied)                                | want DENIED         | got AccessDenied                   | PASS
versity  | core: PutBucketVersioning (must be denied)                 | want DENIED         | got AccessDenied                   | PASS
versity  | core: PutBucketPolicy (must be denied)                     | want DENIED         | got AccessDenied                   | PASS
versity  | core: PutBucketAcl(public-read) (must be denied)           | want DENIED         | got AccessDenied                   | PASS
versity  | core: PutBucketCors (must be denied)                       | want DENIED         | got AccessDenied                   | PASS
versity  | core: DeleteBucket (must be denied)                        | want DENIED         | got AccessDenied                   | PASS
versity  | core: CopyObject(overwrite) (must be denied)               | want DENIED         | got NoSuchKey                      | FAIL
versity  | core: PutBucketLifecycle(expire 1d) (must be denied)       | want DENIED         | got NotImplemented                 | FAIL
versity  | core: PutObjectAcl(public-read) (must be denied)           | want DENIED         | got AccessDenied                   | PASS
versity  | core: CreateMultipartUpload (must be denied)               | want DENIED         | got OK                             | FAIL
versity  | core: DeleteObjects(batch) (must be denied)                | want DENIED         | got OK                             | FAIL
versity  | worker: get                                                | want OK             | got OK                             | PASS
versity  | worker: put (must be denied)                               | want DENIED         | got AccessDenied                   | PASS
versity  | worker: delete (must be denied)                            | want DENIED         | got AccessDenied                   | PASS
versity  | purge: get (must be denied)                                | want DENIED         | got AccessDenied                   | PASS
versity  | purge: put (must be denied)                                | want DENIED         | got AccessDenied                   | PASS
versity  | purge: list prefix                                         | want OK             | got OK                             | PASS
versity  | anonymous: get (must be denied)                            | want DENIED         | got AccessDenied                   | PASS
versity  | anonymous: put (must be denied)                            | want DENIED         | got AccessDenied                   | PASS
versity  | wrong secret: get (must be denied)                         | want DENIED         | got SignatureDoesNotMatch          | PASS
versity  | purge: delete                                              | want OK             | got OK                             | PASS
versity  |   ...head after delete                                     | want NotFound       | got NotFound                       | PASS
versity  |   ...absent from listing                                   | want 0              | got 0                              | PASS
versity  |   ...put If-None-Match:* after delete allowed              | want OK             | got OK                             | PASS
versity  | 20 concurrent If-None-Match puts: winners=1 refused=19 other=map[] | want 1              | got 1                              | PASS
versity  |   aborted upload client error: Put "https://versity:7070/files/t/tenantA/f991a0b88cb822a4": client died
versity  | aborted PUT (5 of 25 MiB, conn cut): head                  | want NotFound       | got NotFound                       | PASS
versity  | aborted PUT: absent from listing                           | want 0              | got 0                              | PASS
versity  | stream 25 MiB non-seekable over TLS, SDK default checksums | want OK             | got OK                             | PASS
versity  |   ...streamed read back, sha256 equal                      | want OK             | got OK                             | PASS
versity  | STREAM_KEY t/tenantA/6203b54fbe05e1a8
```
</details>
