package apihttp

import (
	"net/http"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// ActionMux is a ServeMux that also serves the contract's `{name}:verb`
// paths (ADR-012-A1: `{id}:approve`), which http.ServeMux cannot register: a
// wildcard must be a whole segment. Every verb of one path shares the mux
// pattern `{nameAction}`, so that is the route an access log names.
type ActionMux struct {
	*http.ServeMux
	reg   *problem.Registry
	verbs map[string]map[string]http.HandlerFunc
}

// NewActionMux returns an ActionMux over mux.
func NewActionMux(mux *http.ServeMux, reg *problem.Registry) *ActionMux {
	return &ActionMux{ServeMux: mux, reg: reg, verbs: map[string]map[string]http.HandlerFunc{}}
}

// HandleFunc registers h for pattern. A pattern ending in `{name}:verb` sets
// the path value name to what precedes the verb. It must be called before the
// mux serves.
func (m *ActionMux) HandleFunc(pattern string, h func(http.ResponseWriter, *http.Request)) {
	i := strings.LastIndex(pattern, "/{")
	if i < 0 {
		m.ServeMux.HandleFunc(pattern, h)
		return
	}
	name, verb, ok := strings.Cut(pattern[i+len("/{"):], "}:")
	if !ok || strings.Contains(verb, "/") {
		m.ServeMux.HandleFunc(pattern, h)
		return
	}
	shared := pattern[:i] + "/{" + name + "Action}"
	if m.verbs[shared] == nil {
		verbs := map[string]http.HandlerFunc{}
		m.verbs[shared] = verbs
		m.ServeMux.HandleFunc(shared, func(w http.ResponseWriter, r *http.Request) {
			segment := r.PathValue(name + "Action")
			colon := strings.LastIndexByte(segment, ':')
			if colon < 0 && m.servesGet(r) {
				// The path exists; it takes this method only with a verb.
				w.Header().Set("Allow", "GET, HEAD")
				m.reg.Write(w, r, problem.MethodNotAllowed)
				return
			}
			if colon < 0 || verbs[segment[colon+1:]] == nil {
				m.reg.Write(w, r, problem.NotFound)
				return
			}
			r.SetPathValue(name, segment[:colon])
			verbs[segment[colon+1:]](w, r)
		})
	}
	m.verbs[shared][verb] = h
}

// servesGet reports whether the mux has a GET route for r's path.
func (m *ActionMux) servesGet(r *http.Request) bool {
	get := r.Clone(r.Context())
	get.Method = http.MethodGet
	_, pattern := m.Handler(get)
	return strings.HasPrefix(pattern, http.MethodGet+" ")
}
