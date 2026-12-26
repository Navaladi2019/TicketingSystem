<!-- Archived from TICK-704 comment 01a2af65-0413-7f0b-8b35-0c058ca61f74, 2026-12-25T22:49:22Z. Mention links are shown as plain names. -->

## Re-check, RFC-051 rev 1 (Technical Architect)

**Both blocking items are resolved.** `GotConn` is confirmed as the test for `not_sent`. Refusing the two idempotency headers is only **partly confirmed**: it is enough over HTTP/1.1, but over HTTP/2 Go can resend a `once` POST without either header. Our outbound client turns HTTP/2 on, so the ADR needs one line about it (below). That line is a correction of the stated fact, not a new objection.

| Item | Result | Why |
|---|---|---|
| **TA-B1** retry cut-off | **resolved** | A call row is never older than its trigger, the database clock refuses any send 6 days after the trigger, and rows live 7 days. So no `once` call can be sent again after its row is purged, however the activity is configured. The 24 h `ScheduleToClose` test is now a second safeguard (section 10, item 2). Clarification for the ADR text, not an objection: the claim from `not_sent` back to `started` is also a claim and needs the same `now()` check. It can't send twice, because a `not_sent` row was never sent. |
| **TA-B2** where the execution id is made | **resolved** | It is an activity input, derived in workflow code from the trigger, never from `RunID` (D5). Deriving it is better than `SideEffect`, which is what I proposed: resetting the workflow to a point before the side effect would make a new id. |

### Fact 1: `GotConn` never fired, so nothing was written. **confirmed**

Go 1.27.5 (`go.mod`: `toolchain go1.27.5`), `net/http` source:
- **HTTP/1.1:** the transport calls `trace.GotConn` while getting the connection (`transport.go:1389-1390` for an idle connection, `:1410-1411` for a new one). That happens before `persistConn.roundTrip` hands the request to the write loop.
- **HTTP/2:** `http2Transport.RoundTripOpt` calls `http2traceGotConn` (`h2_bundle.go:7621`) before `cc.RoundTrip(req)` writes anything. The comment at `transport.go:1388` says so ("HTTP/2 calls trace.GotConn itself").
- So no byte can reach the server without `GotConn` firing first. The rule errs in the safe direction: a connection that was ready but never written to counts as sent and returns `outcome_unknown`.
- **For the build:** set the flag with `atomic.Bool` from the hook. Keep it for the whole `Do` call, because Go retries inside the transport and `GotConn` fires on each try. The RFC's "ever ready" already says this.

### Fact 2: refusing `Idempotency-Key` and `X-Idempotency-Key` stops Go resending. **true for HTTP/1.1 only**

- **HTTP/1.1, confirmed.** `persistConn.shouldRetryRequest` (`transport.go:704-745`) resends on a reused connection only in two cases:
  - nothing was written (`nothingWrittenError`), which is safe;
  - `req.isReplayable()` is true. For a POST that needs one of the two headers (`request.go:1506-1519`).
- **Watch the header check:** `Header.has` tests whether the map key is present, not its value. A key set to `nil` is never sent, yet still makes Go resend. So `nava-worker` must never add either key to the map, not even empty. Refusing it in the API doesn't cover that.
- **HTTP/2, not confirmed.** `telemetry.NewOutboundClient` sets `ForceAttemptHTTP2: true` (`internal/platform/telemetry/outbound.go:212`). The HTTP/2 retry path, `http2shouldRetryRequest` / `http2canRetryError` (`h2_bundle.go:7672-7716`), **never looks at the method or the headers.** If the body can be rewound (`GetBody`), it resends up to 6 times after a `GOAWAY`, a `REFUSED_STREAM`, or a `PROTOCOL_ERROR` reset from the peer.
- **Spike result** (Go 1.27.5, `x/net v0.64.0`, loopback, a raw HTTP/2 server that reads the whole request and then resets the stream). A POST with a `bytes.Reader` body (`GetBody` set) and **no idempotency header**:

