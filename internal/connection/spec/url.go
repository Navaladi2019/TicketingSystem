package spec

import (
	"errors"
	"net/url"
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

// BuildURL returns the URL of one call.
func BuildURL(d Definition, operation string, v Values) (*url.URL, error) {
	return nil, errors.New("not built")
}

// within reports whether got has the scheme, host and port of base, and a path
// that starts with base's segments (A1-4).
func within(base, got *url.URL) bool {
	return false
}
