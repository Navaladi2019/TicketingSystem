package model

import "errors"

// ErrorCode classifies a failed call.
type ErrorCode string

// The error codes.
const (
	CodeTimeout     ErrorCode = "timeout"
	CodeRateLimited ErrorCode = "rate_limited"
	CodeAuth        ErrorCode = "auth"
	CodeBadRequest  ErrorCode = "bad_request"
	CodeSchema      ErrorCode = "schema"
	CodeTooLarge    ErrorCode = "too_large"
	CodeUpstream    ErrorCode = "upstream"
)

// ErrEndpointRefused marks a bad_request error whose endpoint the egress
// policy refused, or that answered with a redirect.
var ErrEndpointRefused = errors.New("model endpoint refused")

// ProviderError is the only error a Provider returns.
type ProviderError struct {
	Code  ErrorCode
	cause error
}

// NewError returns a ProviderError.
func NewError(code ErrorCode, _ error) *ProviderError { return &ProviderError{Code: code} }

func (e *ProviderError) Error() string { return "" }

// Retryable reports whether another attempt may succeed.
func (e *ProviderError) Retryable() bool { return false }
