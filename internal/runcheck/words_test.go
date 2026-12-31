package runcheck

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
)

// A log line names the kind of an error and never its text, which could quote
// a value.
func TestErrClass(t *testing.T) {
	for want, err := range map[string]error{
		"SQLSTATE 40001":            &pgconn.PgError{Code: "40001", Message: "secret", Detail: "secret"},
		"context canceled":          context.Canceled,
		"context deadline exceeded": context.DeadlineExceeded,
		"error":                     errors.New("secret"),
	} {
		if got := errClass(fmt.Errorf("secret: %w", err)); got != want {
			t.Errorf("%q, want %q", got, want)
		}
	}
}

// The words are what a log line says Temporal answered.
func TestStatusWords(t *testing.T) {
	for s, want := range map[Status]string{
		NoAnswer: "no_answer", Running: "running", Completed: "completed", Failed: "failed",
		TimedOut: "timed_out", Stopped: "stopped", Unknown: "unknown", Status(99): "no_answer",
	} {
		if got := s.String(); got != want {
			t.Errorf("status %d is %q, want %q", int(s), got, want)
		}
	}
}

// A version that cannot be read never turns a failed run into a completed one.
func TestAtEndNeedsAReadableVersion(t *testing.T) {
	step := uuid.New()
	const broken = `{"format": "nava.workflow/v1"`
	body, ids := broken, []byte(fmt.Sprintf(`{"good": %q}`, step))
	if atEnd(&step, &body, ids) {
		t.Error("a body that does not parse is at an end step")
	}
	if atEnd(&step, &body, []byte(`["not a map"]`)) {
		t.Error("step ids that do not parse are at an end step")
	}
	if atEnd(nil, &body, ids) || atEnd(&step, nil, ids) {
		t.Error("a run without a step or a version is at an end step")
	}
}
