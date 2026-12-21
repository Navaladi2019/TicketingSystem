// Package consolebundle serves the browser console from nava-core (ADR-013 D4,
// TICK-1376): the vite build embedded at build time, served at "/" with the
// console's Content-Security-Policy, with index.html as the fallback for every
// path outside the API, and /console/config.json as the runtime configuration.
package consolebundle

import (
	"bytes"
	"cmp"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"net/netip"
	"net/url"
	"path"
	"regexp"
	"strings"
)

// ConfigPath is where the runtime configuration is served.
const ConfigPath = "/console/config.json"

// ClientID is the console's Keycloak client (ADR-013 D3).
const ClientID = "nava-web"

//go:embed all:assets
var assets embed.FS

// Embedded is the console build copied into assets/ by task console:embed.
func Embedded() fs.FS {
	sub, _ := fs.Sub(assets, "assets") // only fails on an invalid name; this one is a constant
	return sub
}

// metaNonce is the <meta property="csp-nonce"> tag with no value (T3): it makes
// UI SDK adopt constructed style sheets instead of writing <style> elements.
var metaNonce = regexp.MustCompile(`<meta\s+property="csp-nonce"\s*/?>`)

// hashed matches a build output file name that carries a content hash, such
// as assets/index-4f3a9c1b.js. Only these may be cached for a year. Vite's
// default shape is name-hash.ext with an 8-character base64url hash, directly
// under assets/; a long file name alone is not a hash.
var hashed = regexp.MustCompile(`^assets/[^/]+-[0-9A-Za-z_-]{8}\.[0-9A-Za-z]+$`)

// Config is the runtime configuration for the console.
type Config struct {
	// Issuer is the Keycloak realm URL the console signs in against.
	Issuer string
	// BuildID identifies the build, for the chunk-reload guard (T10).
	BuildID string
	// ConfigPath is where this app's configuration is served; empty means
	// the console's, ConfigPath.
	ConfigPath string
	// ClientID is this app's Keycloak client; empty means the console's,
	// ClientID.
	ClientID string
}

// CSP returns the exact Content-Security-Policy for issuer, a realm URL; only
// its origin enters the policy.
func CSP(issuer string) (string, error) {
	origin, err := Origin(issuer)
	if err != nil {
		return "", err
	}
	return "default-src 'none'; script-src 'self'; style-src 'self'; img-src 'self' data:; font-src 'self'; " +
		"connect-src 'self' " + origin + "; form-action 'self' " + origin + "; " +
		"frame-ancestors 'none'; base-uri 'none'; object-src 'none'", nil
}

