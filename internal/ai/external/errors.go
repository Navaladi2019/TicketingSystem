package external

import (
	"context"
	"errors"
)

// Code classifies a failed call, for metrics and for the person reading a
// failed run. No code says whether a message landed at the agent: the run
// reads the task to find out (ADR-012-E2, E2-2).
type Code string

// The error codes.
const (
	CodeCanceled          Code = "canceled"           // the caller stopped the call
	CodeTimeout           Code = "timeout"            // no answer in time
	CodeUnavailable       Code = "unavailable"        // no connection, or a 5xx
	CodeRateLimited       Code = "rate_limited"       // 429
	CodeAuth              Code = "auth"               // the agent refused our credential
	CodeEndpointRefused   Code = "endpoint_refused"   // our egress policy refused the URL, or it redirected
	CodeBadRequest        Code = "bad_request"        // the request was invalid, by our check or the agent's
	CodeTaskNotFound      Code = "task_not_found"     // the agent does not know the task
	CodeUnsupported       Code = "unsupported"        // the agent does not offer the operation, or not in this state
	CodeVersion           Code = "version"            // no A2A version in common
	CodeInvalidCard       Code = "invalid_card"       // the card is unreadable or has no usable interface
	CodeTooLarge          Code = "too_large"          // the answer is over the size limit
	CodeInvalidResponse   Code = "invalid_response"   // the answer breaks the protocol
	CodeLookupUnsupported Code = "lookup_unsupported" // the agent cannot list tasks
)

// ErrLookupUnsupported is what FindByRunKey's error unwraps to when the agent
// cannot list tasks, so that the caller uses its fallback for a retried start.
var ErrLookupUnsupported = errors.New("external agent: task lookup not supported")

// Error is the only error an ExternalAgent returns. It never holds text from
// the agent: not in Error, and not in what it unwraps to.
type Error struct {
	Code  Code
	cause error
}

// NewError returns an Error for code. It takes no cause, because the text of
// one may quote the agent.
func NewError(code Code) *Error {
	e := &Error{Code: code}
	switch code {
	case CodeCanceled:
		e.cause = context.Canceled
	case CodeTimeout:
		e.cause = context.DeadlineExceeded
	case CodeLookupUnsupported:
		e.cause = ErrLookupUnsupported
	}
	return e
}

func (e *Error) Error() string { return "external agent: " + string(e.Code) }

func (e *Error) Unwrap() error { return e.cause }
