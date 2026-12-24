// Command portalproxy is the development stack's reverse proxy for tenants'
// support addresses (ADR-017 D6): http://<slug>.portal.localhost:<port>. It
// sends /portal to nava-portal and everything else to nava-core, keeps the Host
// header, and overwrites X-Real-IP. An installation uses its own proxy with the
// same rules (docs/operations/support-portal.md).
package main

import (
	"errors"
	"flag"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"time"
)

func main() {
	addr := flag.String("addr", ":8080", "listen address")
	portal := flag.String("portal", "http://nava-portal:8082", "nava-portal's URL")
	core := flag.String("core", "http://nava-core:8080", "nava-core's URL")
	flag.Parse()
	h, err := newProxy(*portal, *core)
	if err != nil {
		log.Fatal(err)
	}
	srv := &http.Server{Addr: *addr, Handler: h, ReadHeaderTimeout: 5 * time.Second}
	log.Printf("portalproxy listening on %s", *addr)
	log.Fatal(srv.ListenAndServe())
}

func newProxy(portal, core string) (http.Handler, error) {
	portalURL, err := target(portal)
	if err != nil {
		return nil, err
	}
	coreURL, err := target(core)
	if err != nil {
		return nil, err
	}
	proxy := &httputil.ReverseProxy{Rewrite: func(p *httputil.ProxyRequest) {
		to := coreURL
		if path := p.In.URL.Path; path == "/portal" || strings.HasPrefix(path, "/portal/") {
			to = portalURL
		}
		p.SetURL(to)
		p.Out.Host = p.In.Host
		p.Out.Header.Del("X-Real-IP")
		if ip, _, err := net.SplitHostPort(p.In.RemoteAddr); err == nil {
			p.Out.Header.Set("X-Real-IP", ip)
		}
	}}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /-/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/-/healthz" {
			mux.ServeHTTP(w, r)
			return
		}
		proxy.ServeHTTP(w, r)
	}), nil
}

func target(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, errors.New("portalproxy: want a URL such as http://nava-core:8080")
	}
	return u, nil
}
