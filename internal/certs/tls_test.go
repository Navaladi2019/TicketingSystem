package certs

import (
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func testNow() time.Time { return time.Date(2027, 1, 15, 12, 0, 0, 0, time.UTC) }

func mustAuthority(t *testing.T, kind Kind, env, pod string) *authority {
	t.Helper()
	s, err := newScope(kind, env, pod)
	if err != nil {
		t.Fatal(err)
	}
	a, err := newAuthority(s, testNow())
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// signDirectly signs with the CA key itself, as a thief of the key or a changed
// copy of this program would: none of sign's checks run.
func signDirectly(t *testing.T, a *authority, change func(*x509.Certificate)) tls.Certificate {
	t.Helper()
	key, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	serial, err := newSerial()
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		NotBefore:    testNow().Add(-time.Hour),
		NotAfter:     testNow().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	change(tmpl)
	cert, err := createCertificate(tmpl, a.cert, &key.PublicKey, a.key)
	if err != nil {
		t.Fatal(err)
	}
	return tlsCertificate(cert, key)
}

func tlsCertificate(cert *x509.Certificate, key *ecdsa.PrivateKey) tls.Certificate {
	return tls.Certificate{Certificate: [][]byte{cert.Raw}, PrivateKey: key}
}

func trust(cas ...*x509.Certificate) *x509.CertPool {
	pool := x509.NewCertPool()
	for _, ca := range cas {
		pool.AddCert(ca)
	}
	return pool
}

// handshake runs one TLS handshake and returns each side's error. It needs a
// real connection: net.Pipe has no buffer, so a side that refuses would block
// while it says so.
func handshake(t *testing.T, server, client *tls.Config) (serverErr, clientErr error) {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	cc, err := (&net.Dialer{}).DialContext(t.Context(), "tcp", listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	sc, err := listener.Accept()
	if err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(30 * time.Second)
	for _, c := range []net.Conn{sc, cc} {
		if err := c.SetDeadline(deadline); err != nil {
			t.Fatal(err)
		}
	}
	done := make(chan error, 1)
	go func() {
		defer func() { _ = sc.Close() }()
		done <- tls.Server(sc, server).HandshakeContext(t.Context())
	}()
	conn := tls.Client(cc, client)
	clientErr = conn.HandshakeContext(t.Context())
	if clientErr == nil {
		// TLS 1.3: the server's verdict on the client certificate comes after
		// the client's handshake is over.
		_, _ = conn.Read(make([]byte, 1))
	}
	_ = cc.Close()
	return <-done, clientErr
}

// dialServer is a client that trusts ca and expects name, as verify-full does.
func dialServer(t *testing.T, cert tls.Certificate, ca *x509.Certificate, name string) error {
	t.Helper()
	_, err := handshake(t,
		&tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12},
		&tls.Config{RootCAs: trust(ca), ServerName: name, Time: testNow, MinVersion: tls.VersionTLS12})
	return err
}

// presentClient shows cert to a server that trusts ca for client certificates.
func presentClient(t *testing.T, cert tls.Certificate, ca *x509.Certificate) error {
	t.Helper()
	front := mustAuthority(t, KindTemporalClient, "dev", "pod1")
	own := signDirectly(t, front, func(c *x509.Certificate) { c.DNSNames = []string{"localhost"} })
	err, _ := handshake(t,
		&tls.Config{Certificates: []tls.Certificate{own}, ClientCAs: trust(ca),
			ClientAuth: tls.RequireAndVerifyClientCert, Time: testNow, MinVersion: tls.VersionTLS12},
		&tls.Config{Certificates: []tls.Certificate{cert}, RootCAs: trust(front.cert),
			ServerName: "localhost", Time: testNow, MinVersion: tls.VersionTLS12})
	return err
}

// A stolen server CA key must be useless for logging in as a client. Only the
// CA certificate itself can ensure that, so a mistake here means a new CA.
func TestClientCertificateFromServerCAIsRefused(t *testing.T) {
	t.Parallel()
	asClient := func(c *x509.Certificate) {
		c.Subject = pkix.Name{CommonName: "nava-core"}
		c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
	}
	server := mustAuthority(t, KindServer, "production", "pod1")
	for name, change := range map[string]func(*x509.Certificate){
		"client usage":      asClient,
		"any usage":         func(c *x509.Certificate) { asClient(c); c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageAny} },
		"no usage":          func(c *x509.Certificate) { asClient(c); c.ExtKeyUsage = nil },
		"with a valid name": func(c *x509.Certificate) { asClient(c); c.DNSNames = []string{"pg.pod1.production.internal"} },
	} {
		err := presentClient(t, signDirectly(t, server, change), server.cert)
		if err == nil {
			t.Errorf("%s: a client certificate signed with the server CA's key was accepted", name)
		} else if !strings.Contains(err.Error(), "incompatible key usage") {
			t.Errorf("%s: refused for another reason: %v", name, err)
		}
	}

	// The same handshake works with the CA that is meant for clients.
	client := mustAuthority(t, KindTemporalClient, "production", "pod1")
	if err := presentClient(t, signDirectly(t, client, asClient), client.cert); err != nil {
		t.Errorf("a client certificate from the client CA was refused: %v", err)
	}
}

func TestServerCertificateIsAcceptedOnlyForItsOwnNameAndCA(t *testing.T) {
	t.Parallel()
	const name = "pg.pod1.production.internal"
	pod1 := mustAuthority(t, KindServer, "production", "pod1")
	pod2 := mustAuthority(t, KindServer, "production", "pod2")
	serve := func(change func(*x509.Certificate)) tls.Certificate {
		return signDirectly(t, pod1, func(c *x509.Certificate) {
			c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
			c.DNSNames = []string{name}
			change(c)
		})
	}
	good := serve(func(*x509.Certificate) {})
	pod2Cert := signDirectly(t, pod2, func(c *x509.Certificate) { c.DNSNames = []string{"pg.pod2.production.internal"} })

	const constraint = "constraint"
	for _, tc := range []struct {
		test string
		cert tls.Certificate
		ca   *authority
		dial string
		want string // part of the client's error; empty when it must connect
	}{
		{"right name and CA", good, pod1, name, ""},
		{"another name", good, pod1, "pgbouncer.pod1.production.internal", "valid for " + name},
		{"another pod's CA", good, pod2, name, "unknown authority"},
		{"pod2's certificate, pod1's CA", pod2Cert, pod1, "pg.pod2.production.internal", "unknown authority"},
		{"expired", serve(func(c *x509.Certificate) { c.NotAfter = testNow().Add(-time.Minute) }), pod1, name, "expired"},
		{"with an IPv4 address", serve(func(c *x509.Certificate) { c.IPAddresses = []net.IP{net.IPv4(10, 0, 0, 1)} }), pod1, name, constraint},
		{"with an IPv6 address", serve(func(c *x509.Certificate) { c.IPAddresses = []net.IP{net.ParseIP("fd00::1")} }), pod1, name, constraint},
		{"with an email address", serve(func(c *x509.Certificate) { c.EmailAddresses = []string{"a@example.com"} }), pod1, name, constraint},
		{"with a URI", serve(func(c *x509.Certificate) { c.URIs = []*url.URL{{Scheme: "spiffe", Host: "example.com"}} }), pod1, name, constraint},
		{"signed outside the CA's pod", serve(func(c *x509.Certificate) { c.DNSNames = []string{"pg.pod2.production.internal"} }), pod1, "pg.pod2.production.internal", constraint},
		{"signed outside the CA's environment", serve(func(c *x509.Certificate) { c.DNSNames = []string{"pg.pod1.staging.internal"} }), pod1, "pg.pod1.staging.internal", constraint},
		{"signed for any other domain", serve(func(c *x509.Certificate) { c.DNSNames = []string{"example.com"} }), pod1, "example.com", constraint},
		{"signed for pod11", serve(func(c *x509.Certificate) { c.DNSNames = []string{"pg.pod11.production.internal"} }), pod1, "pg.pod11.production.internal", constraint},
	} {
		t.Run(tc.test, func(t *testing.T) {
			t.Parallel()
			err := dialServer(t, tc.cert, tc.ca.cert, tc.dial)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("refused: %v", err)
				}
				return
			}
			if err == nil {
				t.Fatal("the client connected")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("refused for another reason: %v", err)
			}
		})
	}
}