| Server reset | Requests the server received |
|---|---|
| `REFUSED_STREAM` | **5** (retried with backoff until the 10 s client timeout) |
| `PROTOCOL_ERROR` | 1 (the `http2errFromPeer` exception didn't trigger here) |
| `INTERNAL_ERROR` (control) | 1 |
| no body, `PROTOCOL_ERROR` | 1 |
| body without `GetBody`, `PROTOCOL_ERROR` | 1 |

**What this means:** HTTP/2 says a server that sends `REFUSED_STREAM`, or a `GOAWAY` above the stream id, has not processed the request (RFC 9113 §8.7). A conforming server therefore still sees our POST act once. But "at most once" then depends on how the outside system and its proxies behave, not on our code, and CI-C5 counts what arrives, not what acts. **Proposed ADR text (one line in D6):** "`once` calls use a client limited to HTTP/1.1 (`Transport.Protocols` with only `SetHTTP1`), so Go's HTTP/2 retries can't resend them; `repeatable` and `keyed` keep HTTP/2." CI-C5d gains one case: an HTTP/2 server that answers `REFUSED_STREAM` after reading the request, with `once` giving exactly one request. Passing the body without `GetBody` would also work, but a later change could quietly undo it (`http.NewRequest` sets `GetBody` for `bytes.Reader`), and a POST with no body is retried anyway (`h2_bundle.go:7678`). So I prefer the HTTP/1.1 client.

### `request_hash`: plain SHA-256

That's fine from my side. My n2 was a nit, and the readers of the column (`nava_worker`, `nava_purge`) are the same as for the content behind it. Whether to keep the HMAC is Security's call, as the CTO wrote.

<details><summary>Spike code and how to rerun (throwaway, not for the repo)</summary>

Run with `GOFLAGS=-mod=mod GOTOOLCHAIN=go1.27.5 go test -count=1 -v ./...` in a directory whose `go.mod` contains `module spikeh2`, `go 1.27.0` and `require golang.org/x/net v0.64.0`. It runs on loopback only and takes about 30 s of wall time on one core. It is a correctness probe, not a benchmark.

```go
package spikeh2

// Hypothesis: with ForceAttemptHTTP2 (as telemetry.NewOutboundClient sets),
// Go 1.27.5 resends a POST that has no Idempotency-Key header when the server
// reads the whole request and then answers RST_STREAM(PROTOCOL_ERROR).
// Pass = server counts 1 request per POST. Fail = more than 1.

import (
	"bytes"
	"crypto/tls"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/net/http2"
	"golang.org/x/net/http2/hpack"
)

// h2 server that reads HEADERS + full DATA, then resets with the given code.
func serve(t *testing.T, code http2.ErrCode, count *atomic.Int32) string {
	cert := httptest.NewTLSServer(http.NotFoundHandler()) // only for its cert
	cfg := cert.TLS.Clone()
	cert.Close()
	cfg.NextProtos = []string{"h2"}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				buf := make([]byte, len(http2.ClientPreface))
				if _, err := c.Read(buf); err != nil {
					return
				}
				fr := http2.NewFramer(c, c)
				fr.ReadMetaHeaders = hpack.NewDecoder(4096, nil)
				fr.WriteSettings()
				for {
					f, err := fr.ReadFrame()
					if err != nil {
						return
					}
					switch f := f.(type) {
					case *http2.SettingsFrame:
						if !f.IsAck() {
							fr.WriteSettingsAck()
						}
					case *http2.DataFrame:
						if f.StreamEnded() {
							count.Add(1) // whole request received
							fr.WriteRSTStream(f.StreamID, code)
						}
					case *http2.MetaHeadersFrame:
						if f.StreamEnded() { // no body
							count.Add(1)
							fr.WriteRSTStream(f.StreamID, code)
						}
					}
				}
			}(c)
		}
	}()
	return "https://" + ln.Addr().String() + "/x"
}

func client() *http.Client {
	return &http.Client{Timeout: 10 * time.Second, Transport: &http.Transport{
		DialContext:       (&net.Dialer{}).DialContext,
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true}, // spike only, loopback
		ForceAttemptHTTP2: true,
	}}
}

func h1client() *http.Client {
	tr := &http.Transport{
		DialContext:       (&net.Dialer{}).DialContext,
		TLSClientConfig:   &tls.Config{InsecureSkipVerify: true},
		ForceAttemptHTTP2: true,
	}
	var p http.Protocols
	p.SetHTTP1(true)
	tr.Protocols = &p
	return &http.Client{Timeout: 10 * time.Second, Transport: tr}
}

func run(t *testing.T, name string, code http2.ErrCode, c *http.Client, mk func(u string) *http.Request) {
	var n atomic.Int32
	u := serve(t, code, &n)
	resp, err := c.Do(mk(u))
	if resp != nil {
		resp.Body.Close()
	}
	time.Sleep(200 * time.Millisecond)
	t.Logf("%-58s server_received=%d err=%v", name, n.Load(), err)
}

func TestResend(t *testing.T) {
	bytesBody := func(u string) *http.Request { // GetBody set by NewRequest
		r, _ := http.NewRequest("POST", u, bytes.NewReader([]byte(`{"a":1}`)))
		return r
	}
	opaqueBody := func(u string) *http.Request { // GetBody nil
		r, _ := http.NewRequest("POST", u, struct{ *strings.Reader }{strings.NewReader(`{"a":1}`)})
		r.ContentLength = 7
		return r
	}
	noBody := func(u string) *http.Request {
		r, _ := http.NewRequest("POST", u, nil)
		return r
	}
	run(t, "h2 POST bytes body, RST PROTOCOL_ERROR", http2.ErrCodeProtocol, client(), bytesBody)
	run(t, "h2 POST bytes body, RST REFUSED_STREAM", http2.ErrCodeRefusedStream, client(), bytesBody)
	run(t, "h2 POST bytes body, RST INTERNAL_ERROR (control)", http2.ErrCodeInternal, client(), bytesBody)
	run(t, "h2 POST no body, RST PROTOCOL_ERROR", http2.ErrCodeProtocol, client(), noBody)
	run(t, "h2 POST opaque body (GetBody nil), RST PROTOCOL_ERROR", http2.ErrCodeProtocol, client(), opaqueBody)
	run(t, "h1-only client POST bytes body (server speaks h2 only)", http2.ErrCodeProtocol, h1client(), bytesBody)
}
```

Raw output:
```
h2 POST bytes body, RST PROTOCOL_ERROR                     server_received=1 err=... stream error: stream ID 1; PROTOCOL_ERROR; received from peer
h2 POST bytes body, RST REFUSED_STREAM                     server_received=5 err=... context deadline exceeded (Client.Timeout exceeded while awaiting headers)
h2 POST bytes body, RST INTERNAL_ERROR (control)           server_received=1 err=... stream error: stream ID 1; INTERNAL_ERROR; received from peer
h2 POST no body, RST PROTOCOL_ERROR                        server_received=1 err=... stream error: stream ID 1; PROTOCOL_ERROR; received from peer
h2 POST opaque body (GetBody nil), RST PROTOCOL_ERROR      server_received=1 err=... stream error: stream ID 1; PROTOCOL_ERROR; received from peer
h1-only client POST bytes body (server speaks h2 only)     server_received=0 err=... (Protocols=HTTP1 took effect: no h2 stream was opened)
--- PASS: TestResend (21.37s)
```
</details>

VERDICT: APPROVE. TA-B1 and TA-B2 are resolved. Put the HTTP/1.1-only line for `once` and the extra CI-C5d case into ADR-023-A1.
