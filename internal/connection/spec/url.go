package spec

import (
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Errors of BuildURL. Their text never holds a value or a name that the app
// supplied.
var (
	// ErrInvalidParameter: a value was refused, is missing, or has no declared
	// place.
	ErrInvalidParameter = errors.New("invalid_parameter")
	// ErrOperationNotFound: the connection has no such operation.
	ErrOperationNotFound = errors.New("operation_not_found")
	// ErrInvalidDefinition: the definition breaks a rule of Validate that the
	// URL depends on.
	ErrInvalidDefinition = errors.New("invalid_definition")
)

// Values are what an app supplies for one call, by declared name.
type Values struct {
	// Path needs a value for every placeholder of the template.
	Path map[string]string
	// Query names may be left out.
	Query map[string]string
}

// BuildURL returns the URL of one call. A path value fills exactly one segment
// and a query value exactly one declared name; whatever could leave its place
// is ErrInvalidParameter. The finished URL has the scheme, host and port of the
// base URL and a path below its path (A1-4).
func BuildURL(d Definition, operation string, v Values) (*url.URL, error) {
	i := slices.IndexFunc(d.Operations, func(o Operation) bool { return o.Key == operation })
	if i < 0 {
		return nil, ErrOperationNotFound
	}
	op := d.Operations[i]
	base, ok := parseBase(d.BaseURL)
	if !ok {
		return nil, fmt.Errorf("base URL: %w", ErrInvalidDefinition)
	}
	template, ok := parseTemplate(op.Path)
	if !ok {
		return nil, fmt.Errorf("path template: %w", ErrInvalidDefinition)
	}

	segments := pathSegments(base.Path)
	placeholders := 0
	for _, s := range template {
		if !s.placeholder {
			segments = append(segments, s.text)
			continue
		}
		placeholders++
		value, ok := v.Path[s.text]
		if !ok || !validSegment(value) {
			return nil, fmt.Errorf("path value %s: %w", s.text, ErrInvalidParameter)
		}
		segments = append(segments, value)
	}
	if len(v.Path) != placeholders {
		return nil, fmt.Errorf("undeclared path value: %w", ErrInvalidParameter)
	}
	query := url.Values{}
	for name, value := range v.Query {
		if !slices.Contains(op.Query, name) {
			return nil, fmt.Errorf("undeclared query value: %w", ErrInvalidParameter)
		}
		if !utf8.ValidString(value) {
			return nil, fmt.Errorf("query value: %w", ErrInvalidParameter)
		}
		query.Set(name, value)
	}

	built := url.URL{Scheme: base.Scheme, Host: base.Host, RawQuery: query.Encode()}
	for _, s := range segments {
		built.Path += "/" + s
		built.RawPath += "/" + url.PathEscape(s)
	}
	// Compare what a reader of the text sees, not the parts it was made from.
	read, err := url.Parse(built.String())
	if err != nil || !within(base, read) {
		return nil, fmt.Errorf("built URL leaves the base URL: %w", ErrInvalidParameter)
	}
	return read, nil
}

// within reports whether got has the scheme, host and port of base, and a path
// that starts with base's segments and has no segment that could climb out of
// them (A1-4).
func within(base, got *url.URL) bool {
	if got.Scheme != base.Scheme || got.User != nil || got.Opaque != "" ||
		!strings.EqualFold(got.Hostname(), base.Hostname()) || port(got) != port(base) {
		return false
	}
	var segments []string
	for _, s := range pathSegments(got.EscapedPath()) {
		text, err := url.PathUnescape(s)
		if err != nil || !validSegment(text) {
			return false
		}
		segments = append(segments, text)
	}
	prefix := pathSegments(base.Path)
	return len(segments) >= len(prefix) && slices.Equal(segments[:len(prefix)], prefix)
}

func port(u *url.URL) string {
	if p := u.Port(); p != "" {
		return p
	}
	return "443" // base is always https, and within compares schemes first
}

// pathSegments splits a path that is empty or starts with "/". One "/" at the
// end makes no segment.
func pathSegments(path string) []string {
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		return nil
	}
	return strings.Split(strings.TrimPrefix(path, "/"), "/")
}

// parseBase applies D2: https, a host, port 443 or 8443, and an optional path.
// The path may hold only characters that a URL allows unencoded, except ";",
// which would go out as %3B and could mean something else there (E1-3).
func parseBase(raw string) (*url.URL, bool) {
	rest, ok := strings.CutPrefix(raw, "https://")
	if !ok || !only(rest, "-._~!$&'()*+,=:@/[]") {
		return nil, false
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || strings.HasSuffix(u.Host, ":") || !validHost(u.Host, u.Hostname()) {
		return nil, false
	}
	if p := u.Port(); p != "" && p != "443" && p != "8443" {
		return nil, false
	}
	for _, s := range pathSegments(u.Path) {
		if !validSegment(s) {
			return nil, false
		}
	}
	return u, true
}

// validHost accepts a DNS name or an IP address in its usual form. Which
// addresses may be reached is the egress guard's decision, at dial time.
// host is the URL's host with its port and brackets, name without.
func validHost(host, name string) bool {
	addr, err := netip.ParseAddr(name)
	if bracketed := strings.HasPrefix(host, "["); bracketed || err == nil {
		return err == nil && bracketed == addr.Is6()
	}
	if len(name) > 253 {
		return false
	}
	labels := strings.Split(name, ".")
	for _, l := range labels {
		if l == "" || len(l) > 63 || !only(l, "-") || strings.HasPrefix(l, "-") || strings.HasSuffix(l, "-") {
			return false
		}
	}
	// A last label that starts with a digit is no top-level domain. Some
	// resolvers read such names (127.1, 0x7f.0x1) as an IP address.
	last := labels[len(labels)-1]
	return last[0] < '0' || last[0] > '9'
}

// segment is one part of a path template: fixed text or a placeholder's name.
type segment struct {
	text        string
	placeholder bool
}

// parseTemplate applies D3 and D4: the template starts with "/", a placeholder
// is a whole segment and is used once, and fixed segments follow the rules for
// values. The length comes first, because placeholders are compared with each
// other on every call (E1-4).
func parseTemplate(raw string) ([]segment, bool) {
	rest, ok := strings.CutPrefix(raw, "/")
	if !ok || len(raw) > MaxTemplateBytes {
		return nil, false
	}
	var out []segment
	for part := range strings.SplitSeq(rest, "/") {
		s := segment{text: part}
		if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
			s = segment{text: strings.Trim(part, "{}"), placeholder: true}
			if part != "{"+s.text+"}" || !validName(s.text, "_") || slices.Contains(out, s) {
				return nil, false
			}
		} else if !validSegment(part) || strings.ContainsAny(part, "{}?#") {
			return nil, false
		}
		out = append(out, s)
	}
	return out, true
}

// validSegment applies D4 to the text of one path segment, before encoding.
// Some servers drop everything from the first ";" on, so what stands before it
// must be a segment by itself (E1-3).
func validSegment(s string) bool {
	before, _, _ := strings.Cut(s, ";")
	return before != "" && before != "." && before != ".." && !strings.ContainsAny(s, `/\%`) && cleanText(s)
}

// cleanText reports whether s is UTF-8 without control characters and without
// format characters (category Cf), such as zero-width and right-to-left marks:
// with those, an approver would see another text than the one that is sent.
func cleanText(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsFunc(s, func(r rune) bool {
		return unicode.IsControl(r) || unicode.Is(unicode.Cf, r)
	})
}
