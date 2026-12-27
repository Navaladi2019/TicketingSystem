package certs

import (
	"bytes"
	"crypto/ecdsa"
	"crypto/ed25519"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/json"
	"encoding/pem"
	"errors"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

const (
	testPassphrase = "sixteen letters!" // exactly the minimum
	serverName     = "pg.pod1.production.internal"
)

// bench is an operator's desk: an issuer with a fixed clock, and its output.
type bench struct {
	*Issuer
	out bytes.Buffer
	dir string
}

func newBench(t *testing.T) *bench {
	t.Helper()
	b := &bench{dir: t.TempDir()}
	b.Issuer = NewIssuer(&b.out)
	b.Now, b.derive = testNow, fastKey
	return b
}

// fastKey stands in for pbkdf2Key, which takes seconds under the race detector.
// keyfile_test.go and cmd/nava-certs test the real one.
func fastKey(passphrase string, salt []byte) ([]byte, error) {
	sum := sha256.Sum256(append([]byte(passphrase), salt...))
	return sum[:], nil
}

func (b *bench) path(name string) string { return filepath.Join(b.dir, name) }

func caRequest(kind Kind, dir string) CARequest {
	return CARequest{Kind: kind, Environment: "production", Pod: "pod1",
		Holders: []string{"Ann", "Bo"}, Dir: dir, Passphrase: testPassphrase}
}

func (b *bench) newCA(t *testing.T, kind Kind) {
	t.Helper()
	if err := b.NewCA(caRequest(kind, b.path("ca"))); err != nil {
		t.Fatal(err)
	}
}

// signing returns a valid SignRequest for name, whose request it creates.
func (b *bench) signing(t *testing.T, name string) SignRequest {
	t.Helper()
	if err := b.Request(name, b.path("server")); err != nil {
		t.Fatal(err)
	}
	return b.signRequest(name, filepath.Join(b.path("server"), name+".csr"))
}

func (b *bench) signRequest(name, csr string) SignRequest {
	return SignRequest{CADir: b.path("ca"), CSRFile: csr, OutFile: b.path("out.pem"),
		By: "Ann", Confirm: name, Passphrase: testPassphrase}
}

func readCertificate(t *testing.T, path string) *x509.Certificate {
	t.Helper()
	der, err := readPEM(path, certificateType)
	if err != nil {
		t.Fatal(err)
	}
	cert, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return cert
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// refused checks that err mentions want, that out.pem doesn't exist and that
// issued.log still has only its first line.
func (b *bench) refused(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil {
		t.Fatal("not refused")
	}
	if !strings.Contains(err.Error(), want) {
		t.Errorf("error %q doesn't mention %q", err, want)
	}
	if _, statErr := os.Stat(b.path("out.pem")); !errors.Is(statErr, os.ErrNotExist) {
		t.Errorf("out.pem exists after a refusal (%v)", statErr)
	}
	if n := bytes.Count(readFile(t, b.path("ca/issued.log")), []byte("\n")); n != 1 {
		t.Errorf("issued.log has %d lines, want 1", n)
	}
}

func TestIssueServerCertificateEndToEnd(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.newCA(t, KindServer)
	if err := b.Sign(b.signing(t, serverName)); err != nil {
		t.Fatal(err)
	}

	cert := readCertificate(t, b.path("out.pem"))
	if cert.Subject.String() != "CN="+serverName || !slices.Equal(cert.DNSNames, []string{serverName}) || len(cert.IPAddresses) != 0 {
		t.Errorf("subject %q, DNS %q, IP %v", cert.Subject, cert.DNSNames, cert.IPAddresses)
	}
	if !slices.Equal(cert.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}) || cert.KeyUsage != x509.KeyUsageDigitalSignature {
		t.Errorf("usages %v %v", cert.KeyUsage, cert.ExtKeyUsage)
	}
	if !cert.NotBefore.Equal(testNow().Add(-time.Hour)) || !cert.NotAfter.Equal(testNow().Add(397*24*time.Hour)) {
		t.Errorf("valid from %v to %v", cert.NotBefore, cert.NotAfter)
	}
	pair, err := tls.LoadX509KeyPair(b.path("out.pem"), b.path("server/"+serverName+".key"))
	if err != nil {
		t.Fatal(err)
	}
	ca := readCertificate(t, b.path("ca/ca.pem"))
	if err := dialServer(t, pair, ca, serverName); err != nil {
		t.Errorf("a client refused the certificate: %v", err)
	}
	if runtime.GOOS != "windows" { // Windows has no such modes
		for _, name := range []string{"server/" + serverName + ".key", "ca/ca.key.enc"} {
			info, err := os.Stat(b.path(name))
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o600 {
				t.Errorf("%s has mode %v", name, info.Mode())
			}
		}
	}

	lines := strings.Split(strings.TrimSpace(string(readFile(t, b.path("ca/issued.log")))), "\n")
	if len(lines) != 2 {
		t.Fatalf("issued.log has %d lines, want 2", len(lines))
	}
	var first authorityLine
	var second issuedLine
	if err := errors.Join(json.Unmarshal([]byte(lines[0]), &first), json.Unmarshal([]byte(lines[1]), &second)); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(first.Holders, []string{"Ann", "Bo"}) || first.Serial != serialText(ca.SerialNumber) {
		t.Errorf("first line %+v", first)
	}
	if want := (issuedLine{Time: testNow(), Serial: serialText(cert.SerialNumber), Name: serverName, Expires: cert.NotAfter, By: "Ann"}); second != want {
		t.Errorf("second line %+v, want %+v", second, want)
	}

	b.out.Reset()
	if err := b.Show(b.path("out.pem")); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{serverName, "nava server CA pod1 production", serialText(cert.SerialNumber), "2028-02-16T12:00:00Z"} {
		if !strings.Contains(b.out.String(), want) {
			t.Errorf("show doesn't print %q:\n%s", want, b.out.String())
		}
	}
}

// Nothing that is printed or logged may hold the passphrase or a key.
func TestNoSecretIsPrintedOrLogged(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.newCA(t, KindServer)
	r := b.signing(t, serverName)
	if err := b.Sign(r); err != nil {
		t.Fatal(err)
	}
	seen := b.out.String() + string(readFile(t, b.path("ca/issued.log")))
	r.OutFile = b.path("second.pem")
	r.Passphrase = "a wrong passphrase!"
	if err := b.Sign(r); err == nil {
		t.Error("a wrong passphrase was accepted")
	} else {
		seen += err.Error()
	}
	key := readFile(t, b.path("server/"+serverName+".key"))
	if err := b.Show(b.path("server/" + serverName + ".key")); err == nil {
		t.Error("show accepted a private key")
	} else {
		seen += err.Error()
	}
	keyLine := strings.Split(string(key), "\n")[1]
	for _, secret := range []string{testPassphrase, "a wrong passphrase!", "PRIVATE", keyLine} {
		if strings.Contains(seen, secret) {
			t.Errorf("a secret was printed or logged")
		}
	}
}

func TestNewCARefuses(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		test   string
		change func(*CARequest)
		want   string
	}{
		{"no holder", func(r *CARequest) { r.Holders = nil }, "two different holders"},
		{"one holder", func(r *CARequest) { r.Holders = r.Holders[:1] }, "two different holders"},
		{"three holders", func(r *CARequest) { r.Holders = append(r.Holders, "Cy") }, "two different holders"},
		{"the same holder twice", func(r *CARequest) { r.Holders = []string{"Ann Lee", " ann  LEE "} }, "different people"},
		{"an empty holder", func(r *CARequest) { r.Holders = []string{"Ann", " "} }, "empty name"},
		{"no holder in staging", func(r *CARequest) { r.Environment, r.Holders = "staging", nil }, "two different holders"},
		{"15 characters", func(r *CARequest) { r.Passphrase = testPassphrase[1:] }, "at least 16 characters"},
		{"15 characters in 30 bytes", func(r *CARequest) { r.Passphrase = strings.Repeat("é", 15) }, "at least 16 characters"},
		{"unknown environment", func(r *CARequest) { r.Environment = "prod" }, "unknown environment"},
		{"unknown pod", func(r *CARequest) { r.Pod = "pod0" }, "unknown pod"},
		{"a pod with a line break", func(r *CARequest) { r.Pod = "pod1\n" }, "unknown pod"},
		{"unknown kind", func(r *CARequest) { r.Kind = "client" }, "unknown kind"},
	} {
		t.Run(tc.test, func(t *testing.T) {
			t.Parallel()
			b := newBench(t)
			r := caRequest(KindServer, b.path("ca"))
			tc.change(&r)
			err := b.NewCA(r)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %v doesn't mention %q", err, tc.want)
			}
			if _, err := os.Stat(b.path("ca")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("something was written (%v)", err)
			}
		})
	}
}

