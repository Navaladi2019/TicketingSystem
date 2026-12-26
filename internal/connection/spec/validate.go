package spec

// Problem is one refused position. Pointer is an RFC 6901 pointer into the
// Definition's JSON. A Problem never holds the refused text.
type Problem struct {
	Pointer string
	Rule    string
}

// Rules a Problem can name.
const (
	RuleRequired           = "required"
	RuleNotAllowed         = "not_allowed" // a setting that its scheme or mode doesn't use
	RuleBaseURL            = "base_url"
	RuleAuthScheme         = "auth_scheme"
	RuleUsername           = "username"
	RuleTooManyOperations  = "too_many_operations"
	RuleOperationKey       = "operation_key"
	RuleDuplicate          = "duplicate"
	RuleMethod             = "method"
	RulePathTemplate       = "path_template"
	RuleQueryName          = "query_name"
	RuleHeaderName         = "header_name"
	RuleHeaderRefused      = "header_refused"
	RuleHeaderValue        = "header_value"
	RuleRequestType        = "request_type"
	RuleRepeatMode         = "repeat_mode"
	RuleRepeatableMethod   = "repeatable_method"
	RuleDeadlineOutOfRange = "deadline_out_of_range"
)

// Validate returns every problem of the definition, or nil.
func Validate(d Definition) []Problem {
	return nil
}
