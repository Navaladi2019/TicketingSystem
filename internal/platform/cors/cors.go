// Package cors is the CORS middleware of ADR-007 D3. It is the outermost
// middleware of /api/v1, so a browser can read every status, 401, 403 and 429
// included: a response without the headers reaches a script as an opaque
// network error. The Allow-Origin it echoes is not an access decision. The
// origin allow-list of an embedding client is checked after authentication
// (403 origin_not_allowed), never here, because a preflight carries no token
// and must not touch the database.
package cors

import "net/http"

const (
	allowMethods  = "GET, POST, PUT, PATCH, DELETE"
	allowHeaders  = "Authorization, Content-Type, Idempotency-Key, If-Match, Nava-SDK"
	exposeHeaders = "ETag, Location, Retry-After"
	maxAge        = "7200"
)

// Handler wraps next. A request without an Origin header passes through
// untouched. With one, every response echoes it, carries Vary: Origin and the
// exposed headers, and a preflight (OPTIONS with Access-Control-Request-Method)
// is answered 204 here without calling next. Allow-Credentials is never set.
func Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin == "" {
			next.ServeHTTP(w, r)
			return
		}
		h := w.Header()
		h.Set("Access-Control-Allow-Origin", origin)
		h.Add("Vary", "Origin")
		h.Set("Access-Control-Expose-Headers", exposeHeaders)
		if r.Method == http.MethodOptions && r.Header.Get("Access-Control-Request-Method") != "" {
			h.Set("Access-Control-Allow-Methods", allowMethods)
			h.Set("Access-Control-Allow-Headers", allowHeaders)
			h.Set("Access-Control-Max-Age", maxAge)
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