func TestNewCANeedsNoHolderInDevAndCI(t *testing.T) {
	t.Parallel()
	for _, env := range []string{"dev", "ci"} {
		b := newBench(t)
		r := caRequest(KindServer, b.path("ca"))
		r.Environment, r.Holders = env, nil
		if err := b.NewCA(r); err != nil {
			t.Errorf("%s: %v", env, err)
		}
		if !strings.Contains(string(readFile(t, b.path("ca/issued.log"))), `"holders":[]`) {
			t.Errorf("%s: the log doesn't say that there are no holders", env)
		}
	}
}

func TestSignRefuses(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.newCA(t, KindServer)
	good := b.signing(t, serverName)
	for _, tc := range []struct {
		test   string
		change func(*SignRequest)
		want   string
	}{
		{"a wrong confirmation", func(r *SignRequest) { r.Confirm = "pg.pod2.production.internal" }, "not for the confirmed name"},
		{"nobody signs", func(r *SignRequest) { r.By = " " }, "person who signs is missing"},
		{"15 characters", func(r *SignRequest) { r.Passphrase = testPassphrase[1:] }, "at least 16 characters"},
		{"a wrong passphrase", func(r *SignRequest) { r.Passphrase += "x" }, ErrKeyFile.Error()},
		{"no such folder for the output", func(r *SignRequest) { r.OutFile = b.path("missing/out.pem") }, "missing"},
		{"a certificate as the request", func(r *SignRequest) { r.CSRFile = b.path("ca/ca.pem") }, "holds no CERTIFICATE REQUEST"},
		{"no request file", func(r *SignRequest) { r.CSRFile = b.path("missing.csr") }, "missing.csr"},
	} {
		t.Run(tc.test, func(t *testing.T) {
			r := good
			tc.change(&r)
			b.refused(t, b.Sign(r), tc.want)
		})
	}

	t.Run("a certificate that would outlive its CA", func(t *testing.T) {
		caEnd := testNow().AddDate(5, 0, 0)
		b.Now = func() time.Time { return caEnd.Add(-397 * 24 * time.Hour).Add(time.Second) }
		defer func() { b.Now = testNow }()
		b.refused(t, b.Sign(good), "outlive its CA")
	})
	t.Run("an existing output file", func(t *testing.T) {
		r := good
		r.OutFile = b.path("existing.pem")
		writeFile(t, r.OutFile, []byte("keep me"))
		b.refused(t, b.Sign(r), "already exists")
		if string(readFile(t, r.OutFile)) != "keep me" {
			t.Error("the existing file was changed")
		}
	})
}

