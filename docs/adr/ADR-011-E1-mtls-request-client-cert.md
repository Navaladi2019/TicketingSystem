---
type: adr-erratum
id: ADR-011-E1
title: "Erratum E1 to ADR-011: mtls-pinned uses tls.RequestClientCert (RequestAnyClientCert does not exist), and the pin is checked per request in the handler"
status: ACCEPTED
date: 2026-12-08
accepted: 2026-12-08 (Solution Architect verdict, TICK-1315, on the Technical Architect's S1 report, comment 01a2556b-1f8f-777b-9730-c96cacec5210)
issue: TICK-1315
rfc: none (erratum from spike S1; RFC-029 stays archived as written)
supersedes: none
amends: "[[ADR-011-inbound-caller-identity]] D7, the `mtls-pinned` sentence; RFC-029 D27-6 and T11 (archived, not edited)"
source: "TICK-1315 Spike S1 (Technical Architect), finding E1"
evidence: "docs/adr/ADR-011/E1/technical-architect-spike/report.md; mtls_spike_test.go.txt (12 tests, go1.27.4, -race, all PASS, mutation-checked)"
deciders: "Technical Architect (proposed the wording in the S1 report); Solution Architect (author; verdict); CTO (no tie-break needed, nothing contested)"
---

# ADR-011 erratum E1: `mtls-pinned` uses `tls.RequestClientCert`

> **Status: ACCEPTED** on 2026-12-08 by the Solution Architect (TICK-1315), under the merge policy set by vknavaladi. The Technical Architect proposed this exact wording in the Spike S1 report. Nothing is contested, so no CTO tie-break was needed. **The design is unchanged: D1 has no change, and D7 changes only in wording.**
>
> **Invariants source.** As in ADR-011: ADR-001 §1 I1 to I9, because the project description defines none. This erratum changes no behaviour. It makes the text match I2 (the tenant comes only from a platform-verified source) as the spike verified it.

## In plain words

- **What was wrong:** ADR-011 D7 says the `mtls-pinned` scheme uses `RequestAnyClientCert`. Go has no constant with that name, so code written from the ADR does not compile.
- **What changes:** the name is corrected to `tls.RequestClientCert`. This mode asks the caller for a certificate, does not require one, and does not check it against a CA. The ADR now also says *where* the pin is checked: on every request, in the handler.
- **What you'll see:** nothing. No code exists yet; P12-05 (TICK-1319) builds it from this text.

## Decision

ADR-011 D7, the `mtls-pinned` sentence, now reads:

> **`mtls-pinned`** uses `tls.RequestClientCert` (the certificate is requested, no chain is verified) and one or two SPKI SHA-256 pins, checked per request in the handler. There is no CA trust and no certificate header. Only per-endpoint certificates qualify.

Three constraints from S1 are now normative for P12-05:

1. **E1-1, client-auth mode.** `ClientAuth: tls.RequestClientCert`. Not `RequireAnyClientCert`: `hmac-sha256` and `provider-jwt` endpoints share the listener and send no certificate.
2. **E1-2, where the pin is checked.** On every request, after routing by `endpoint_id`, from `r.TLS.PeerCertificates[0].RawSubjectPublicKeyInfo`, compared in constant time against that endpoint's one or two pins. Never in `VerifyPeerCertificate` (skipped on resumed connections) or `VerifyConnection` (has no `endpoint_id`), and never cached per connection. A failure is the uniform 401 of D12.
3. **E1-3, PROXY v2.** Parsed in a `net.Listener` wrapper *under* `tls.NewListener`. It refuses non-ingress sources and connections without a v2 header (D1) and discards every TLV, `PP2_TYPE_SSL` included. Using `github.com/pires/go-proxyproto` instead of the stdlib parser is a new dependency that needs Solution Architect approval.

Session tickets stay on with Go's automatic key rotation (no `SessionTicketKey`). The reference `tls.Config` and check are in the S1 report, section "What TICK-1319 P12-05 must use".

## Why

| Question (S1) | Answer | Test |
|---|---|---|
| Is the certificate present on a resumed TLS 1.2 / 1.3 connection? | Yes. Go restores `PeerCertificates` from the ticket. A resumed session cannot open another endpoint or survive pin rotation, because the check is per request. | `TestResumptionTLS13/12`, `TestResumptionNoCertSessionStaysUnauthenticated` |
| One keep-alive or HTTP/2 connection, two endpoints? | Checked per request: 6 sequential and 200 concurrent requests on 1 connection, 0 wrong verdicts. | `TestReuseHTTP11KeepAlive`, `TestReuseHTTP2`, `TestReuseHTTP2ConcurrentStreams` |
| Behind PROXY v2, is the certificate the TLS one, never a header? | Yes. A forged `PP2_TYPE_SSL` TLV and five certificate headers get 401. | `TestProxyV2CertIsFromTLSNotHeaders`, `...RefusedFromUntrustedSource`, `...MissingHeaderRefused`, `...WithResumption` |
| Can the pin check live in `VerifyPeerCertificate`? | No. It ran once for 3 connections (1 full, 2 resumed). | `TestVerifyPeerCertificateSkippedOnResumption` |

Mutation checks: caching the verdict per connection fails the three reuse tests; accepting a certificate header fails the PROXY test.

## Options considered

| Option | Verdict |
|---|---|
| **Correct D7's wording to `tls.RequestClientCert` by erratum, and state the per-request check** | **Chosen.** Matches the spike and the intent of D7. |
| `tls.RequireAnyClientCert` | Rejected: HMAC and provider-JWT endpoints on the same listener send no certificate and would fail the handshake. |
| `tls.VerifyClientCertIfGiven` with a CA pool | Rejected: D7 is "no CA trust"; pins are the trust anchor. |
| Disable session tickets "to be safe" | Rejected: not needed (S1 Q1), and costs a full handshake per connection. |
| Edit ADR-011 or RFC-029 in place | Rejected: signed and archived text stays as written; errata record corrections. |

## Competitive Gate (ADR-008)

**Result:** N/A. A wording erratum: it corrects a Go constant name and states where an already-decided check runs. It changes no access decision and moves no product axis.

## Consequences

- No ADR plan or new task. TICK-1319 P12-05 copies the `tls.Config` and the per-request check from the S1 report into its interface notes before release (TICK-1315 acceptance criterion 2, Technical Lead), and may keep `internal/inbound/spike/mtls_spike_test.go` as its regression suite.
- No residual risk added. The design-level residuals of ADR-011 are unchanged.
- Handbook: when the `nava-inbound` page is written, it describes `tls.RequestClientCert` and the per-request pin check.
