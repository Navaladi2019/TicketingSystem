package main

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"flag"
	"fmt"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"time"
)

// The channel of RFC-052 D19 and D20: the worker opens one TLS connection per
// attempt, and both sides show a certificate from a CA used for nothing else.

const (
	certDir = "/sp2/certs"
	keyFile = certDir + "/engine.key"
)

// certsMain makes throwaway certificates in the run's own volume.
func certsMain([]string) {
	must(os.MkdirAll(certDir, 0o755))
	caKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	must(err)
	ca := &x509.Certificate{
		SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "sp2-ca"},
		NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(48 * time.Hour),
		IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign,
	}
	caDER, err := x509.CreateCertificate(rand.Reader, ca, ca, &caKey.PublicKey, caKey)
	must(err)
	writePEM("ca.crt", "CERTIFICATE", caDER, 0o644)
	for i, role := range []struct {
		name  string
		usage x509.ExtKeyUsage
	}{{"engine", x509.ExtKeyUsageServerAuth}, {"worker", x509.ExtKeyUsageClientAuth}} {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		must(err)
		der, err := x509.CreateCertificate(rand.Reader, &x509.Certificate{
			SerialNumber: big.NewInt(int64(i + 2)), Subject: pkix.Name{CommonName: role.name}, DNSNames: []string{role.name},
			NotBefore: ca.NotBefore, NotAfter: ca.NotAfter,
			KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{role.usage},
		}, ca, &key.PublicKey, caKey)
		must(err)
		keyDER, err := x509.MarshalECPrivateKey(key)
		must(err)
		writePEM(role.name+".crt", "CERTIFICATE", der, 0o644)
		writePEM(role.name+".key", "EC PRIVATE KEY", keyDER, 0o600)
	}
}

func writePEM(name, kind string, der []byte, mode os.FileMode) {
	must(os.WriteFile(filepath.Join(certDir, name), pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: der}), mode))
}

func tlsConfig(role string) *tls.Config {
	cert, err := tls.LoadX509KeyPair(filepath.Join(certDir, role+".crt"), filepath.Join(certDir, role+".key"))
	must(err)
	caPEM, err := os.ReadFile(filepath.Join(certDir, "ca.crt"))
	must(err)
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(caPEM)
	return &tls.Config{
		MinVersion: tls.VersionTLS13, Certificates: []tls.Certificate{cert},
		RootCAs: pool, ClientCAs: pool, ClientAuth: tls.RequireAndVerifyClientCert, ServerName: "engine",
		SessionTicketsDisabled: true, // every attempt pays for a full handshake
	}
}

// serveMain is the engine container for the start case: TLS on 9000, plain TCP
// on 9001 to compare with TICK-705. The client uses one at a time.
func serveMain([]string) {
	s := newSupervisor(turnLimitMs*time.Millisecond, 2)
	jobs := make(chan net.Conn)
	listen := func(port string, conf *tls.Config) {
		ln, err := net.Listen("tcp", port)
		must(err)
		if conf != nil {
			ln = tls.NewListener(ln, conf)
		}
		for {
			conn, err := ln.Accept()
			must(err)
			jobs <- conn
		}
	}
	go listen(":9000", tlsConfig("engine"))
	go listen(":9001", nil)
	for conn := range jobs {
		s.waitFull()
		line, err := bufio.NewReaderSize(conn, 1<<16).ReadBytes('\n')
		var t turn
		if err == nil && json.Unmarshal(line, &t) == nil {
			out := json.NewEncoder(conn)
			s.execute(t.Code, func(a answer) { _ = out.Encode(a) })
			s.waitFull()
			_ = out.Encode(answer{Ready: true}) // a spare is ready again
		}
		conn.Close()
	}
}

// clientMain is the worker's side: from opening the channel to the answer.
func clientMain(args []string) {
	fs := flag.NewFlagSet("client", flag.ExitOnError)
	n := fs.Int("n", 1000, "runs per channel")
	host := fs.String("host", "engine", "engine container")
	must(fs.Parse(args))
	conf := tlsConfig("worker")

	dial := func(secure bool) (net.Conn, error) {
		if secure {
			return tls.Dial("tcp", *host+":9000", conf)
		}
		return net.Dial("tcp", *host+":9001")
	}
	once := func(secure bool, i int) (time.Duration, answer) {
		start := time.Now()
		conn, err := dial(secure)
		must(err)
		defer conn.Close()
		must(json.NewEncoder(conn).Encode(turn{Code: handlerJS + handlerCall(i)}))
		in := bufio.NewReader(conn)
		line, err := in.ReadBytes('\n')
		took := time.Since(start)
		must(err)
		var a answer
		must(json.Unmarshal(line, &a))
		_, err = in.ReadBytes('\n') // the next run starts with a spare ready
		must(err)
		return took, a
	}
	for i := 0; ; i++ { // the engine container may still be starting
		conn, err := dial(false)
		if err == nil {
			conn.Close()
			break
		}
		if i == 300 {
			panic(err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, channel := range []struct {
		name   string
		secure bool
	}{{"TLS, both certificates", true}, {"plain TCP, as TICK-705", false}} {
		var times, inside []time.Duration
		wrong := 0
		for i := range *n {
			took, a := once(channel.secure, i)
			if !handlerOK(a, i) {
				wrong++
			}
			times = append(times, took)
			inside = append(inside, time.Duration(a.Ms*float64(time.Millisecond)))
			emit(map[string]any{"case": "start", "tls": channel.secure, "run": i, "ms": ms(took), "child_ms": a.Ms, "err": a.Err})
		}
		text := fmt.Sprintf("start, %s: open to answer %s (pass p95 <= 5); of that inside the engine %s; %d wrong",
			channel.name, summary(times), summary(inside), wrong)
		if channel.secure {
			verdict(pct(times, 95) <= 5*time.Millisecond && wrong == 0, "%s", text)
		} else {
			fmt.Println("INFO " + text)
		}
	}
}