func TestSignAtTheLastPossibleSecond(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.newCA(t, KindServer)
	r := b.signing(t, serverName)
	b.Now = func() time.Time { return testNow().AddDate(5, 0, 0).Add(-397 * 24 * time.Hour) }
	if err := b.Sign(r); err != nil {
		t.Errorf("a certificate that ends with its CA was refused: %v", err)
	}
}

// foreignRequest writes a request that nava-certs request would never make.
func foreignRequest(t *testing.T, path string, tmpl *x509.CertificateRequest, key any) {
	t.Helper()
	der, err := x509.CreateCertificateRequest(rand.Reader, tmpl, key)
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, path, pem.EncodeToMemory(&pem.Block{Type: requestType, Bytes: der}))
}

func p256(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	key, err := newKey()
	if err != nil {
		t.Fatal(err)
	}
	return key
}

func TestSignRefusesTheRequest(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.newCA(t, KindServer)
	p384, err := ecdsa.GenerateKey(elliptic.P384(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	_, ed, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cn := func(name string, dns ...string) *x509.CertificateRequest {
		return &x509.CertificateRequest{Subject: pkix.Name{CommonName: name}, DNSNames: dns}
	}
	with := func(change func(*x509.CertificateRequest)) *x509.CertificateRequest {
		r := cn(serverName, serverName)
		change(r)
		return r
	}
	const (
		oneName = "exactly one name"
		unknown = "is neither"
		differs = "differs from its common name"
	)
	for _, tc := range []struct {
		test, name string
		csr        *x509.CertificateRequest
		key        any
		want       string
	}{
		{"another pod", "pg.pod2.production.internal", cn("pg.pod2.production.internal", "pg.pod2.production.internal"), nil, "is not a name that"},
		{"another environment", "pg.pod1.staging.internal", cn("pg.pod1.staging.internal", "pg.pod1.staging.internal"), nil, "is not a name that"},
		{"a Temporal name", "nava-core", cn("nava-core"), nil, "is not a name that"},
		{"another domain", "example.com", cn("example.com", "example.com"), nil, unknown},
		{"two labels before the pod", "a.b.pod1.production.internal", cn("a.b.pod1.production.internal", "a.b.pod1.production.internal"), nil, unknown},
		{"only the pod", "pod1.production.internal", cn("pod1.production.internal", "pod1.production.internal"), nil, unknown},
		{"upper case", "PG.pod1.production.internal", cn("PG.pod1.production.internal", "PG.pod1.production.internal"), nil, unknown},
		{"a wildcard", "*.pod1.production.internal", cn("*.pod1.production.internal", "*.pod1.production.internal"), nil, unknown},
		{"a wildcard DNS name", serverName, cn(serverName, "*.pod1.production.internal"), nil, differs},
		{"another DNS name", serverName, cn(serverName, "pgbouncer.pod1.production.internal"), nil, differs},
		{"no DNS name", serverName, cn(serverName), nil, differs},
		{"two DNS names", serverName, cn(serverName, serverName, "pgbouncer.pod1.production.internal"), nil, oneName},
		{"two common names", serverName, with(func(r *x509.CertificateRequest) {
			r.Subject.ExtraNames = []pkix.AttributeTypeAndValue{
				{Type: asn1.ObjectIdentifier{2, 5, 4, 3}, Value: "pgbouncer.pod1.production.internal"},
				{Type: asn1.ObjectIdentifier{2, 5, 4, 3}, Value: serverName},
			}
		}), nil, oneName},
		{"no common name", "", cn("", serverName), nil, oneName},
		{"an IP address", serverName, with(func(r *x509.CertificateRequest) { r.IPAddresses = []net.IP{net.IPv4(10, 0, 0, 1)} }), nil, oneName},
		{"an IP address as the name", "10.0.0.1", cn("10.0.0.1"), nil, unknown},
		{"an email address", serverName, with(func(r *x509.CertificateRequest) { r.EmailAddresses = []string{"a@example.com"} }), nil, oneName},
		{"a URI", serverName, with(func(r *x509.CertificateRequest) { r.URIs = []*url.URL{{Scheme: "https", Host: "example.com"}} }), nil, oneName},
		{"a P-384 key", serverName, cn(serverName, serverName), p384, "must be ECDSA P-256"},
		{"an Ed25519 key", serverName, cn(serverName, serverName), ed, "must be ECDSA P-256"},
	} {
		t.Run(tc.test, func(t *testing.T) {
			key := tc.key
			if key == nil {
				key = p256(t)
			}
			path := filepath.Join(t.TempDir(), "x.csr")
			foreignRequest(t, path, tc.csr, key)
			b.refused(t, b.Sign(b.signRequest(tc.name, path)), tc.want)
		})
	}

	t.Run("a request signed with another key", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "x.csr")
		foreignRequest(t, path, cn(serverName, serverName), p256(t))
		der, err := readPEM(path, requestType)
		if err != nil {
			t.Fatal(err)
		}
		der[len(der)-1] ^= 1
		writeFile(t, path, pem.EncodeToMemory(&pem.Block{Type: requestType, Bytes: der}))
		b.refused(t, b.Sign(b.signRequest(serverName, path)), "isn't signed with its own key")
	})
	t.Run("two requests in one file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "x.csr")
		foreignRequest(t, path, cn(serverName, serverName), p256(t))
		one := readFile(t, path)
		writeFile(t, path, append(one, one...))
		b.refused(t, b.Sign(b.signRequest(serverName, path)), "more than one")
	})
}