// A thief of pod1's CA key may also sign a CA of their own with it, to get rid
// of the limits. (Written by the security review of PR #1502.)
func TestForgedIntermediateCAIsRefused(t *testing.T) {
	t.Parallel()
	pod1 := mustAuthority(t, KindServer, "production", "pod1")
	pod2 := mustAuthority(t, KindServer, "production", "pod2")
	for _, victim := range []*authority{pod1, pod2} {
		for _, sameKey := range []bool{true, false} {
			for _, sameSubject := range []bool{true, false} {
				key, subject := pod1.key, victim.cert.Subject
				if !sameKey {
					key = p256(t)
				}
				if !sameSubject {
					subject = pkix.Name{CommonName: "evil"}
				}
				t.Run(fmt.Sprintf("client trusts %s, same key %v, same subject %v", victim.scope.pod, sameKey, sameSubject), func(t *testing.T) {
					t.Parallel()
					serial, err := newSerial()
					if err != nil {
						t.Fatal(err)
					}
					forged, err := createCertificate(&x509.Certificate{
						SerialNumber: serial, Subject: subject,
						NotBefore: testNow().Add(-time.Hour), NotAfter: testNow().Add(48 * time.Hour),
						IsCA: true, BasicConstraintsValid: true, MaxPathLen: -1, KeyUsage: x509.KeyUsageCertSign,
					}, pod1.cert, &key.PublicKey, pod1.key)
					if err != nil {
						t.Fatal(err)
					}
					issue := func(change func(*x509.Certificate)) tls.Certificate {
						cert := signDirectly(t, &authority{cert: forged, key: key}, change)
						cert.Certificate = append(cert.Certificate, forged.Raw)
						return cert
					}
					if presentClient(t, issue(func(c *x509.Certificate) {
						c.Subject = pkix.Name{CommonName: "nava-core"}
						c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
					}), victim.cert) == nil {
						t.Error("a client certificate was accepted")
					}
					for _, name := range []string{"pg.pod1.production.internal", "pg.pod2.production.internal"} {
						if victim == pod1 && sameKey && sameSubject && name == "pg.pod1.production.internal" {
							continue // the same as signing with the stolen key itself, for its own pod
						}
						if dialServer(t, issue(func(c *x509.Certificate) {
							c.DNSNames = []string{name}
							c.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}
						}), victim.cert, name) == nil {
							t.Errorf("a server certificate for %s was accepted", name)
						}
					}
				})
			}
		}
	}
}

