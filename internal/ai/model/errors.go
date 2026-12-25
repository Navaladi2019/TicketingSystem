package model

import (
	"context"
	"errors"
)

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

// ProviderError is the only error a Provider returns. It never holds text from
// the provider: not in Error, and not in what it unwraps to.
type ProviderError struct {
	Code  ErrorCode
	cause error
}

// NewError returns a ProviderError. Of cause it keeps only which of
// context.Canceled, context.DeadlineExceeded and ErrEndpointRefused it is, if
// any, because the text of any other error may quote the provider.
func NewError(code ErrorCode, cause error) *ProviderError {
	e := &ProviderError{Code: code}
	for _, known := range []error{context.Canceled, context.DeadlineExceeded, ErrEndpointRefused} {
		if errors.Is(cause, known) {
			e.cause = known
			break
		}
	}
	return e
}

func (e *ProviderError) Error() string { return "model provider: " + string(e.Code) }

func (e *ProviderError) Unwrap() error { return e.cause }

// Retryable reports whether another attempt of the same request may succeed.
// It is false for every 4xx, rate_limited included (RFC-030 D6), and for a
// call its caller cancelled.
func (e *ProviderError) Retryable() bool {
	switch e.Code {
	case CodeTimeout:
		return !errors.Is(e.cause, context.Canceled)
	case CodeUpstream:
		return true
	}
	return false
}