// A request may ask for anything; only its name and key are used.
func TestSignIgnoresWhatTheRequestAsksFor(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.newCA(t, KindServer)
	caTrue, err := asn1.Marshal(struct{ IsCA bool }{true})
	if err != nil {
		t.Fatal(err)
	}
	clientAuth, err := asn1.Marshal([]asn1.ObjectIdentifier{{1, 3, 6, 1, 5, 5, 7, 3, 2}})
	if err != nil {
		t.Fatal(err)
	}
	key := p256(t)
	path := b.path("x.csr")
	foreignRequest(t, path, &x509.CertificateRequest{
		Subject:  pkix.Name{CommonName: serverName, Organization: []string{"Evil"}},
		DNSNames: []string{serverName},
		ExtraExtensions: []pkix.Extension{
			{Id: asn1.ObjectIdentifier{2, 5, 29, 19}, Critical: true, Value: caTrue},
			{Id: asn1.ObjectIdentifier{2, 5, 29, 37}, Value: clientAuth},
		},
	}, key)
	if err := b.Sign(b.signRequest(serverName, path)); err != nil {
		t.Fatal(err)
	}
	cert := readCertificate(t, b.path("out.pem"))
	if cert.IsCA || cert.KeyUsage != x509.KeyUsageDigitalSignature || !slices.Equal(cert.ExtKeyUsage, []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}) {
		t.Errorf("IsCA=%v usages %v %v", cert.IsCA, cert.KeyUsage, cert.ExtKeyUsage)
	}
	if cert.Subject.String() != "CN="+serverName {
		t.Errorf("subject %q", cert.Subject)
	}
	if !key.PublicKey.Equal(cert.PublicKey) {
		t.Error("the certificate isn't for the request's key")
	}
}

