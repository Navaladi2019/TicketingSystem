package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// TICK-1566 review, should-change 1: ErrTenantMismatch is an internal
// invariant breach, logged and answered with the standard 500, no tenant in it.
func TestRestartErrorTenantMismatch(t *testing.T) {
	var logs bytes.Buffer
	h := &handlers{log: slog.New(slog.NewTextHandler(&logs, nil))}
	got := h.restartError(t.Context(), fmt.Errorf("restart: %w", datesweep.ErrTenantMismatch))
	pe, ok := errors.AsType[*problemError](got)
	if !ok || pe.code != problem.InternalError || len(pe.fields) != 0 {
		t.Fatalf("restartError = %v, want an internal_error problem with no fields", got)
	}
	if strings.Contains(pe.Error(), "tenant") || errors.Is(got, datesweep.ErrTenantMismatch) {
		t.Fatalf("the answer carries the cause: %v", pe)
	}
	if !strings.Contains(logs.String(), "invariant breach") || !strings.Contains(logs.String(), "level=ERROR") {
		t.Fatalf("not logged as an invariant breach: %q", logs.String())
	}
}

func TestRestartErrorMapping(t *testing.T) {
	h := &handlers{log: slog.New(slog.DiscardHandler)}
	boom := errors.New("boom")
	for _, tc := range []struct {
		err  error
		code problem.Code
	}{
		{authz.ErrForbidden, problem.Forbidden},
		{datesweep.ErrAlive, problem.DateSweepAlive},
		{datesweep.ErrNoChain, problem.DateSweepAbsent},
	} {
		pe, ok := errors.AsType[*problemError](h.restartError(context.Background(), tc.err))
		if !ok || pe.code != tc.code {
			t.Errorf("%v: got %v, want %s", tc.err, pe, tc.code)
		}
	}
	if got := h.restartError(context.Background(), boom); !errors.Is(got, boom) {
		t.Errorf("an unknown error must pass through, got %v", got)
	}
}

// Ruling C1: isWorkflowTrial reads dry_run as the generated binder does.
func TestIsWorkflowTrial(t *testing.T) {
	for q, want := range map[string]bool{
		"": false, "dry_run=true": true, "dry_run=1": true, "dry_run=T": true, "dry_run=TRUE": true, "dry_run=True": true,
		"dry_run=false": false, "dry_run=0": false, "dry_run=maybe": false, "dry_run=": false, "include_already_due=true": false,
	} {
		r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/x?"+q, nil)
		if got := isWorkflowTrial(r); got != want {
			t.Errorf("%q: %v, want %v", q, got, want)
		}
	}
}
