package spec

import (
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestBuildURL(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, base, path string
		values           Values
		want             string
	}{
		{"no base path", "https://api.example.com", "/issues", Values{}, "https://api.example.com/issues"},
		{"base with a slash", "https://api.example.com/v1/", "/issues", Values{}, "https://api.example.com/v1/issues"},
		{"port kept", "https://api.example.com:8443/v1", "/a", Values{}, "https://api.example.com:8443/v1/a"},
		{"IPv6", "https://[2606:4700::1111]:8443", "/a", Values{}, "https://[2606:4700::1111]:8443/a"},
		{"value", "https://api.example.com/v1", "/issues/{id}", Values{Path: map[string]string{"id": "NAVA-1"}}, "https://api.example.com/v1/issues/NAVA-1"},
		{
			"reserved characters are encoded", "https://api.example.com/v1", "/issues/{id}",
			Values{Path: map[string]string{"id": "a?b#c;d é"}}, "https://api.example.com/v1/issues/a%3Fb%23c%3Bd%20%C3%A9",
		},
		{
			"a value that looks like a host stays a segment", "https://api.example.com", "/{id}",
			Values{Path: map[string]string{"id": "@attacker.net"}}, "https://api.example.com/@attacker.net",
		},
		{"text before a semicolon stays", "https://api.example.com/v1", "/{id}/x;y", Values{Path: map[string]string{"id": "a;b"}}, "https://api.example.com/v1/a%3Bb/x%3By"},
		{"fixed segment encoded", "https://api.example.com", "/bücher und", Values{}, "https://api.example.com/b%C3%BCcher%20und"},
		{
			"query", "https://api.example.com/v1", "/issues",
			Values{Query: map[string]string{"q": "a/b&c=d#e%\n", "fields": ""}},
			"https://api.example.com/v1/issues?fields=&q=a%2Fb%26c%3Dd%23e%25%0A",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			u, err := BuildURL(oneOperation(tt.base, tt.path), "op", tt.values)
			if err != nil {
				t.Fatal(err)
			}
			if u.String() != tt.want {
				t.Errorf("got  %s\nwant %s", u, tt.want)
			}
		})
	}
}

func oneOperation(base, path string) Definition {
	return Definition{
		BaseURL: base, AuthScheme: AuthNone,
		Operations: []Operation{{Key: "op", Method: "GET", Path: path, Query: []string{"q", "fields"}, RequestType: RequestNone}},
	}
}

func TestBuildURLRefusesValues(t *testing.T) {
	t.Parallel()
	const marker = "s3cret-marker"
	path := func(v string) Values { return Values{Path: map[string]string{"id": v}} }
	tests := map[string]Values{
		"missing":          {},
		"undeclared path":  {Path: map[string]string{"id": "1", marker: "x"}},
		"undeclared query": {Path: map[string]string{"id": "1"}, Query: map[string]string{marker: "x"}},
		"query not UTF-8":  {Path: map[string]string{"id": "1"}, Query: map[string]string{"q": marker + "\xff"}},
	}
	for _, v := range []string{
		"", ".", "..", "../admin", "/", "a/b", `a\b`, `..\admin`, "%2e%2e", "%", "a%2fb",
		"a\nb", "\r\n", "\x00", "\x1f", "\x7f", "\u0085", "\xff", marker + "/",
		"..;", "..;a=b", ".;", ";", ";a=b", // E1-3
		"a\u200bb", "\u202ea", ".\u200b.", // invisible: category Cf
	} {
		tests[fmt.Sprintf("value %q", v)] = path(v)
	}
	for name, v := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			u, err := BuildURL(oneOperation("https://api.example.com/v1", "/issues/{id}"), "op", v)
			if !errors.Is(err, ErrInvalidParameter) || u != nil {
				t.Fatalf("got %v, %v; want ErrInvalidParameter", u, err)
			}
			if strings.Contains(err.Error(), marker) {
				t.Errorf("error repeats the app's text: %v", err)
			}
		})
	}
}

func TestBuildURLUnknownOperation(t *testing.T) {
	t.Parallel()
	u, err := BuildURL(valid(), "nope", Values{})
	if !errors.Is(err, ErrOperationNotFound) || u != nil {
		t.Errorf("got %v, %v; want ErrOperationNotFound", u, err)
	}
}

// A stored definition is not trusted: the row may predate a rule.
func TestBuildURLRefusesBadDefinition(t *testing.T) {
	t.Parallel()
	for _, base := range badBases() {
		if u, err := BuildURL(oneOperation(base, "/x"), "op", Values{}); !errors.Is(err, ErrInvalidDefinition) || u != nil {
			t.Errorf("base %q: got %v, %v; want ErrInvalidDefinition", base, u, err)
		}
	}
	for _, path := range badTemplates() {
		v := Values{Path: map[string]string{"id": "1"}}
		if u, err := BuildURL(oneOperation("https://api.example.com", path), "op", v); !errors.Is(err, ErrInvalidDefinition) || u != nil {
			t.Errorf("template %q: got %v, %v; want ErrInvalidDefinition", path, u, err)
		}
	}
}

