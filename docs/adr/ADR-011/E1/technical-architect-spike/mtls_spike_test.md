# Spike S1 test, as run (archived)

Archived copy of `internal/inbound/spike/mtls_spike_test.go` as run for TICK-1315 (go1.27.4). Kept as Markdown so CI treats it as documentation.

```go
// Spike S1 (TICK-1315, ADR-011 D1/D7 mtls-pinned).
// Throwaway: shows the nava-inbound mTLS pin check holds under TLS session
// resumption, HTTP/1.1 keep-alive and HTTP/2 reuse, and PROXY protocol v2.
package spike

import (
	"bufio"
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptrace"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// ---------- recommended server config and per-request check ----------

// serverTLSConfig is the config recommended for nava-inbound.
func serverTLSConfig(cert tls.Certificate) *tls.Config {
	return &tls.Config{
		MinVersion:   tls.VersionTLS12,
		Certificates: []tls.Certificate{cert},
		// D7: no CA trust; any client certificate is requested, none required
		// (hmac-sha256 / provider-jwt endpoints share the listener).
		ClientAuth: tls.RequestClientCert, // ADR-011 D7 says "RequestAnyClientCert": no such constant; this is the request-but-do-not-verify mode
		NextProtos: []string{"h2", "http/1.1"},
		// Session tickets stay ON: Go restores PeerCertificates on resumption
		// (proved by TestResumption*). No VerifyPeerCertificate: it is NOT
		// called on resumed connections, so nothing may depend on it.
	}
}

// pinStore maps endpoint_id -> current/previous SPKI SHA-256 pins.
type pinStore struct {
	mu   sync.RWMutex
	pins map[string][][32]byte
}

func (p *pinStore) set(ep string, pins ...[32]byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.pins[ep] = pins
}

func (p *pinStore) get(ep string) [][32]byte {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.pins[ep]
}

// verifyMTLSPin is the per-request check. It reads r.TLS on EVERY request and
// compares the leaf SPKI hash with the pins of THIS request's endpoint.
// Nothing is cached per connection.
func verifyMTLSPin(r *http.Request, pins [][32]byte) bool {
	if r.TLS == nil || len(r.TLS.PeerCertificates) == 0 || len(pins) == 0 {
		return false
	}
	got := sha256.Sum256(r.TLS.PeerCertificates[0].RawSubjectPublicKeyInfo)
	ok := 0
	for _, p := range pins { // constant work over both slots
		ok |= subtle.ConstantTimeCompare(got[:], p[:])
	}
	return ok == 1
}

type result struct {
	Status   int
	Resumed  bool
	NCerts   int
	Proto    string
	ConnSeen int64
}

func handler(ps *pinStore) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /in/v1/{endpoint_id}", func(w http.ResponseWriter, r *http.Request) {
		res := result{Proto: r.Proto}
		if r.TLS != nil {
			res.Resumed = r.TLS.DidResume
			res.NCerts = len(r.TLS.PeerCertificates)
		}
		if !verifyMTLSPin(r, ps.get(r.PathValue("endpoint_id"))) {
			res.Status = 401
			w.WriteHeader(401)
		} else {
			res.Status = 202
			w.WriteHeader(202)
		}
		_ = json.NewEncoder(w).Encode(res)
	})
	return mux
}

// ---------- fixtures ----------

func mkCert(t *testing.T, cn string, isServer bool) (tls.Certificate, [32]byte) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(time.Now().UnixNano()),
		Subject:      pkix.Name{CommonName: cn},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	if isServer {
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
		tmpl.IPAddresses = []net.IP{net.ParseIP("127.0.0.1")}
		tmpl.DNSNames = []string{"inbound.test"}
	} else {
		tmpl.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf},
		sha256.Sum256(leaf.RawSubjectPublicKeyInfo)
}

type fixture struct {
	addr       string
	ps         *pinStore
	srvCert    tls.Certificate
	roots      *x509.CertPool
	newConns   atomic.Int64
	certA      tls.Certificate
	pinA       [32]byte
	certB      tls.Certificate
	pinB       [32]byte
	trustedSrc func(net.Addr) bool
	proxy      bool
}

func startServer(t *testing.T, proxyV2 bool, trusted func(net.Addr) bool) *fixture {
	t.Helper()
	f := &fixture{ps: &pinStore{pins: map[string][][32]byte{}}, proxy: proxyV2, trustedSrc: trusted}
	f.srvCert, _ = mkCert(t, "inbound.test", true)
	f.certA, f.pinA = mkCert(t, "client-a", false)
	f.certB, f.pinB = mkCert(t, "client-b", false)
	f.roots = x509.NewCertPool()
	f.roots.AddCert(f.srvCert.Leaf)
	f.ps.set("ep-a", f.pinA)
	f.ps.set("ep-b", f.pinB)

	var ln net.Listener
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	f.addr = ln.Addr().String()
	if proxyV2 {
		ln = &proxyV2Listener{Listener: ln, trusted: trusted}
	}
	tln := tls.NewListener(ln, serverTLSConfig(f.srvCert))
	srv := &http.Server{
		Handler: handler(f.ps),
		ConnState: func(c net.Conn, s http.ConnState) {
			if s == http.StateNew {
				f.newConns.Add(1)
			}
		},
	}
	go srv.Serve(tln)
	t.Cleanup(func() { srv.Close() })
	return f
}

func (f *fixture) clientTLS(cert *tls.Certificate, cache tls.ClientSessionCache, maxVer uint16) *tls.Config {
	c := &tls.Config{RootCAs: f.roots, ServerName: "inbound.test", ClientSessionCache: cache, MaxVersion: maxVer}
	if cert != nil {
		cc := *cert
		c.GetClientCertificate = func(*tls.CertificateRequestInfo) (*tls.Certificate, error) { return &cc, nil }
	}
	return c
}

func do(t *testing.T, c *http.Client, url string) (result, bool) {
	t.Helper()
	reused := false
	tr := &httptrace.ClientTrace{GotConn: func(i httptrace.GotConnInfo) { reused = i.Reused }}
	req, _ := http.NewRequestWithContext(httptrace.WithClientTrace(context.Background(), tr), "POST", url, bytes.NewReader([]byte("{}")))
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var r result
	if err := json.NewDecoder(resp.Body).Decode(&r); err != nil {
		t.Fatal(err)
	}
	if r.Status != resp.StatusCode {
		t.Fatalf("status mismatch %d vs %d", r.Status, resp.StatusCode)
	}
	return r, reused
}

// ---------- Q1: session resumption ----------

func testResumption(t *testing.T, ver uint16) {
	f := startServer(t, false, nil)
	cache := tls.NewLRUClientSessionCache(8)
	c := &http.Client{Transport: &http.Transport{
		TLSClientConfig:   f.clientTLS(&f.certA, cache, ver),
		DisableKeepAlives: true, // force a new TCP+TLS connection per request
	}}
	url := "https://" + f.addr + "/in/v1/"
	r1, _ := do(t, c, url+"ep-a")
	r2, _ := do(t, c, url+"ep-a")
	t.Logf("full: %+v  resumed: %+v", r1, r2)
	if r1.Resumed || r1.Status != 202 {
		t.Fatalf("first handshake: want full+202, got %+v", r1)
	}
	if !r2.Resumed {
		t.Fatalf("second connection did not resume; test is vacuous: %+v", r2)
	}
	// The safety property: the resumed connection still exposes the cert.
	if r2.NCerts != 1 || r2.Status != 202 {
		t.Fatalf("UNSAFE/BROKEN: resumed conn lost PeerCertificates: %+v", r2)
	}
	// Resumed session with cert A must not open endpoint B.
	r3, _ := do(t, c, url+"ep-b")
	if !r3.Resumed || r3.Status != 401 {
		t.Fatalf("resumed cert A against ep-b: want resumed+401, got %+v", r3)
	}
	// Rotation: drop A's pin; a resumed session (ticket minted while A was
	// pinned) must now be refused because the check is per request.
	f.ps.set("ep-a", f.pinB)
	r4, _ := do(t, c, url+"ep-a")
	if !r4.Resumed || r4.Status != 401 {
		t.Fatalf("pin rotated out, resumed session: want resumed+401, got %+v", r4)
	}
}

func TestResumptionTLS13(t *testing.T) { testResumption(t, tls.VersionTLS13) }
func TestResumptionTLS12(t *testing.T) { testResumption(t, tls.VersionTLS12) }

// A session established WITHOUT a client cert, resumed later, carries no cert.
// With RequestAnyClientCert Go resumes it (cert not required), so the per-request
// check must see zero certs and refuse.
func TestResumptionNoCertSessionStaysUnauthenticated(t *testing.T) {
	for _, ver := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		f := startServer(t, false, nil)
		cache := tls.NewLRUClientSessionCache(8)
		c := &http.Client{Transport: &http.Transport{TLSClientConfig: f.clientTLS(nil, cache, ver), DisableKeepAlives: true}}
		do(t, c, "https://"+f.addr+"/in/v1/ep-a")
		r, _ := do(t, c, "https://"+f.addr+"/in/v1/ep-a")
		if !r.Resumed || r.NCerts != 0 || r.Status != 401 {
			t.Fatalf("ver %x: want resumed, 0 certs, 401; got %+v", ver, r)
		}
	}
}

// ---------- Q2: connection reuse ----------

func testReuse(t *testing.T, h2 bool) {
	f := startServer(t, false, nil)
	tr := &http.Transport{TLSClientConfig: f.clientTLS(&f.certA, nil, 0), ForceAttemptHTTP2: h2, MaxConnsPerHost: 1}
	if !h2 {
		tr.TLSClientConfig.NextProtos = []string{"http/1.1"}
		tr.TLSNextProto = map[string]func(string, *tls.Conn) http.RoundTripper{}
	}
	c := &http.Client{Transport: tr}
	url := "https://" + f.addr + "/in/v1/"
	seq := []struct {
		ep   string
		want int
	}{{"ep-a", 202}, {"ep-b", 401}, {"ep-a", 202}, {"ep-b", 401}, {"ep-unknown", 401}, {"ep-a", 202}}
	for i, s := range seq {
		r, reused := do(t, c, url+s.ep)
		wantProto := "HTTP/1.1"
		if h2 {
			wantProto = "HTTP/2.0"
		}
		if r.Proto != wantProto {
			t.Fatalf("proto %s want %s", r.Proto, wantProto)
		}
		if i > 0 && !reused {
			t.Fatalf("req %d not on a reused connection; test is vacuous", i)
		}
		if r.Status != s.want {
			t.Fatalf("UNSAFE: req %d %s on shared conn: got %d want %d", i, s.ep, r.Status, s.want)
		}
	}
	if n := f.newConns.Load(); n != 1 {
		t.Fatalf("expected exactly 1 server connection, got %d", n)
	}
	t.Logf("%d requests, 2 endpoints, 1 connection, per-request verdicts correct", len(seq))
}

func TestReuseHTTP11KeepAlive(t *testing.T) { testReuse(t, false) }
func TestReuseHTTP2(t *testing.T)           { testReuse(t, true) }

// Concurrent HTTP/2 streams for two endpoints on one connection.
func TestReuseHTTP2ConcurrentStreams(t *testing.T) {
	f := startServer(t, false, nil)
	c := &http.Client{Transport: &http.Transport{TLSClientConfig: f.clientTLS(&f.certA, nil, 0), ForceAttemptHTTP2: true, MaxConnsPerHost: 1}}
	do(t, c, "https://"+f.addr+"/in/v1/ep-a") // open the conn
	var wg sync.WaitGroup
	var bad atomic.Int64
	for i := 0; i < 200; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ep, want := "ep-a", 202
			if i%2 == 1 {
				ep, want = "ep-b", 401
			}
			r, _ := do(t, c, "https://"+f.addr+"/in/v1/"+ep)
			if r.Status != want {
				bad.Add(1)
			}
		}(i)
	}
	wg.Wait()
	if bad.Load() != 0 || f.newConns.Load() != 1 {
		t.Fatalf("bad=%d conns=%d", bad.Load(), f.newConns.Load())
	}
}

// ---------- Q3: PROXY protocol v2 ----------

var ppSig = []byte("\r\n\r\n\x00\r\nQUIT\n")

// proxyV2Listener accepts PROXY v2 only from trusted sources (D1) and strips it.
// TLVs (including PP2_TYPE_SSL, 0x20) are read and DISCARDED: identity never
// comes from the proxy.
type proxyV2Listener struct {
	net.Listener
	trusted func(net.Addr) bool
}

type ppConn struct {
	net.Conn
	r      *bufio.Reader
	remote net.Addr
}

func (c *ppConn) Read(b []byte) (int, error) { return c.r.Read(b) }
func (c *ppConn) RemoteAddr() net.Addr       { return c.remote }

func (l *proxyV2Listener) Accept() (net.Conn, error) {
	for {
		c, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		pc, err := readPPv2(c, l.trusted)
		if err != nil {
			c.Close()
			continue
		}
		return pc, nil
	}
}

func readPPv2(c net.Conn, trusted func(net.Addr) bool) (net.Conn, error) {
	if !trusted(c.RemoteAddr()) {
		return nil, errors.New("untrusted source")
	}
	_ = c.SetReadDeadline(time.Now().Add(2 * time.Second))
	defer c.SetReadDeadline(time.Time{})
	br := bufio.NewReader(c)
	hdr := make([]byte, 16)
	if _, err := io.ReadFull(br, hdr); err != nil {
		return nil, err
	}
	if !bytes.Equal(hdr[:12], ppSig) || hdr[12]>>4 != 2 {
		return nil, errors.New("not PROXY v2") // mandatory from ingress
	}
	n := int(binary.BigEndian.Uint16(hdr[14:16]))
	body := make([]byte, n)
	if _, err := io.ReadFull(br, body); err != nil {
		return nil, err
	}
	remote := c.RemoteAddr()
	if hdr[12]&0x0f == 1 && hdr[13] == 0x11 && n >= 12 { // PROXY, TCP4
		remote = &net.TCPAddr{IP: net.IP(body[0:4]), Port: int(binary.BigEndian.Uint16(body[8:10]))}
	}
	return &ppConn{Conn: c, r: br, remote: remote}, nil
}

func ppv2Header(withSSLTLV []byte) []byte {
	addr := []byte{203, 0, 113, 7, 127, 0, 0, 1, 0x30, 0x39, 0x01, 0xbb}
	var tlv []byte
	if withSSLTLV != nil {
		// PP2_TYPE_SSL: client=0x07 (SSL|CERT_CONN|CERT_SESS), verify=0 (ok),
		// sub-TLV PP2_SUBTYPE_SSL_CN... we stuff a forged cert as a custom sub-TLV.
		v := append([]byte{0x07, 0, 0, 0, 0}, withSSLTLV...)
		tlv = append([]byte{0x20, byte(len(v) >> 8), byte(len(v))}, v...)
	}
	b := append([]byte{}, ppSig...)
	b = append(b, 0x21, 0x11)
	l := len(addr) + len(tlv)
	b = append(b, byte(l>>8), byte(l))
	b = append(b, addr...)
	return append(b, tlv...)
}

func (f *fixture) ppClient(cert *tls.Certificate, hdr []byte) *http.Client {
	return &http.Client{Transport: &http.Transport{
		ForceAttemptHTTP2: true,
		TLSClientConfig:   f.clientTLS(cert, nil, 0),
		DialContext: func(ctx context.Context, n, a string) (net.Conn, error) {
			c, err := (&net.Dialer{}).DialContext(ctx, n, a)
			if err != nil {
				return nil, err
			}
			if hdr != nil {
				if _, err := c.Write(hdr); err != nil {
					return nil, err
				}
			}
			return c, nil
		},
	}}
}

func TestProxyV2CertIsFromTLSNotHeaders(t *testing.T) {
	f := startServer(t, true, func(net.Addr) bool { return true })
	url := "https://" + f.addr + "/in/v1/ep-a"

	// L4 passthrough: client cert A presented in the TLS handshake behind PROXY v2.
	r, _ := do(t, f.ppClient(&f.certA, ppv2Header(nil)), url)
	if r.Status != 202 || r.NCerts != 1 {
		t.Fatalf("passthrough with cert A: want 202, got %+v", r)
	}
	// Wrong cert behind proxy -> 401.
	r, _ = do(t, f.ppClient(&f.certB, ppv2Header(nil)), url)
	if r.Status != 401 {
		t.Fatalf("cert B to ep-a: want 401, got %+v", r)
	}
	// No TLS client cert, but a forged PP2_TYPE_SSL TLV carrying A's cert and
	// "verified" flags, plus the usual cert headers carrying A's PEM -> 401.
	pemA := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: f.certA.Certificate[0]})
	c := f.ppClient(nil, ppv2Header(f.certA.Certificate[0]))
	req, _ := http.NewRequest("POST", url, nil)
	for _, h := range []string{"X-Client-Cert", "X-Forwarded-Client-Cert", "X-SSL-Client-Cert", "Ssl-Client-Cert", "Client-Cert"} {
		req.Header.Set(h, string(bytes.ReplaceAll(pemA, []byte("\n"), nil)))
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatalf("UNSAFE: forged TLV/headers accepted: %d", resp.StatusCode)
	}
}

func TestProxyV2RefusedFromUntrustedSource(t *testing.T) {
	f := startServer(t, true, func(net.Addr) bool { return false })
	c := f.ppClient(&f.certA, ppv2Header(nil))
	c.Timeout = 3 * time.Second
	if _, err := c.Post("https://"+f.addr+"/in/v1/ep-a", "application/json", nil); err == nil {
		t.Fatal("connection from non-ingress source must be closed before TLS")
	}
}

func TestProxyV2MissingHeaderRefused(t *testing.T) {
	f := startServer(t, true, func(net.Addr) bool { return true })
	c := f.ppClient(&f.certA, nil) // straight TLS, no PROXY header
	c.Timeout = 3 * time.Second
	if _, err := c.Post("https://"+f.addr+"/in/v1/ep-a", "application/json", nil); err == nil {
		t.Fatal("listener in PROXY mode must refuse a connection without the v2 header")
	}
}

// PROXY v2 + resumption + h2 together, with a fresh header per TCP connection.
func TestProxyV2WithResumption(t *testing.T) {
	f := startServer(t, true, func(net.Addr) bool { return true })
	cache := tls.NewLRUClientSessionCache(8)
	c := f.ppClient(&f.certA, ppv2Header(nil))
	tr := c.Transport.(*http.Transport)
	tr.TLSClientConfig.ClientSessionCache = cache
	tr.DisableKeepAlives = true
	url := "https://" + f.addr + "/in/v1/"
	do(t, c, url+"ep-a")
	r, _ := do(t, c, url+"ep-a")
	if !r.Resumed || r.NCerts != 1 || r.Status != 202 {
		t.Fatalf("PROXY v2 + resumption: got %+v", r)
	}
	r, _ = do(t, c, url+"ep-b")
	if !r.Resumed || r.Status != 401 {
		t.Fatalf("PROXY v2 + resumption cross endpoint: got %+v", r)
	}
	fmt.Fprint(io.Discard, r)
}

// Documents WHY the pin check must not live in VerifyPeerCertificate:
// it is skipped on resumed connections (crypto/tls docs, Config.VerifyPeerCertificate).
func TestVerifyPeerCertificateSkippedOnResumption(t *testing.T) {
	for _, ver := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		srvCert, _ := mkCert(t, "inbound.test", true)
		cliCert, _ := mkCert(t, "client-a", false)
		var vpc, vc atomic.Int64
		cfg := serverTLSConfig(srvCert)
		cfg.VerifyPeerCertificate = func([][]byte, [][]*x509.Certificate) error { vpc.Add(1); return nil }
		cfg.VerifyConnection = func(tls.ConnectionState) error { vc.Add(1); return nil }
		ln, _ := tls.Listen("tcp", "127.0.0.1:0", cfg)
		srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {})}
		go srv.Serve(ln)
		roots := x509.NewCertPool()
		roots.AddCert(srvCert.Leaf)
		c := &http.Client{Transport: &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{
			RootCAs: roots, ServerName: "inbound.test", MaxVersion: ver,
			ClientSessionCache: tls.NewLRUClientSessionCache(4), Certificates: []tls.Certificate{cliCert}}}}
		var resumed []bool
		for i := 0; i < 3; i++ {
			resp, err := c.Get("https://" + ln.Addr().String())
			if err != nil {
				t.Fatal(err)
			}
			io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			resumed = append(resumed, resp.TLS.DidResume)
		}
		srv.Close()
		t.Logf("ver %x resumed=%v VerifyPeerCertificate=%d VerifyConnection=%d", ver, resumed, vpc.Load(), vc.Load())
		if vpc.Load() != 1 || vc.Load() != 3 {
			t.Fatalf("expected VPC once (full handshake only) and VC on all 3; got %d/%d", vpc.Load(), vc.Load())
		}
	}
}
```