// brokenLog fails at one step.
type brokenLog struct {
	LogFile
	write, sync, closing error
}

func (l brokenLog) Write(b []byte) (int, error) {
	if l.write != nil {
		return 0, l.write
	}
	return l.LogFile.Write(b)
}
func (l brokenLog) Sync() error  { return errors.Join(l.sync, l.LogFile.Sync()) }
func (l brokenLog) Close() error { return errors.Join(l.closing, l.LogFile.Close()) }

func TestNothingIsSignedWhenTheLogFails(t *testing.T) {
	t.Parallel()
	full := errors.New("disk full")
	b := newBench(t)
	b.newCA(t, KindServer)
	r := b.signing(t, serverName)
	for name, broken := range map[string]brokenLog{"write": {write: full}, "sync": {sync: full}, "close": {closing: full}} {
		b.OpenLog = func(path string) (LogFile, error) {
			f, err := OpenLog(path)
			broken.LogFile = f
			return broken, err
		}
		if err := b.Sign(r); !errors.Is(err, full) {
			t.Errorf("%s: error %v", name, err)
		}
		if _, err := os.Stat(r.OutFile); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: a certificate was written (%v)", name, err)
		}
	}

	b.OpenLog = OpenLog
	if err := os.Remove(b.path("ca/issued.log")); err != nil {
		t.Fatal(err)
	}
	if err := b.Sign(r); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("without a log: error %v", err)
	}
	if _, err := os.Stat(r.OutFile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("without a log: a certificate was written (%v)", err)
	}
}

// An emptied or foreign log would hide who holds the key and what was signed.
func TestSignRefusesALogThatIsNotThisCAs(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.newCA(t, KindServer)
	r := b.signing(t, serverName)
	other := newBench(t)
	other.newCA(t, KindServer) // the same kind, pod and environment, but another CA
	path := b.path("ca/issued.log")
	issued, err := logLine(issuedLine{Time: testNow(), Serial: "1", Name: serverName, By: "Ann"})
	if err != nil {
		t.Fatal(err)
	}
	own := readFile(t, path)
	for name, log := range map[string][]byte{
		"empty":                    nil,
		"only a line break":        []byte("\n"),
		"not JSON":                 []byte("hello\n"),
		"another CA's":             readFile(t, other.path("ca/issued.log")),
		"without its first line":   issued,
		"its first line moved":     append(bytes.Clone(issued), own...),
		"its first line cut short": own[:len(own)/2],
	} {
		writeFile(t, path, log)
		if err := b.Sign(r); err == nil || !strings.Contains(err.Error(), "nothing was signed") {
			t.Errorf("%s: error %v", name, err)
		}
		if _, err := os.Stat(r.OutFile); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s: a certificate was written (%v)", name, err)
			_ = os.Remove(r.OutFile)
		}
		if !bytes.Equal(readFile(t, path), log) {
			t.Errorf("%s: the log was changed", name)
		}
	}
}

