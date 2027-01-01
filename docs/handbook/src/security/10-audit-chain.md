---
title: "10. Audit chain and offline verify"
section: security
status: delivered
normative: docs/architecture/audit-verify.md
sources: [docs/architecture/audit-verify.md, docs/architecture/audit-sealer.md, internal/audit, cmd/nava, docs/acceptance/S13/README.md, docs/adr/ADR-004-audit-log.md, docs/security/accepted-risks.md, internal/ai/runview/chain.go, internal/ai/agent/turnhash.go, docs/adr/ADR-012-E6-one-key-per-agent-run.md]
evidence: [docs/acceptance/S13/README.md]
adrs: [ADR-004, ADR-004-E1, ADR-004-E10, ADR-007, ADR-012-E6]
stories: [S13, S15, S16, S23, S39]
tables: [audit_log, audit_chain_head, agent_run, agent_turn]
packages: [internal/audit, cmd/nava, internal/ai/runview]
tests: [TestEnvelopeV1BytesFrozen, TestEnvelopeV1CarryingAV2MemberIsRejected, TestEnvelopeV2MembersAreHashed, TestEnvelopeV2MixedChain, TestDiffNULEscapedMember, TestDiffNULEscapedEncodings, TestAdversarialTenantRelabelBreaksChain, TestSealTenantIsolation, TestConcurrentSealersNeverDuplicateSeq, TestChainBreaks, TestEveryFieldIsHashed, TestGoldenVectorsTampered, TestTamperedExportsFail, TestFilteredExportsVerify, TestUnfilteredExportVerifies, TestSeqDuplicateAndMissing, TestAfterSeqAnchorsOnThatSeq, TestStubsOmitted, TestExitCodes, TestHelpDocumentsExitCodes, TestImportBoundary, TestOfflineImports, TestAppendTenantFromTransaction, TestAppendNoTenant, TestUnsealedTenantMismatch, TestVerify, TestAIRunChain]
---

## Boundary

Each tenant's audit entries are sealed into **its own** hash chain. Anyone
holding an export can check it **offline**, with no access to the platform,
and any edit, deletion, reordering, relabelling to another tenant, or
unrecorded erasure is reported as tampered.

## Enforcement point

- **Append.** `internal/audit` takes the tenant from the transaction
  (`TenantOf`), never from a parameter; with no tenant it writes nothing.
- **Seal.** The sealer assigns each tenant's entries a gapless `seq` and links
  each entry hash to the previous one, per tenant, under that tenant's head
  lock. The tenant id is part of the hashed envelope, so moving an entry to
  another tenant breaks the chain.
- **Verify.** `nava audit verify <file>` (`cmd/nava`, package
  `internal/audit/verify`) streams the export once and recomputes every hash.
  It links no network, database or platform package other than the chain and
  verify packages, so it runs on an auditor's machine.

**The one optional envelope member (ADR-004-E10).** Every envelope member is
always emitted except `diff_nul_escaped`, which the canonical form writes as
`"diff_nul_escaped":true` only when the column is true and omits when it is
false. Every row written before E10 is false, so its canonical bytes, its
`envelope_sha256` and its `entry_hash` are unchanged and old chains verify as
they did: no cut-over, no envelope version, no re-hash. One value has one
encoding: absent is false, `true` is true, and `false` or `null` is
`malformed_line`. Flipping the column or stripping the member from a line
gives `envelope_sha256_mismatch`. Proof: `TestDiffNULEscapedMember`,
`TestDiffNULEscapedEncodings`, and the `diff_nul_escaped` set-and-cleared
lines in the tampered vectors.

## Envelope v2 (S23)

ADR-007 D5 (TICK-817) adds the first envelope version. A v2 envelope carries
two more members, `envelope_version: 2` and `via_client_id` (the host app the
change came through, or `null` for a first-party request), and both are
hashed into `envelope_sha256`. A v1 envelope is exactly the bytes it was
sealed as: it carries neither member, and a v1 line that carries one is
refused (`TestEnvelopeV1CarryingAV2MemberIsRejected`,
`TestEnvelopeV1BytesFrozen`). One tenant's chain mixes v1 entries (before the
upgrade) and v2 entries (after it); the export and `nava audit verify` accept
the mix (`TestEnvelopeV2MixedChain`). Flipping `via_client_id` or relabelling
a v2 entry as v1 gives `envelope_sha256_mismatch`
(`TestEnvelopeV2MembersAreHashed`, the `envelope-v2-*` vectors under
`internal/audit/verify/testdata/csv`). The S23 kit verified a real mixed
chain: 4 v1 and 8 v2 entries, exit 0.

