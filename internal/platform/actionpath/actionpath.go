// Package actionpath maps the contract's `{name}:verb` paths (ADR-012-A1) to
// the http.ServeMux patterns that serve them. It is a package of its own so
// that the mux (apihttp) and the middleware that looks routes up by
// http.Request.Pattern (idempotency) can't disagree.
package actionpath

import "strings"

// Split splits a pattern that ends in `/{name}:verb`. mux is the pattern that
// every verb of the path shares, ending in `/{nameAction}`. For any other
// pattern ok is false and mux is the pattern itself.
func Split(pattern string) (mux, name, verb string, ok bool) {
	i := strings.LastIndex(pattern, "/{")
	if i < 0 {
		return pattern, "", "", false
	}
	name, verb, ok = strings.Cut(pattern[i+len("/{"):], "}:")
	if !ok || strings.Contains(verb, "/") {
		return pattern, "", "", false
	}
	return pattern[:i] + "/{" + name + "Action}", name, verb, true
}