var (
	dnsLabel = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?$`)
	digits   = regexp.MustCompile(`^[0-9]+$`)
)

// Origin returns the scheme://host[:port] of issuer, a realm URL, with the host
// lower-cased. The host must be a plain DNS name, an IPv4 literal or a bracketed
// IPv6 literal and the port all digits, so the value can never add a source
// expression or a directive to the CSP it is written into.
func Origin(issuer string) (string, error) {
	bad := errors.New("consolebundle: issuer must be an http or https URL with a DNS name, IPv4 or bracketed IPv6 host")
	u, err := url.Parse(issuer)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil {
		return "", bad
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	switch {
	case strings.HasPrefix(u.Host, "["):
		ip, perr := netip.ParseAddr(host)
		if perr != nil || !ip.Is6() || ip.Zone() != "" {
			return "", bad
		}
		host = "[" + host + "]"
	default:
		if ip, perr := netip.ParseAddr(host); perr == nil {
			if !ip.Is4() {
				return "", bad
			}
		} else if !validDNS(host) {
			return "", bad
		}
	}
	hostPort := host
	if strings.HasSuffix(u.Host, ":") || (port != "" && !digits.MatchString(port)) {
		return "", bad
	}
	if port != "" {
		hostPort += ":" + port
	}
	return u.Scheme + "://" + hostPort, nil
}

func validDNS(h string) bool {
	if h == "" || len(h) > 253 {
		return false
	}
	for l := range strings.SplitSeq(h, ".") {
		if len(l) > 63 || !dnsLabel.MatchString(l) {
			return false
		}
	}
	return true
}

// CanaryRouteMarker is in every file of the console's canary build (vite
// --mode canary, ADR-013 D5, TICK-1379) that holds the test-only route which
// loads a record through the SDK. A production bundle never holds it.
const CanaryRouteMarker = "nava-canary-test-route"

// DraftMarker is the attribute every S57 draft screen carries (console/src/drafts/DraftTag.tsx).
// Only a `--mode drafts` build holds it; a release bundle never does.
const DraftMarker = "data-nava-draft"

// Check fails unless fsys holds an index.html that carries the csp-nonce meta
// tag: a missing bundle is an error, never an empty site. It also fails when
// any file holds CanaryRouteMarker, so neither the embed step nor nava-core
// at start-up accepts the e2e canary build. The same goes for DraftMarker: the
// draft screens (S57) ship only in the drafts build, never in nava-core.
func Check(fsys fs.FS) error {
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		return fmt.Errorf("consolebundle: no index.html in the bundle: run task console:embed: %w", err)
	}
	if !metaNonce.Match(index) {
		return errors.New(`consolebundle: index.html has no <meta property="csp-nonce"> tag`)
	}
	return fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		if bytes.Contains(b, []byte(CanaryRouteMarker)) {
			return fmt.Errorf("consolebundle: %s holds the e2e canary route (%s): this is the canary build, not a production one", p, CanaryRouteMarker)
		}
		if bytes.Contains(b, []byte(DraftMarker)) {
			return fmt.Errorf("consolebundle: %s holds the draft screens (%s): this is the drafts build, not a production one", p, DraftMarker)
		}
		return nil
	})
}

// Unhashed lists the files under assets/ in fsys whose names do not carry a
// content hash (the hashed pattern), so assetCache would serve them no-cache.
// CI fails on any (TICK-1378): a Vite upgrade that changed the hash shape
// would otherwise quietly turn every asset into no-cache.
func Unhashed(fsys fs.FS) ([]string, error) {
	var bad []string
	err := fs.WalkDir(fsys, "assets", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() && !hashed.MatchString(p) {
			bad = append(bad, p)
		}
		return nil
	})
	return bad, err
}

// Handler serves fsys. Every response carries the CSP and the other D4
// headers. Reserved prefixes answer 404 here, so the mount can never stand in
// for an API route.
func Handler(fsys fs.FS, cfg Config) (http.Handler, error) {
	if err := Check(fsys); err != nil {
		return nil, err
	}
	csp, err := CSP(cfg.Issuer)
	if err != nil {
		return nil, err
	}
	index, err := fs.ReadFile(fsys, "index.html")
	if err != nil {
		return nil, fmt.Errorf("consolebundle: read index.html: %w", err)
	}
	configPath, clientID := cmp.Or(cfg.ConfigPath, ConfigPath), cmp.Or(cfg.ClientID, ClientID)
	// Marshalling a struct of plain strings cannot fail.
	conf, _ := json.Marshal(struct {
		Issuer   string `json:"issuer"`
		ClientID string `json:"client_id"`
		BuildID  string `json:"build_id"`
	}{cfg.Issuer, clientID, cfg.BuildID})

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		switch r.Method {
		case http.MethodGet, http.MethodHead:
		default:
			h.Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		p := r.URL.Path
		if IsReserved(p) {
			http.NotFound(w, r)
			return
		}
		if p == configPath {
			h.Set("Content-Type", "application/json")
			h.Set("Cache-Control", "no-cache")
			serve(w, r, conf)
			return
		}
		name := strings.TrimPrefix(path.Clean("/"+p), "/")
		if name != "" && name != "index.html" && fs.ValidPath(name) {
			if info, err := fs.Stat(fsys, name); err == nil && !info.IsDir() {
				if body, err := fs.ReadFile(fsys, name); err == nil {
					h.Set("Cache-Control", assetCache(name))
					serve(w, r, body, name)
					return
				}
			}
		}
		// Anything else is a client-side route: the shell. A missing file with an
		// extension (a gone chunk) is a 404, so the router can reload once (T10).
		if path.Ext(p) != "" && name != "index.html" {
			http.NotFound(w, r)
			return
		}
		h.Set("Cache-Control", "no-cache")
		serve(w, r, index, "index.html")
	}), nil
}

// IsReserved reports whether p belongs to the API, the widget bundle, or the
// health and metrics endpoints.
func IsReserved(p string) bool {
	// The API, the widget bundle, and the health and metrics endpoints.
	for _, r := range []string{"/api/", "/embed/", "/healthz", "/readyz", "/metrics"} {
		if strings.HasPrefix(p, r) || p == strings.TrimSuffix(r, "/") {
			return true
		}
	}
	return false
}

func assetCache(name string) string {
	if hashed.MatchString(name) {
		return "public, max-age=31536000, immutable"
	}
	return "no-cache"
}

func serve(w http.ResponseWriter, r *http.Request, body []byte, name ...string) {
	if len(name) > 0 && w.Header().Get("Content-Type") == "" {
		w.Header().Set("Content-Type", contentType(name[0]))
	}
	w.Header().Set("Content-Length", fmt.Sprint(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodGet {
		_, _ = bytes.NewReader(body).WriteTo(w)
	}
}

func contentType(name string) string {
	switch strings.ToLower(path.Ext(name)) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js", ".mjs":
		return "text/javascript"
	case ".css":
		return "text/css; charset=utf-8"
	case ".json", ".map":
		return "application/json"
	case ".svg":
		return "image/svg+xml"
	case ".png":
		return "image/png"
	case ".woff2":
		return "font/woff2"
	case ".woff":
		return "font/woff"
	case ".ico":
		return "image/x-icon"
	}
	return "application/octet-stream"
}
