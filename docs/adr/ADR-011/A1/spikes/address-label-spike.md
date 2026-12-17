# Spike: labels in the database and on the TLS listener

*2026-12-17, TICK-1591, by the Solution Architect.* PostgreSQL 16.10 in a throwaway container, and go1.27.5 on Windows. No timing was measured.

**Verdict:** ADR-011-A1 A1-1, A1-3, A1-4, A1-6 and A1-9 work as written.

**Corrected in review.** This test compares `Host` with the server name including a port, which refuses correct senders. A1 removes the port first (finding T1). It also needs `Serve` on a `tls.NewListener`: `ServeTLS` would switch HTTP/2 back on (T2). See the [Technical Architect's review](../critique/technical-architect-round1.md).

**Limits.** The tables are reduced copies, not the real migrations. The label column was added to a table with forced row-level security, owned by a role that isn't a superuser, as in the real schema. The TLS test has no PROXY protocol and no client certificates; spike S1 covers those. Adding the column rewrites `tenants` under an exclusive lock. The table is small, but the time wasn't measured.

## Database: output

`42501` = not allowed, `23503` = foreign key, `23505` = duplicate, `23514` = check failed.

```text
INSERT 0 2
T1 owner sees no rows under FORCE RLS
0
T2 add the column: existing rows get their own label
2002|2002|t
T3 onboarding cannot choose a label (42501), and gets one without naming it
ERROR:  42501
INSERT 0 1
T4 nobody but the owner can change a label (42501)
ERROR:  42501
INSERT 0 2
T5 A and B both hold the mailbox "support"
INSERT 0 2
INSERT 0 1
T6 B binds a mailbox under label A: 23503
ERROR:  23503
T7 the same tenant takes the name twice: 23505. A name of 30 characters: 23514
ERROR:  23505
ERROR:  23514
T8 lookup as nava_inbound with no tenant set: right label 1 row, label B with endpoint A 0 rows, unknown label 0 rows
1
0
0
T9 nava_inbound cannot read tenants (42501)
ERROR:  42501
T10 a tenant with a binding cannot be deleted, even by a superuser: 23503
DELETE 1
UPDATE 2
DELETE 2
ERROR:  23503
```

## TLS: output

```text
=== RUN   TestSNIGate
    label_test.go:85: sni="t00000000000000000000.in.example.test" alpn=[h2 http/1.1] err=<nil> proto="http/1.1"
    label_test.go:85: sni="mail.in.example.test" alpn=[] err=<nil> proto=""
    label_test.go:85: sni="" alpn=[] err=remote error: tls: internal error proto=""
    label_test.go:85: sni="www.in.example.test" alpn=[] err=remote error: tls: internal error proto=""
    label_test.go:85: sni="x.t00000000000000000000.in.example.test" alpn=[] err=remote error: tls: internal error proto=""
    label_test.go:85: sni="other.test" alpn=[] err=remote error: tls: internal error proto=""
    label_test.go:85: sni="t00000000000000000000.in.example.test" alpn=[h2] err=remote error: tls: no application protocol proto=""
--- PASS: TestSNIGate (0.04s)
=== RUN   TestHostAndResumption
    label_test.go:110: tls=303 ticket of A offered to B: 200 HTTP/1.1 t11111111111111111111.in.example.test resumed=true
    label_test.go:115: sni A, Host B: 421
    label_test.go:110: tls=304 ticket of A offered to B: 200 HTTP/1.1 t11111111111111111111.in.example.test resumed=true
    label_test.go:115: sni A, Host B: 421
--- PASS: TestHostAndResumption (0.03s)
PASS
ok  	github.com/Navaladi2019/TicketingSystem/scratch/a1/tls	2.786s
```

## Database: script

```sql
\set ON_ERROR_STOP 0
\set VERBOSITY sqlstate
CREATE ROLE mig NOSUPERUSER; CREATE ROLE nava_app; CREATE ROLE nava_onboard; CREATE ROLE nava_inbound;
GRANT CREATE, USAGE ON SCHEMA public TO mig, nava_app, nava_onboard, nava_inbound; REVOKE CREATE ON SCHEMA public FROM nava_app, nava_onboard, nava_inbound;
SET ROLE mig;
CREATE TABLE tenants (id uuid PRIMARY KEY, state text NOT NULL);
INSERT INTO tenants SELECT gen_random_uuid(), 'active' FROM generate_series(1,2000);
INSERT INTO tenants VALUES ('00000000-0000-4000-8000-00000000000a','active'),('00000000-0000-4000-8000-00000000000b','active');
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY; ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
CREATE POLICY t_sel ON tenants FOR SELECT TO nava_app USING (id = NULLIF(current_setting('app.tenant_id', true),'')::uuid);
CREATE POLICY t_ins ON tenants FOR INSERT TO nava_onboard WITH CHECK (id = NULLIF(current_setting('app.tenant_id', true),'')::uuid);
\echo T1 owner sees no rows under FORCE RLS
SELECT count(*) FROM tenants;
\echo T2 add the column: existing rows get their own label
BEGIN;
ALTER TABLE tenants ADD COLUMN address_label text NOT NULL DEFAULT ('t' || left(gen_random_uuid()::text, 8) || right(gen_random_uuid()::text, 12));
ALTER TABLE tenants ADD CONSTRAINT tenants_address_label_check CHECK (address_label ~ '^t[0-9a-f]{20}$'),
  ADD CONSTRAINT tenants_address_label_key UNIQUE (address_label), ADD CONSTRAINT tenants_id_address_label_key UNIQUE (id, address_label);
COMMIT;
RESET ROLE;
SELECT count(*), count(DISTINCT address_label) AS distinct_labels, bool_and(address_label ~ '^t[0-9a-f]{20}$') AS ok FROM tenants;
GRANT SELECT (id, state, address_label) ON tenants TO nava_app; GRANT INSERT (id, state) ON tenants TO nava_onboard;
\echo T3 onboarding cannot choose a label (42501), and gets one without naming it
BEGIN; SET LOCAL ROLE nava_onboard; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-00000000000c',true);
INSERT INTO tenants (id,state,address_label) VALUES ('00000000-0000-4000-8000-00000000000c','provisioning','t00000000000000000000'); ROLLBACK;
BEGIN; SET LOCAL ROLE nava_onboard; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-00000000000c',true);
INSERT INTO tenants (id,state) VALUES ('00000000-0000-4000-8000-00000000000c','provisioning'); COMMIT;
\echo T4 nobody but the owner can change a label (42501)
BEGIN; SET LOCAL ROLE nava_app; UPDATE tenants SET address_label='t00000000000000000000'; ROLLBACK;
SET ROLE mig;
CREATE TABLE inbound_endpoint (tenant_id uuid NOT NULL REFERENCES tenants, id uuid DEFAULT gen_random_uuid(), PRIMARY KEY (tenant_id,id));
CREATE TABLE inbound_binding (
 kind text NOT NULL CHECK (kind IN ('endpoint','mailbox')), label text NOT NULL, route_key text NOT NULL, tenant_id uuid NOT NULL, endpoint_id uuid, retired_at timestamptz,
 PRIMARY KEY (kind,label,route_key),
 CONSTRAINT inbound_binding_tenant_label_fkey FOREIGN KEY (tenant_id,label) REFERENCES tenants (id,address_label),
 FOREIGN KEY (tenant_id,endpoint_id) REFERENCES inbound_endpoint ON DELETE SET NULL (endpoint_id),
 CHECK (retired_at IS NOT NULL OR endpoint_id IS NOT NULL),
 CHECK (kind <> 'endpoint' OR endpoint_id IS NULL OR route_key = endpoint_id::text),
 CHECK (kind <> 'mailbox' OR route_key ~ '^[a-z0-9][a-z0-9-]{0,28}$'));
ALTER TABLE inbound_binding ENABLE ROW LEVEL SECURITY; ALTER TABLE inbound_binding FORCE ROW LEVEL SECURITY;
CREATE POLICY b_ins ON inbound_binding FOR INSERT TO nava_app WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true),'')::uuid);
CREATE POLICY b_lookup ON inbound_binding FOR SELECT TO nava_inbound USING (retired_at IS NULL);
GRANT INSERT ON inbound_binding TO nava_app; GRANT SELECT (kind,label,route_key,tenant_id,endpoint_id) ON inbound_binding TO nava_inbound;
ALTER TABLE inbound_endpoint DISABLE ROW LEVEL SECURITY;
INSERT INTO inbound_endpoint VALUES ('00000000-0000-4000-8000-00000000000a','aaaaaaaa-0000-4000-8000-000000000001'),('00000000-0000-4000-8000-00000000000b','bbbbbbbb-0000-4000-8000-000000000001');
RESET ROLE;
SELECT address_label AS la FROM tenants WHERE id='00000000-0000-4000-8000-00000000000a' \gset
SELECT address_label AS lb FROM tenants WHERE id='00000000-0000-4000-8000-00000000000b' \gset
\echo T5 A and B both hold the mailbox "support"
BEGIN; SET LOCAL ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-00000000000a',true);
INSERT INTO inbound_binding VALUES ('mailbox',:'la','support','00000000-0000-4000-8000-00000000000a','aaaaaaaa-0000-4000-8000-000000000001'),('endpoint',:'la','aaaaaaaa-0000-4000-8000-000000000001','00000000-0000-4000-8000-00000000000a','aaaaaaaa-0000-4000-8000-000000000001'); COMMIT;
BEGIN; SET LOCAL ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-00000000000b',true);
INSERT INTO inbound_binding VALUES ('mailbox',:'lb','support','00000000-0000-4000-8000-00000000000b','bbbbbbbb-0000-4000-8000-000000000001'); COMMIT;
\echo T6 B binds a mailbox under label A: 23503
BEGIN; SET LOCAL ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-00000000000b',true);
INSERT INTO inbound_binding VALUES ('mailbox',:'la','billing','00000000-0000-4000-8000-00000000000b','bbbbbbbb-0000-4000-8000-000000000001'); ROLLBACK;
\echo T7 the same tenant takes the name twice: 23505. A name of 30 characters: 23514
BEGIN; SET LOCAL ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-00000000000b',true);
INSERT INTO inbound_binding VALUES ('mailbox',:'lb','support','00000000-0000-4000-8000-00000000000b','bbbbbbbb-0000-4000-8000-000000000001'); ROLLBACK;
BEGIN; SET LOCAL ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-00000000000b',true);
INSERT INTO inbound_binding VALUES ('mailbox',:'lb',repeat('a',30),'00000000-0000-4000-8000-00000000000b','bbbbbbbb-0000-4000-8000-000000000001'); ROLLBACK;
\echo T8 lookup as nava_inbound with no tenant set: right label 1 row, label B with endpoint A 0 rows, unknown label 0 rows
SET ROLE nava_inbound;
SELECT count(*) FROM inbound_binding WHERE kind='endpoint' AND label=:'la' AND route_key='aaaaaaaa-0000-4000-8000-000000000001';
SELECT count(*) FROM inbound_binding WHERE kind='endpoint' AND label=:'lb' AND route_key='aaaaaaaa-0000-4000-8000-000000000001';
SELECT count(*) FROM inbound_binding WHERE kind='endpoint' AND label='t00000000000000000000' AND route_key='aaaaaaaa-0000-4000-8000-000000000001';
\echo T9 nava_inbound cannot read tenants (42501)
SELECT address_label FROM tenants;
RESET ROLE;
\echo T10 a tenant with a binding cannot be deleted, even by a superuser: 23503
DELETE FROM inbound_binding WHERE kind='endpoint'; UPDATE inbound_binding SET retired_at=now(), endpoint_id=NULL; DELETE FROM inbound_endpoint;
DELETE FROM tenants WHERE id='00000000-0000-4000-8000-00000000000a';
```

## TLS: test

```go
package tls

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"
)

const base = "in.example.test"
const a, b = "t00000000000000000000", "t11111111111111111111"

var labelRE = regexp.MustCompile(`^t[0-9a-f]{20}$`)

func hostOK(h string) bool {
	l, ok := strings.CutSuffix(strings.ToLower(h), "."+base)
	return ok && (labelRE.MatchString(l) || l == "mail")
}

func start(t *testing.T) (string, *x509.CertPool) {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	c := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"*." + base}, NotAfter: time.Now().Add(time.Hour), IsCA: true, BasicConstraintsValid: true}
	der, err := x509.CreateCertificate(rand.Reader, c, c, &k.PublicKey, k)
	if err != nil {
		t.Fatal(err)
	}
	leaf, _ := x509.ParseCertificate(der)
	pool := x509.NewCertPool()
	pool.AddCert(leaf)
	cert := &tls.Certificate{Certificate: [][]byte{der}, PrivateKey: k}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12, ClientAuth: tls.RequestClientCert, NextProtos: []string{"http/1.1"},
		Certificates: []tls.Certificate{*cert},
		GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
			if !hostOK(h.ServerName) {
				return nil, errors.New("sni")
			}
			return nil, nil
		}}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.EqualFold(r.Host, r.TLS.ServerName) {
			w.Header().Set("Connection", "close")
			w.WriteHeader(421)
			return
		}
		fmt.Fprintf(w, "%s %s resumed=%v", r.Proto, r.TLS.ServerName, r.TLS.DidResume)
	})}
	go srv.Serve(tls.NewListener(ln, cfg))
	t.Cleanup(func() { srv.Close() })
	return ln.Addr().String(), pool
}

func TestSNIGate(t *testing.T) {
	addr, pool := start(t)
	for _, c := range []struct {
		sni  string
		alpn []string
		ok   bool
	}{
		{a + "." + base, []string{"h2", "http/1.1"}, true},
		{"mail." + base, nil, true},
		{"", nil, false}, {"www." + base, nil, false}, {"x." + a + "." + base, nil, false}, {"other.test", nil, false},
		{a + "." + base, []string{"h2"}, false},
	} {
		conn, err := tls.Dial("tcp", addr, &tls.Config{ServerName: c.sni, RootCAs: pool, NextProtos: c.alpn, InsecureSkipVerify: c.sni == "" || !c.ok})
		got := ""
		if err == nil {
			got = conn.ConnectionState().NegotiatedProtocol
			conn.Close()
		}
		t.Logf("sni=%q alpn=%v err=%v proto=%q", c.sni, c.alpn, err, got)
		if (err == nil) != c.ok || got == "h2" {
			t.Errorf("want ok=%v", c.ok)
		}
	}
}

func TestHostAndResumption(t *testing.T) {
	for _, v := range []uint16{tls.VersionTLS12, tls.VersionTLS13} {
		addr, pool := start(t)
		cache := oneSession{tls.NewLRUClientSessionCache(1)} // offers A's ticket to B as well
		get := func(sni, host string) (int, string) {
			tr := &http.Transport{DisableKeepAlives: true, TLSClientConfig: &tls.Config{ServerName: sni, RootCAs: pool, ClientSessionCache: cache, MaxVersion: v},
				Dial: func(_, _ string) (net.Conn, error) { return net.Dial("tcp", addr) }}
			r, err := (&http.Client{Transport: tr}).Get("https://" + host + "/")
			if err != nil {
				return 0, err.Error()
			}
			defer r.Body.Close()
			body, _ := io.ReadAll(r.Body)
			return r.StatusCode, string(body)
		}
		ha, hb := a+"."+base, b+"."+base
		get(ha, ha)
		code, body := get(hb, hb)
		t.Logf("tls=%x ticket of A offered to B: %d %s", v, code, body)
		if code != 200 || !strings.Contains(body, hb) {
			t.Error("ServerName is not the current ClientHello's")
		}
		code, _ = get(ha, hb)
		t.Logf("sni A, Host B: %d", code)
		if code != 421 {
			t.Error("want 421")
		}
	}
}

type oneSession struct{ tls.ClientSessionCache }

func (o oneSession) Get(string) (*tls.ClientSessionState, bool)    { return o.ClientSessionCache.Get("x") }
func (o oneSession) Put(_ string, s *tls.ClientSessionState)       { o.ClientSessionCache.Put("x", s) }
```