// The CA certificate can't be changed later without replacing it on every
// server, so this test pins all of it.
func TestServerCACertificate(t *testing.T) {
	t.Parallel()
	ca := mustAuthority(t, KindServer, "production", "pod1").cert
	if !slices.Equal(ca.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}) || len(ca.UnknownExtKeyUsage) != 0 {
		t.Errorf("extended key usage = %v %v, want server authentication only", ca.ExtKeyUsage, ca.UnknownExtKeyUsage)
	}
	if !ca.IsCA || ca.MaxPathLen != 0 || !ca.MaxPathLenZero || ca.KeyUsage != x509.KeyUsageCertSign {
		t.Errorf("IsCA=%v MaxPathLen=%d zero=%v KeyUsage=%v", ca.IsCA, ca.MaxPathLen, ca.MaxPathLenZero, ca.KeyUsage)
	}
	if !ca.PermittedDNSDomainsCritical || !slices.Equal(ca.PermittedDNSDomains, []string{"pod1.production.internal"}) {
		t.Errorf("DNS constraint critical=%v %q", ca.PermittedDNSDomainsCritical, ca.PermittedDNSDomains)
	}
	if !slices.Equal(ca.PermittedEmailAddresses, []string{"invalid"}) || !slices.Equal(ca.PermittedURIDomains, []string{"invalid"}) {
		t.Errorf("email %q, URI %q, want only invalid", ca.PermittedEmailAddresses, ca.PermittedURIDomains)
	}
	var ranges []string
	for _, r := range ca.ExcludedIPRanges {
		ranges = append(ranges, r.String())
	}
	if !slices.Equal(ranges, []string{"0.0.0.0/0", "::/0"}) {
		t.Errorf("excluded IP ranges = %q", ranges)
	}
	if want := testNow().AddDate(5, 0, 0); !ca.NotAfter.Equal(want) || ca.Subject.String() != "CN=nava server CA pod1 production" {
		t.Errorf("expires %v, want %v; subject %q", ca.NotAfter, want, ca.Subject)
	}
	if bits := ca.SerialNumber.BitLen(); bits > 128 || bits < 90 {
		t.Errorf("serial number has %d bits, want 128 random ones", bits)
	}
}

// sign checks its own result, so a mistake in a template can't leave the
// program as a certificate that every client refuses.
func TestSignChecksTheCertificateAgainstTheCA(t *testing.T) {
	t.Parallel()
	pod1 := mustAuthority(t, KindServer, "production", "pod1")
	pod2 := pod1.scope
	pod2.pod = "pod2"
	tmpl, err := leafTemplate(pod2, "pg.pod2.production.internal", testNow())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pod1.sign(tmpl, &pod1.key.PublicKey); err == nil || !strings.Contains(err.Error(), "own limits forbid") {
		t.Errorf("error %v", err)
	}
}
