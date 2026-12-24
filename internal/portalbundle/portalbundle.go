// Package portalbundle serves the support page from nava-portal (ADR-017 D6,
// TICK-1538): the vite build of portal/, embedded at build time, under /portal/
// with a Content-Security-Policy that allows only the page's own address, and
// index.html as the fallback for the page's own routes.
package portalbundle

import (
	"bytes"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"path"
	"regexp"
	"strconv"
	"strings"
)

// Prefix is the path the page is served under.
const Prefix = "/portal/"

// CSP is the page's Content-Security-Policy. It talks to, loads from and posts
// to its own address only; worker-src is the bot puzzle's worker.
const CSP = "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
	"connect-src 'self'; worker-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'"

//go:embed all:assets
var assets embed.FS

// Embedded is the page build copied into assets/ by task portal:embed (the
// image build does the same). The repository holds a placeholder.
func Embedded() fs.FS {
	sub, _ := fs.Sub(assets, "assets") // only fails on an invalid name; this one is a constant
	return sub
}

var (
	// metaNonce makes UI SDK adopt constructed style sheets instead of writing
	// <style> elements, which the policy refuses.
	metaNonce = regexp.MustCompile(`<meta\s+property="csp-nonce"\s*/?>`)
	// hashed is a build output name that carries a content hash: only these may
	// be cached.
	hashed = regexp.MustCompile(`^assets/[^/]+-[0-9A-Za-z_-]{8}\.[0-9A-Za-z]+$`)
)

func contentType(name string) string {
	switch path.Ext(name) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js":
		return "text/javascript"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json":
		return "application/json"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".woff2":
		return "font/woff2"
	}
	return "application/octet-stream"
}

// Handler serves the build in fsys under Prefix. Everything but a hashed asset
// is no-store, like the API beside it. It fails on a bundle without an
// index.html that carries the csp-nonce meta tag.
func Handler(fsys fs.FS) (http.Handler, error) {
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		return nil, fmt.Errorf("portalbundle: no index.html in the bundle: run task portal:embed: %w", err)
	}
	if !metaNonce.Match(index) {
		return nil, errors.New(`portalbundle: index.html has no <meta property="csp-nonce"> tag`)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", CSP)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		rest, ok := strings.CutPrefix(r.URL.Path, Prefix)
		if !ok {
			http.NotFound(w, r)
			return
		}
		name, body, cache := "index.html", index, "no-store"
		if file := strings.TrimPrefix(path.Clean("/"+rest), "/"); file != "" && file != name {
			b, err := fs.ReadFile(fsys, file)
			switch {
			case err == nil:
				name, body = file, b
				if hashed.MatchString(file) {
					cache = "public, max-age=31536000, immutable"
				}
			// Anything else is a route of the page, but a missing file with an
			// extension is a gone chunk, not a route.
			case path.Ext(file) != "":
				http.NotFound(w, r)
				return
			}
		}
		h.Set("Content-Type", contentType(name))
		h.Set("Cache-Control", cache)
		h.Set("Content-Length", strconv.Itoa(len(body)))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = bytes.NewReader(body).WriteTo(w)
		}
	}), nil
}
