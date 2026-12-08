# Spike S1: inbound mTLS pin check under resumption, connection reuse and PROXY v2

*Measured 2026-12-08, go1.27.4, TICK-1315.* Design: ADR-011 D1, D7. Test: `internal/inbound/spike/mtls_spike_test.go`.

**Verdict: confirmed sound, with one wording erratum on D7.** The per-endpoint SPKI pin check holds in all three cases, as long as it runs per request in the handler and reads `r.TLS.PeerCertificates`. **D1: no change. D7: one wording erratum (E1 below), the design itself is unchanged.**

**Setup:** go1.27.4 windows/amd64 (the repo's `toolchain` pin), only stdlib `crypto/tls` and `net/http` (h2 is the bundled one), 16 logical CPUs, laptop, loopback. 12 tests, `go test -race -count=1`, all PASS in 3.4 s. Spike code, committed as `internal/inbound/spike/mtls_spike_test.go` (P12-05 may keep it as its regression suite).

## Answers

| # | Question | Answer | Evidence (Known) |
|---|---|---|---|
| Q1 | Is `PeerCertificates` populated on a resumed connection? | **Yes**, on TLS 1.3 PSK and TLS 1.2 tickets. Tickets can stay on. | `TestResumptionTLS13/12`: second connection `DidResume=true, NCerts=1, 202`. Source: go1.27.4 `crypto/tls/handshake_server.go:546` and `handshake_server_tls13.go:425` set `c.peerCertificates = sessionState.peerCertificates`. |
| Q1a | Can a resumed session open a *different* endpoint, or survive a pin rotation? | **No**, because the pin is checked per request. | Same tests: resumed cert A → `ep-b` = 401. After A's pin is removed from `ep-a`, a resumed session minted while A was pinned = 401. |
| Q1b | Does a session with **no** client cert resume, and what does it show? | Yes, it resumes (cert not required), with `NCerts=0` → 401. Safe. | `TestResumptionNoCertSessionStaysUnauthenticated`. Source: `handshake_server.go:508-512`, resumption only refused when the mode *requires* a cert. |
| Q1c | TLS 1.2 **session-id** resumption? | **N/A**: the Go server supports only ticket resumption. | `crypto/tls/common.go:392-394` (ClientSessionCache doc). |
| Q2 | One keep-alive / h2 connection, two `endpoint_id`s: is the check per request? | **Yes**, with the recommended check. | `TestReuseHTTP11KeepAlive`, `TestReuseHTTP2`: 6 requests alternating `ep-a`/`ep-b`/unknown on **exactly 1** server connection (`ConnState` count = 1, `GotConn.Reused=true`), verdicts 202/401/202/401/401/202. `TestReuseHTTP2ConcurrentStreams`: 200 concurrent streams, mixed endpoints, 1 connection, 0 wrong verdicts, `-race` clean. |
| Q3 | Behind PROXY v2, is the cert the one presented in TLS and never a header? | **Yes.** The PROXY header is stripped *before* `tls.NewListener`. TLVs (including `PP2_TYPE_SSL`, 0x20) and `X-Client-Cert` / `X-Forwarded-Client-Cert` / `Ssl-Client-Cert` / `Client-Cert` are never read. | `TestProxyV2CertIsFromTLSNotHeaders`: cert A → 202, cert B → 401, no cert + forged SSL TLV carrying A's DER + all five headers with A's PEM → 401. `TestProxyV2RefusedFromUntrustedSource`, `TestProxyV2MissingHeaderRefused`: connection closed before TLS. `TestProxyV2WithResumption`: PROXY + resumption + per-endpoint check hold together. |

**The tests fail if the unsafe behaviour returns (mutation-checked, Known):**
- Caching the verdict per connection (keyed by `RemoteAddr`) → `TestReuseHTTP11KeepAlive`, `TestReuseHTTP2`, `TestReuseHTTP2ConcurrentStreams` fail with `UNSAFE: req 1 ep-b on shared conn: got 202 want 401`.
- Accepting an `X-Client-Cert` header → `TestProxyV2CertIsFromTLSNotHeaders` fails with `UNSAFE: forged TLV/headers accepted: 202`.
- Doing the pin check in `VerifyPeerCertificate` → not safe on resumption: `TestVerifyPeerCertificateSkippedOnResumption` shows it runs **once** for 3 connections (1 full + 2 resumed), while `VerifyConnection` runs 3 times (TLS 1.2 and 1.3). It is also connection-level, so it cannot know the request's `endpoint_id`.

## Findings

- **non-blocking (E1, D7 wording erratum).** `tls.RequestAnyClientCert` does not exist in Go (go1.27.4 `crypto/tls/common.go:358-375`; the build fails with `undefined: tls.RequestAnyClientCert`). The intended mode, "request any cert, verify no chain", is **`tls.RequestClientCert`**. `RequireAnyClientCert` is wrong here, because `hmac-sha256` and `provider-jwt` endpoints share the listener and send no cert. Proposed D7 text: "**`mtls-pinned`** uses `tls.RequestClientCert` (the cert is requested, no chain is verified) and one or two SPKI SHA-256 pins, checked per request in the handler." This is a wording erratum, not a design change. Solution Architect: please fold it in as you see fit.
- **confirmed sound.** Leave session tickets enabled. Go refuses to resume a session whose cached client cert has expired (`handshake_server.go:516`, `handshake_server_tls13.go:370`). Don't set `SessionTicketKey`: Go then rotates ticket keys daily and drops them after 7 days (`common.go:756-758`). Per-replica keys mean no cross-replica resumption, which is harmless.
- **confirmed sound.** TLS renegotiation is off by default on the Go server, so the peer cert cannot change during a connection. TLS 1.3 post-handshake auth is not implemented in Go. **Inferred:** this is the reason `r.TLS` is stable for the whole connection, and the per-request check does not rely on it anyway.
- **non-blocking (for P12-05).** PROXY v2 parsing must happen in a `net.Listener` wrapper that sits *under* `tls.NewListener`. It must refuse non-ingress sources and connections without a v2 header (D1), and it must discard every TLV. The spike uses a ~40-line stdlib parser. If P12-05 adds `github.com/pires/go-proxyproto` instead, that is a new dependency for the Solution Architect to approve. Set its policy to `REQUIRE` for the ingress CIDR and `REJECT` for everyone else, and never read `PP2_TYPE_SSL`.

## What TICK-1319 P12-05 must use (copy into its interface notes)

```go
tlsCfg := &tls.Config{
    MinVersion:   tls.VersionTLS12,
    Certificates: []tls.Certificate{serverCert},
    ClientAuth:   tls.RequestClientCert, // request, never verify a chain (D7). NOT RequireAnyClientCert: shared listener.
    NextProtos:   []string{"h2", "http/1.1"},
    // SessionTicketsDisabled: false (default): safe, PeerCertificates restored on resumption.
    // No VerifyPeerCertificate / VerifyConnection pin logic: skipped on resumption / no endpoint_id.
    // No SessionTicketKey: keep Go's automatic rotation.
}
ln := tls.NewListener(proxyV2Listener{inner, ingressCIDRs /* REQUIRE from ingress, reject others, drop all TLVs */}, tlsCfg)

// In the handler, after routing by endpoint_id, on EVERY request (never cached per connection):
func verifyMTLSPin(r *http.Request, pins [][32]byte /* current, previous */) bool {
    if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 || len(pins) == 0 {
        return false
    }
    got := sha256.Sum256(r.TLS.PeerCertificates[0].RawSubjectPublicKeyInfo)
    ok := 0
    for _, p := range pins {
        ok |= subtle.ConstantTimeCompare(got[:], p[:])
    }
    return ok == 1 // false → the uniform 401 of D12
}
```

## How to rerun

`go test -race -count=1 -v ./internal/inbound/spike/` (about 3 s, no CPU slot needed). For the mutation check, swap `verifyMTLSPin` for one that caches by `r.RemoteAddr`; the three reuse tests must fail.

Measured 2026-12-08, go1.27.4, TICK-1315.
