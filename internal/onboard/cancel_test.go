package onboard

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
)

// TICK-1525 (S75 P18-04; ADR-018 D4): the order of the cancel's checks and
// steps, and what each failure answers. The store's SQL is tested in
// internal/db/dbtest and the whole route in internal/server.

// cancelFake is the store and the Keycloak side of a cancel; it records the
// calls in order, and errs fails the call of that name.
type cancelFake struct {
	calls   []string
	target  AbandonTarget
	errs    map[string]error
	removal []keycloak.TenantRemoval
	marked  AbandonRequest
	freedBy identity.Operator
	held    bool
}

func (f *cancelFake) call(name string) error {
	if name != "lock" && !f.held {
		return fmt.Errorf("%s without the lock", name)
	}
	f.calls = append(f.calls, name)
	return f.errs[name]
}

func (f *cancelFake) Held(context.Context) error { return nil }
func (f *cancelFake) Release()                   { f.held = false; f.calls = append(f.calls, "release") }

func (f *cancelFake) TryLock(context.Context, uuid.UUID) (TenantLock, error) {
	if err := f.call("lock"); err != nil {
		return nil, err
	}
	f.held = true
	return f, nil
}

func (f *cancelFake) AbandonTarget(context.Context, uuid.UUID) (AbandonTarget, error) {
	return f.target, f.call("read")
}

func (f *cancelFake) CheckTenantRemoval(_ context.Context, r keycloak.TenantRemoval) error {
	f.removal = append(f.removal, r)
	return f.call("check")
}

func (f *cancelFake) MarkAbandoned(_ context.Context, r AbandonRequest) (int64, error) {
	f.marked = r
	return 2, f.call("mark")
}

func (f *cancelFake) RemoveTenant(_ context.Context, r keycloak.TenantRemoval) (keycloak.RemovalReport, error) {
	f.removal = append(f.removal, r)
	return keycloak.RemovalReport{AccountsDeleted: 3, AccountsLeft: 1}, f.call("remove")
}

func (f *cancelFake) ReleaseDomains(_ context.Context, _ uuid.UUID, op identity.Operator) ([]string, error) {
	f.freedBy = op
	return f.target.Domains, f.call("free")
}

func newCancelFake(state string) *cancelFake {
	return &cancelFake{
		target: AbandonTarget{State: state, CreatedAt: time.Unix(1700000000, 0), Domains: []string{"one.test", "two.test"}},
		errs:   map[string]error{},
	}
}

func cancelRequest() AbandonRequest {
	return AbandonRequest{
		TenantID: uuid.New(), Operator: identity.Operator{PrincipalID: "op-1"},
		ConfirmDomain: "ONE.test", ReasonCode: "wrong_details", Reference: "TICK-1",
	}
}

func abandoner(t *testing.T, f *cancelFake, w io.Writer) *Abandoner {
	t.Helper()
	a, err := NewAbandoner(f, f, slog.New(slog.NewTextHandler(w, nil)))
	if err != nil {
		t.Fatal(err)
	}
	return a
}

const (
	fullCancel   = "lock read check mark remove free release"
	repeatCancel = "lock read mark remove free release"
)

// A provisioning tenant goes through every step in order; an abandoned one
// skips step 0 and its typed domain is not compared. Both Keycloak calls get
// every domain the tenant still owns and its creation time.
func TestAbandonRunsTheStepsInOrder(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ state, typed, want string }{
		{"provisioning", "ONE.test", fullCancel},
		{"provisioning", "two.test", fullCancel},
		{"abandoned", "anything", repeatCancel},
	} {
		f := newCancelFake(c.state)
		var logs strings.Builder
		r := cancelRequest()
		r.ConfirmDomain = c.typed
		v, err := abandoner(t, f, &logs).Abandon(t.Context(), r)
		if err != nil || v != 2 {
			t.Fatalf("%s: %d, %v", c.state, v, err)
		}
		if got := strings.Join(f.calls, " "); got != c.want {
			t.Errorf("%s: calls %q, want %q", c.state, got, c.want)
		}
		for i, rm := range f.removal {
			if rm.TenantID != r.TenantID || !rm.CreatedAt.Equal(f.target.CreatedAt) || !slices.Equal(rm.Domains, f.target.Domains) {
				t.Errorf("%s: keycloak call %d got %+v", c.state, i, rm)
			}
		}
		if f.marked != r || f.freedBy != r.Operator {
			t.Errorf("%s: marked %+v, freed by %+v", c.state, f.marked, f.freedBy)
		}
		for _, want := range []string{"tenant_id=" + r.TenantID.String(), "accounts_deleted=3", "accounts_left=1", "operator=op-1", "reason_code=wrong_details"} {
			if !strings.Contains(logs.String(), want) {
				t.Errorf("%s: the log lacks %s: %s", c.state, want, logs.String())
			}
		}
		for _, leak := range []string{"one.test", "two.test", "TICK-1"} {
			if strings.Contains(logs.String(), leak) {
				t.Errorf("%s: the log carries %q", c.state, leak)
			}
		}
	}
}

