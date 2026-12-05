// Package embedbundle serves the <nava-records> widget's CDN build from
// nava-core (ADR-007 D7, plan D-8-8, TICK-837): GET /embed/v1/nava-records.<version>.js
// and GET /embed/v1/manifest.json with each version's sha384 SRI hash. It is a
// public static file: no authentication, no tenant, CORS "*" without credentials.
package embedbundle

import (
	"crypto/sha512"
	"embed"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"regexp"
	"sort"
	"strings"
)

// Prefix is the URL path the bundle is served under.
const Prefix = "/embed/v1/"

//go:embed all:assets
var assets embed.FS

// Embedded is the CDN build copied into assets/ at build time (task widget:embed).
// It holds no bundle until that step has run, and then serves an empty manifest.
func Embedded() fs.FS {
	sub, err := fs.Sub(assets, "assets")
	if err != nil { // the directory is embedded above; unreachable
		panic(err)
	}
	return sub
}

var fileName = regexp.MustCompile(`^nava-records\.([0-9A-Za-z][0-9A-Za-z.+_-]*)\.js$`)

// Version is one manifest entry.
type Version struct {
	Version   string `json:"version"`
	File      string `json:"file"`
	Integrity string `json:"integrity"`
}

type bundle struct {
	body []byte
}

// Handler serves every nava-records.<version>.js at the root of fsys. The
// hashes are computed once, from the bytes the handler serves.
func Handler(fsys fs.FS) (http.Handler, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("embedbundle: read bundle dir: %w", err)
	}
	files := map[string]bundle{}
	versions := []Version{}
	for _, e := range entries {
		m := fileName.FindStringSubmatch(e.Name())
		if e.IsDir() || m == nil {
			continue
		}
		body, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, fmt.Errorf("embedbundle: read %s: %w", e.Name(), err)
		}
		sum := sha512.Sum384(body)
		files[e.Name()] = bundle{body: body}
		versions = append(versions, Version{Version: m[1], File: e.Name(), Integrity: "sha384-" + base64.StdEncoding.EncodeToString(sum[:])})
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i].Version < versions[j].Version })
	manifest, err := json.Marshal(struct {
		Versions []Version `json:"versions"`
	}{versions})
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(r.URL.Path, Prefix)
		var body []byte
		header := w.Header()
		switch {
		case !ok:
			http.NotFound(w, r)
			return
		case name == "manifest.json":
			body = manifest
			header.Set("Content-Type", "application/json")
			header.Set("Cache-Control", "public, max-age=300")
		default:
			b, found := files[name] // exact names only: "..", "%2e%2e" and subpaths never match
			if !found {
				http.NotFound(w, r)
				return
			}
			body = b.body
			header.Set("Content-Type", "text/javascript")
			header.Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		header.Set("Cross-Origin-Resource-Policy", "cross-origin")
		header.Set("Access-Control-Allow-Origin", "*")
		header.Set("X-Content-Type-Options", "nosniff")
		switch r.Method {
		case http.MethodGet, http.MethodHead:
		case http.MethodOptions:
			header.Set("Access-Control-Allow-Methods", "GET, HEAD, OPTIONS")
			w.WriteHeader(http.StatusNoContent)
			return
		default:
			header.Set("Allow", "GET, HEAD, OPTIONS")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		header.Set("Content-Length", fmt.Sprint(len(body)))
		w.WriteHeader(http.StatusOK)
		if r.Method == http.MethodGet {
			_, _ = w.Write(body)
		}
	}), nil
}
