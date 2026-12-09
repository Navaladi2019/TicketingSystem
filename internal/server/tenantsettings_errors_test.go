package server

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings"
)

// TICK-896: the caller's own tenant row missing is a server fault (500
// internal_error), never a 404 a client could read as "no such tenant";
// forbidden stays 403, and an unknown error passes through unchanged.
func TestTenantSettingsErrorMapping(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		err  error
		code problem.Code
	}{
		{authz.ErrForbidden, problem.Forbidden},
		{tenantsettings.ErrNotFound, problem.InternalError},
		{errIfMatchRequired, problem.IfMatchRequired},
		// The CHECK backstop maps to the same 422 as the Go policy.
		{tenantsettings.ErrDisplayNameCheck, problem.InvalidDisplayName},
	} {
		var pe *problemError
		if got := tenantSettingsError(tc.err); !errors.As(got, &pe) || pe.code != tc.code || !errors.Is(got, tc.err) {
			t.Errorf("tenantSettingsError(%v) = %v, want the %s problem", tc.err, got, tc.code)
		}
	}
	other := errors.New("boom")
	var pe *problemError
	if got := tenantSettingsError(other); !errors.Is(got, other) || errors.As(got, &pe) {
		t.Errorf("tenantSettingsError(unknown) = %v, want it unchanged", got)
	}
}

// The CHECK backstop's 422 names /display_name and holds nothing of the value.
func TestTenantSettingsErrorCheckBackstopNeverEchoes(t *testing.T) {
	t.Parallel()
	var pe *problemError
	got := tenantSettingsError(tenantsettings.ErrDisplayNameCheck)
	if !errors.As(got, &pe) || len(pe.fields) != 1 || pe.fields[0].Pointer != "/display_name" {
		t.Fatalf("got %v", got)
	}
}

func TestParseDisplayName(t *testing.T) {
	t.Parallel()
	str := func(v string) *string { return &v }
	for _, tc := range []struct {
		body    string
		want    *string
		wantErr bool
	}{
		{`{"display_name":"Acme"}`, str("Acme"), false},
		{`{"display_name":"  Acme  "}`, str("Acme"), false},
		{`{"display_name":null}`, nil, false},
		{`{"display_name":"Acme","other":1}`, str("Acme"), false},
		{`{}`, nil, true},
		{`{"other":"x"}`, nil, true},
		{`{"display_name":""}`, nil, true},
		{`{"display_name":"   "}`, nil, true},
		{`{"display_name":5}`, nil, true},
		{`{"display_name":false}`, nil, true},
		{`{"display_name":["a"]}`, nil, true},
		{`{"display_name":"a@b"}`, nil, true},
		{``, nil, true},
	} {
		got, perr := parseDisplayName(json.RawMessage(tc.body))
		if tc.wantErr {
			if perr == nil || perr.code != problem.InvalidDisplayName {
				t.Errorf("%s: err = %v, want invalid_display_name", tc.body, perr)
			}
			continue
		}
		if perr != nil || (got == nil) != (tc.want == nil) || (got != nil && *got != *tc.want) {
			t.Errorf("%s: = %v, %v; want %v", tc.body, got, perr, tc.want)
		}
	}
}