func TestWithin(t *testing.T) {
	t.Parallel()
	tests := []struct {
		base, got string
		want      bool
	}{
		{"https://a.example/v1", "https://a.example/v1/x", true},
		{"https://a.example/v1/", "https://a.example/v1/x", true},
		{"https://a.example", "https://a.example/x", true},
		{"https://a.example", "https://a.example:443/x", true},
		{"https://a.example/v1", "https://a.example/v1evil", false},
		{"https://a.example/v1", "https://a.example/v1evil/x", false},
		{"https://a.example/v1", "https://a.example/V1/x", false},
		{"https://a.example/v1", "https://a.example/", false},
		{"https://a.example/v1/b", "https://a.example/v1", false},
		{"https://a.example/v1", "https://a.example/v1/../x", false},
		{"https://a.example/v1", "https://a.example/v1/%2e%2e/x", false},
		{"https://a.example/v1", "https://a.example/v1/x%2f..%2f..", false},
		{"https://a.example/v1", "https://a.example/v1/a%3Bb", true},
		{"https://a.example/v1", "https://a.example/v1/..%3B/x", false},
		{"https://a.example/v1", "https://a.example/v1/..;a=b/x", false},
		{"https://a.example/v1", "https://a.example/v1/%3b/x", false},
		{"https://a.example", "http://a.example/x", false},
		{"https://a.example", "https://a.example.attacker.net/x", false},
		{"https://a.example", "https://a.example:8443/x", false},
		{"https://a.example", "https://a.example@attacker.net/x", false},
		{"https://a.example", "https://user@a.example/x", false},
		{"https://a.example", "https:a.example/x", false},
	}
	for _, tt := range tests {
		base, err := url.Parse(tt.base)
		if err != nil {
			t.Fatal(err)
		}
		got, err := url.Parse(tt.got)
		if err != nil {
			t.Fatal(err)
		}
		if within(base, got) != tt.want {
			t.Errorf("within(%s, %s) = %v, want %v", tt.base, tt.got, !tt.want, tt.want)
		}
	}
}

// FuzzBuildURL checks CI-C3 with plain string operations on the text of the
// URL, so that it shares no parsing with the code under test. The seeds also
// live in testdata/fuzz, next to inputs found later.
func FuzzBuildURL(f *testing.F) {
	f.Fuzz(func(t *testing.T, base, path, pathValue, queryValue string) {
		d := oneOperation(base, path)
		v := Values{Path: map[string]string{}, Query: map[string]string{"q": queryValue}}
		for _, name := range []string{"id", "a", "b"} {
			if strings.Contains(path, "{"+name+"}") {
				v.Path[name] = pathValue
			}
		}
		u, err := BuildURL(d, "op", v)
		if err != nil {
			return
		}
		if p := Validate(d); p != nil {
			t.Fatalf("BuildURL accepts what Validate refuses: %v", p)
		}
		text := u.String()
		wantAuthority, basePath := split(t, base)
		gotAuthority, gotPath := split(t, text)
		if gotAuthority != wantAuthority {
			t.Fatalf("authority of %q is %q, want %q", text, gotAuthority, wantAuthority)
		}
		gotPath, query, _ := strings.Cut(gotPath, "?")
		if strings.ContainsAny(gotPath, `\#`) || strings.ContainsAny(query, `?#&\/`) {
			t.Fatalf("a separator came through: %q", text)
		}
		// The base path may hold these, and they go out encoded.
		prefix := strings.NewReplacer("!", "%21", "'", "%27", "(", "%28", ")", "%29", "*", "%2A", ",", "%2C", "[", "%5B", "]", "%5D").
			Replace(strings.TrimSuffix(basePath, "/"))
		rest, ok := strings.CutPrefix(gotPath, prefix+"/")
		if !ok {
			t.Fatalf("path of %q leaves %q", text, prefix)
		}
		if got, want := strings.Count(rest, "/")+1, strings.Count(path, "/"); got != want {
			t.Fatalf("%q has %d segments after the base, want %d", text, got, want)
		}
		for s := range strings.SplitSeq(strings.ToLower(rest), "/") {
			// Some servers drop a segment's text from ";" on (E1-3).
			before, _, _ := strings.Cut(strings.ReplaceAll(s, "%3b", ";"), ";")
			switch strings.ReplaceAll(before, "%2e", ".") {
			case "", ".", "..":
				t.Fatalf("%q has a dot or empty segment", text)
			}
			if strings.Contains(s, "%2f") || strings.Contains(s, "%5c") {
				t.Fatalf("%q has an encoded separator", text)
			}
		}
		// What net/http makes of the text is what will be called.
		req, err := http.NewRequest(http.MethodGet, text, nil) //nolint:noctx // never sent
		if err != nil {
			t.Fatal(err)
		}
		if req.URL.Scheme != "https" || req.Host != wantAuthority || req.URL.User != nil || req.URL.String() != text {
			t.Fatalf("net/http reads %q as %+v", text, req.URL)
		}
	})
}

func split(t *testing.T, text string) (authority, rest string) {
	t.Helper()
	after, ok := strings.CutPrefix(text, "https://")
	if !ok {
		t.Fatalf("%q is not https", text)
	}
	if i := strings.IndexAny(after, `/\?#`); i >= 0 {
		return after[:i], after[i:]
	}
	return after, ""
}