| Outcome | Exit | When |
|---|---|---|
| `pass` | 0 | every check holds |
| `tampered` | 1 | the first failing check, with its reason code |
| (usage) | 2 | bad arguments, unreadable file |
| `pending` | 3 | an erased entry is listed only by an unsealed erase entry |
| `unverifiable` | 4 | a `stubs=false` file, honestly flagged |
| `empty` | 5 | no sealed entry in the window |

The table is from the normative
[audit-verify.md](../../../architecture/audit-verify.md#outcomes-and-exit-codes).

```mermaid
sequenceDiagram
    participant F as Forger (edits an export, or the table)
    participant X as Export file (JSONL / CSV)
    participant V as nava audit verify (offline)
    F->>X: change a byte, delete a line, or relabel an entry to tenant B
    X->>V: stream once
    V->>V: recompute envelope and entry hashes, seq, anchor
    V-->>F: tampered (exit 1), with the reason code of the first failure
    Note over V: an erasure without a sealed erase entry is also tampered, an unsealed one is pending
```

## The turns of an AI run (S39)

Each AI run has a small hash chain of its own. It is separate from the tenant's audit chain, and `nava audit verify` doesn't check it.

- **How it is made.** An exchange with the AI, a turn, is stored with a hash over its own fields and the hash before it. The last hash is also on the run, as `chain_head`.
- **How it is checked.** [The AI run view](../system/ai-run-view.md) computes the chain again on every read, with the function that wrote it (`agent.TurnRow.Hash`), and answers `chain_verified`. It is true only if no turn is missing, each hash fits and the last one is `chain_head` (`TestVerify`).
- **After the texts are deleted** it still works: the chain covers a hash of each text, not the text (`TestAIRunChain`).
- **What it doesn't show.** A change to a text alone, because the API can't read the run's key that the text's hash needs (AR-TICK-1348-02). And someone who can write the turns and the run can write a new chain that fits.

## Proving tests

| Attack | Test |
|---|---|
| Relabel an entry to another tenant | `TestAdversarialTenantRelabelBreaksChain`, `TestUnsealedTenantMismatch` |
| Sealers of two tenants, or two sealers of one tenant | `TestSealTenantIsolation`, `TestConcurrentSealersNeverDuplicateSeq` |
| Change any field | `TestEveryFieldIsHashed`, `TestChainBreaks` |
| Flip or strip `diff_nul_escaped` (E10) | `TestDiffNULEscapedMember`, `TestDiffNULEscapedEncodings` |
| Byte edits, deleted or duplicated lines, re-anchoring | `TestGoldenVectorsTampered`, `TestTamperedExportsFail`, `TestSeqDuplicateAndMissing`, `TestAfterSeqAnchorsOnThatSeq` |
| Honest exports still verify | `TestFilteredExportsVerify`, `TestUnfilteredExportVerifies`, `TestStubsOmitted` |
| Change a turn of an AI run, or a hash in its chain | `TestVerify`, `TestAIRunChain` |
| Exit codes are stable and documented | `TestExitCodes`, `TestHelpDocumentsExitCodes` |
| The verifier stays offline | `TestImportBoundary`, `TestOfflineImports` |
| Append takes the tenant only from the transaction | `TestAppendTenantFromTransaction`, `TestAppendNoTenant` |

## Fixture that turns it red

The golden tampered vectors (`internal/audit/chain/vectors`) are committed
export files that must each fail with a fixed reason code; an honest vector
set must pass. The S13 acceptance run shows the same by hand with the built
binary: an untouched export exits 0, a byte-edited one and a line-deleted one
exit 1 (see [S13 acceptance](../../../acceptance/S13/README.md)).

## Accepted risks

AR-TICK-409-01 is the main one: the chain has no external anchor in M1, so the
database owner or migrator could rewrite a whole tenant's chain consistently.

<!-- gen:accepted-risks ids=AR-TICK-409-01,AR-TICK-409-02,AR-TICK-422-01 -->

## Related

- [Exports and erasure](08-exports-erasure.md).
- [Audit tables](../database/audit.md).
