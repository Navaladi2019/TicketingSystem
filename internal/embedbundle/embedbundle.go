// Package embedbundle serves the widget's CDN builds from nava-core (ADR-007 D7,
// plan D-8-8, TICK-837): GET /embed/v1/nava-records.<version>.js and GET
// /embed/v1/manifest.json with each version's sha384 SRI hash, and next to it the v2
// single-file module at /embed/v2/nava-widget.<version>.js with /embed/v2/manifest.json
// (ADR-007-A2 A2-10; v1 stays served for one major version). Both are public static
// files: no authentication, no tenant, CORS "*" without credentials.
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

// Prefix is the URL path the v1 bundle is served under; PrefixV2 is the v2 module's.
const (
	Prefix   = "/embed/v1/"
	PrefixV2 = "/embed/v2/"
)

// Route is the fixed access-log route for an owned path: one label per major version, so v1 usage stays visible and cardinality stays fixed.
func Route(path string) string {
	if strings.HasPrefix(path, PrefixV2) {
		return PrefixV2
	}
	return Prefix
}

// Owns reports whether path belongs to the embed bundle (either major version).
func Owns(path string) bool {
	return strings.HasPrefix(path, Prefix) || strings.HasPrefix(path, PrefixV2)
}

//go:embed all:assets
var assets embed.FS

// Embedded is the CDN build copied into assets/ at build time (task widget:embed).
// It holds no bundle until that step has run, and then serves an empty manifest.
func Embedded() fs.FS {
	sub, _ := fs.Sub(assets, "assets") // only fails on an invalid name; this one is a constant
	return sub
}

var (
	fileName   = regexp.MustCompile(`^nava-records\.([0-9A-Za-z][0-9A-Za-z.+_-]*)\.js$`)
	fileNameV2 = regexp.MustCompile(`^nava-widget\.([0-9A-Za-z][0-9A-Za-z.+_-]*)\.js$`)
)

// Version is one manifest entry.
type Version struct {
	Version   string `json:"version"`
	File      string `json:"file"`
	Integrity string `json:"integrity"`
}

type bundle struct {
	body []byte
}

// set is one major version's files and manifest.
type set struct {
	files    map[string]bundle
	manifest []byte
}

func load(fsys fs.FS, entries []fs.DirEntry, name *regexp.Regexp) (set, error) {
	files := map[string]bundle{}
	versions := []Version{}
	for _, e := range entries {
		m := name.FindStringSubmatch(e.Name())
		if e.IsDir() || m == nil {
			continue
		}
		body, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return set{}, fmt.Errorf("embedbundle: read %s: %w", e.Name(), err)
		}
		sum := sha512.Sum384(body)
		files[e.Name()] = bundle{body: body}
		versions = append(versions, Version{Version: m[1], File: e.Name(), Integrity: "sha384-" + base64.StdEncoding.EncodeToString(sum[:])})
	}
	sort.Slice(versions, func(i, j int) bool { return versions[i].Version < versions[j].Version })
	// Marshalling a slice of plain strings cannot fail.
	manifest, _ := json.Marshal(struct {
		Versions []Version `json:"versions"`
	}{versions})
	return set{files: files, manifest: manifest}, nil
}

// Handler serves every nava-records.<version>.js at the root of fsys under /embed/v1/
// and every nava-widget.<version>.js under /embed/v2/. The hashes are computed once,
// from the bytes the handler serves.
func Handler(fsys fs.FS) (http.Handler, error) {
	entries, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, fmt.Errorf("embedbundle: read bundle dir: %w", err)
	}
	v1, err := load(fsys, entries, fileName)
	if err != nil {
		return nil, err
	}
	v2, err := load(fsys, entries, fileNameV2)
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cur := v1
		name, ok := strings.CutPrefix(r.URL.Path, Prefix)
		if !ok {
			cur = v2
			name, ok = strings.CutPrefix(r.URL.Path, PrefixV2)
		}
		var body []byte
		header := w.Header()
		switch {
		case !ok:
			http.NotFound(w, r)
			return
		case name == "manifest.json":
			body = cur.manifest
			header.Set("Content-Type", "application/json")
			header.Set("Cache-Control", "public, max-age=300")
		default:
			b, found := cur.files[name] // exact names only: "..", "%2e%2e" and subpaths never match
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