// Each refusal and failure: its error, and the last step that ran. The lock
// is always given back.
func TestAbandonStopsWhereItFails(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	conflict := fmt.Errorf("x: %w", keycloak.ErrRemovalConflict)
	for _, c := range []struct {
		name, state, typed, failAt string
		fail, want                 error
		calls                      string
	}{
		{"no slot", "provisioning", "one.test", "lock", ErrNoSlot, ErrNoSlot, "lock"},
		{"lock busy", "provisioning", "one.test", "lock", ErrLockBusy, ErrLockBusy, "lock"},
		{"unknown tenant", "", "one.test", "read", ErrUnknownTenant, ErrUnknownTenant, "lock read release"},
		{"active", "active", "one.test", "", nil, ErrNotAbandonable, "lock read release"},
		{"suspended", "suspended", "one.test", "", nil, ErrNotAbandonable, "lock read release"},
		{"wrong domain", "provisioning", "three.test", "", nil, ErrInvalid, "lock read release"},
		{"step 0 conflict", "provisioning", "one.test", "check", conflict, ErrAbandonConflict, "lock read check release"},
		{"step 0 keycloak down", "provisioning", "one.test", "check", boom, ErrAbandonCheck, "lock read check release"},
		{"step 1 lost the race", "provisioning", "one.test", "mark", ErrNotAbandonable, ErrNotAbandonable, "lock read check mark release"},
		{"step 1 commit failed", "provisioning", "one.test", "mark", boom, boom, "lock read check mark release"},
		{"step 2 conflict", "provisioning", "one.test", "remove", conflict, ErrAbandonConflict, "lock read check mark remove release"},
		{"step 2 keycloak down", "abandoned", "x", "remove", boom, ErrAbandonIncomplete, "lock read mark remove release"},
		{"step 3 failed", "provisioning", "one.test", "free", boom, ErrAbandonIncomplete, fullCancel},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := newCancelFake(c.state)
			if c.failAt != "" {
				f.errs[c.failAt] = c.fail
			}
			r := cancelRequest()
			r.ConfirmDomain = c.typed
			_, err := abandoner(t, f, io.Discard).Abandon(t.Context(), r)
			if !errors.Is(err, c.want) {
				t.Errorf("err = %v, want %v", err, c.want)
			}
			// Only one of the answers the caller maps.
			for _, other := range []error{ErrNoSlot, ErrLockBusy, ErrUnknownTenant, ErrNotAbandonable, ErrAbandonCheck, ErrAbandonConflict, ErrAbandonIncomplete, ErrInvalid} {
				if !errors.Is(c.want, other) && errors.Is(err, other) {
					t.Errorf("err %v is also %v", err, other)
				}
			}
			if got := strings.Join(f.calls, " "); got != c.calls {
				t.Errorf("calls %q, want %q", got, c.calls)
			}
		})
	}
}

// The wrong-domain error names the member and not the value.
func TestAbandonWrongDomainNamesTheMember(t *testing.T) {
	t.Parallel()
	r := cancelRequest()
	r.ConfirmDomain = "three.test"
	_, err := abandoner(t, newCancelFake("provisioning"), io.Discard).Abandon(t.Context(), r)
	var fe *FieldError
	if !errors.As(err, &fe) || fe.Pointer != "/confirm_domain" || strings.Contains(err.Error(), "three") {
		t.Fatalf("err = %v", err)
	}
}

func TestNewAbandonerNeedsItsParts(t *testing.T) {
	t.Parallel()
	f, log := newCancelFake(""), slog.New(slog.DiscardHandler)
	for _, mk := range []func() (*Abandoner, error){
		func() (*Abandoner, error) { return NewAbandoner(nil, f, log) },
		func() (*Abandoner, error) { return NewAbandoner(f, nil, log) },
		func() (*Abandoner, error) { return NewAbandoner(f, f, nil) },
	} {
		if a, err := mk(); err == nil || a != nil {
			t.Errorf("= %v, %v; want an error", a, err)
		}
	}
}
