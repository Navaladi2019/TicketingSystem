# TLS and Host test by the Technical Architect

Attached to the round 1 review of ADR-011-A1 (TICK-1591). Run with `go test -v .` in an empty module; needs `curl` and `python`.

```go
package s

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"math/big"
	"net"
	"net/http"
	"os/exec"
	"strings"
	"testing"
	"time"
)

const host = "t00000000000000000000.in.example.test"

func cfg() *tls.Config {
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	c := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"*.in.example.test"}, NotAfter: time.Now().Add(time.Hour)}
	der, _ := x509.CreateCertificate(rand.Reader, c, c, &k.PublicKey, k)
	return &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"http/1.1"},
		Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: k}},
		GetConfigForClient: func(h *tls.ClientHelloInfo) (*tls.Config, error) {
			if !strings.EqualFold(h.ServerName, host) {
				return nil, errors.New("sni")
			}
			return nil, nil
		}}
}

var h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	if !strings.EqualFold(r.Host, r.TLS.ServerName) { // the A1 spike's check, unchanged
		w.Header().Set("Connection", "close")
		w.WriteHeader(421)
	}
	fmt.Fprintf(w, "proto=%s Host=%q SNI=%q", r.Proto, r.Host, r.TLS.ServerName)
})

func TestServeTLSAddsH2(t *testing.T) {
	for _, m := range []string{"tls.NewListener+Serve", "ServeTLS", "ServeTLS+Protocols{HTTP1}"} {
		ln, _ := net.Listen("tcp", "127.0.0.1:0")
		s := &http.Server{Handler: h, TLSConfig: cfg()}
		switch m {
		case "tls.NewListener+Serve":
			go s.Serve(tls.NewListener(ln, s.TLSConfig))
		case "ServeTLS":
			go s.ServeTLS(ln, "", "")
		default:
			p := new(http.Protocols)
			p.SetHTTP1(true)
			s.Protocols = p
			go s.ServeTLS(ln, "", "")
		}
		c, err := tls.Dial("tcp", ln.Addr().String(), &tls.Config{ServerName: host, InsecureSkipVerify: true, NextProtos: []string{"h2"}})
		if err != nil {
			t.Logf("%-28s h2-only client: %v", m, err)
			s.Close()
			continue
		}
		t.Logf("%-28s negotiated=%q", m, c.ConnectionState().NegotiatedProtocol)
		s.Close()
	}
}

func TestHostPort(t *testing.T) {
	ln, _ := net.Listen("tcp", "127.0.0.1:0")
	s := &http.Server{Handler: h}
	go s.Serve(tls.NewListener(ln, cfg()))
	defer s.Close()
	a := ln.Addr().String()
	_, port, _ := net.SplitHostPort(a)
	for _, u := range []string{"https://" + host + "/", "https://" + host + ":443/", "https://" + host + ":" + port + "/"} {
		tr := &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}, Dial: func(_, _ string) (net.Conn, error) { return net.Dial("tcp", a) }}
		r, err := (&http.Client{Transport: tr}).Get(u)
		if err != nil {
			t.Fatal(err)
		}
		b := make([]byte, 300)
		n, _ := r.Body.Read(b)
		t.Logf("go     %-55s %d %s", u, r.StatusCode, b[:n])
		p := "443"
		if strings.HasSuffix(u, ":"+port+"/") {
			p = port
		}
		out, err := exec.Command("curl", "-sk", "-w", " %{http_code}", "--connect-to", host+":"+p+":"+a, u).CombinedOutput()
		t.Logf("curl   %-55s %s %v", u, out, err)
	}
	py := `
import ssl,sys,http.client,socket
h,p=sys.argv[1],int(sys.argv[2])
c=ssl._create_unverified_context()
for lbl,sni,hdr in (("no SNI",None,h),("Host :443",h,h+":443")):
    try:
        s=c.wrap_socket(socket.create_connection(("127.0.0.1",p)),server_hostname=sni)
        s.sendall(("GET / HTTP/1.1\r\nHost: %s\r\n\r\n"%hdr).encode()); print(lbl,s.recv(500).split(b"\r\n")[0])
    except Exception as e: print(lbl,repr(e))
`
	out, _ := exec.Command("python", "-I", "-c", py, host, port).CombinedOutput()
	t.Logf("python %s", out)
}
```