// The line must be on disk before the certificate exists, not only in the end.
func TestTheLogLineIsSyncedBeforeTheCertificateIsWritten(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.newCA(t, KindServer)
	r := b.signing(t, serverName)
	synced := false
	b.OpenLog = func(path string) (LogFile, error) {
		f, err := OpenLog(path)
		return syncSpy{LogFile: f, onSync: func() {
			synced = true
			if !strings.Contains(string(readFile(t, path)), serverName) {
				t.Error("synced before the line was written")
			}
			if info, err := os.Stat(r.OutFile); err == nil && info.Size() > 0 {
				t.Error("the certificate was written before the log line was synced")
			}
		}}, err
	}
	if err := b.Sign(r); err != nil {
		t.Fatal(err)
	}
	if !synced {
		t.Error("the log line was never synced")
	}
}

type syncSpy struct {
	LogFile
	onSync func()
}

func (s syncSpy) Sync() error { s.onSync(); return s.LogFile.Sync() }

func TestALogLineCutShortDoesNotSwallowTheNext(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.newCA(t, KindServer)
	log := b.path("ca/issued.log")
	writeFile(t, log, append(readFile(t, log), `{"time":"20`...))
	if err := b.Sign(b.signing(t, serverName)); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(readFile(t, log))), "\n")
	var last issuedLine
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &last); err != nil || last.Name != serverName {
		t.Errorf("last line %q: %v", lines[len(lines)-1], err)
	}
}

func TestExistingFilesAreNeverOverwritten(t *testing.T) {
	t.Parallel()
	for _, name := range []string{CAFile, CAKeyFile, IssuedFile} {
		b := newBench(t)
		writeFile(t, b.path(name), []byte("keep me"))
		if err := b.NewCA(caRequest(KindServer, b.dir)); err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Errorf("ca new with %s: %v", name, err)
		}
		onlyFile(t, b.dir, name)
	}
	for _, name := range []string{serverName + ".key", serverName + ".csr"} {
		b := newBench(t)
		writeFile(t, b.path(name), []byte("keep me"))
		if err := b.Request(serverName, b.dir); err == nil || !strings.Contains(err.Error(), "already exists") {
			t.Errorf("request with %s: %v", name, err)
		}
		onlyFile(t, b.dir, name)
	}
}

func onlyFile(t *testing.T, dir, name string) {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || string(readFile(t, filepath.Join(dir, name))) != "keep me" {
		t.Errorf("%s was changed, or files were left beside it: %v", name, entries)
	}
}

func TestRequestRefusesUnknownNames(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	for _, name := range []string{"", "nava-unknown", "localhost", "*.pod1.dev.internal", "pg.pod1.prod.internal", "../pg.pod1.dev.internal",
		"pg.pod01.dev.internal", "-pg.pod1.dev.internal", "pg.pod1.dev.internal.", "10.0.0.1", strings.Repeat("a", 64) + ".pod1.dev.internal"} {
		if err := b.Request(name, b.path("server")); err == nil {
			t.Errorf("%q was accepted", name)
		}
	}
	if _, err := os.Stat(b.path("server")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("something was written (%v)", err)
	}
}

func TestSignRefusesACAFolderThatWasTamperedWith(t *testing.T) {
	t.Parallel()
	b := newBench(t)
	b.newCA(t, KindServer)
	r := b.signing(t, serverName)
	original := readFile(t, b.path("ca/ca.pem"))

	other := mustAuthority(t, KindServer, "production", "pod1")
	writeFile(t, b.path("ca/ca.pem"), certificateFile("", other.cert).data)
	log := readFile(t, b.path("ca/issued.log"))
	otherLog, err := logLine(authorityLine{Serial: serialText(other.cert.SerialNumber)})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, b.path("ca/issued.log"), otherLog) // so that only the key gives it away
	b.refused(t, b.Sign(r), "don't belong together")
	writeFile(t, b.path("ca/issued.log"), log)

	block, _ := pem.Decode(original)
	block.Bytes = bytes.Replace(block.Bytes, []byte("nava server CA pod1"), []byte("nava server CA pod2"), 2)
	writeFile(t, b.path("ca/ca.pem"), pem.EncodeToMemory(block))
	b.refused(t, b.Sign(r), "isn't a valid CA certificate")
}

func TestEveryCertificateHasItsOwnSerialNumber(t *testing.T) {
	t.Parallel()
	seen := map[string]bool{}
	for range 50 {
		serial, err := newSerial()
		if err != nil {
			t.Fatal(err)
		}
		seen[serialText(serial)] = true
	}
	if len(seen) != 50 {
		t.Errorf("%d different serial numbers out of 50", len(seen))
	}
}
