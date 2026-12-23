package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// transitionAuthz answers CanWrite and CanTransition from fixed errors.
type transitionAuthz struct {
	authz.Authorizer
	writeErr, transitionErr error
	transitionCalls         *int
}

func (a transitionAuthz) CanWrite(context.Context, pgx.Tx, identity.Principal, string, *authz.Row, *authz.Row, []string) error {
	return a.writeErr
}

func (a transitionAuthz) CanTransition(context.Context, pgx.Tx, identity.Principal, string, authz.Row, string) error {
	if a.transitionCalls != nil {
		*a.transitionCalls++
	}
	return a.transitionErr
}

func (transitionAuthz) Policy(context.Context, pgx.Tx, identity.Principal, string) (*authz.Policy, error) {
	return nil, nil //nolint:nilnil // no policy: no masks
}

func (plainAuthz) Policy(context.Context, pgx.Tx, identity.Principal, string) (*authz.Policy, error) {
	return nil, nil //nolint:nilnil // no policy: no masks
}

func (writeSpy) Policy(context.Context, pgx.Tx, identity.Principal, string) (*authz.Policy, error) {
	return nil, nil //nolint:nilnil // no policy: no masks
}

// plainAuthz has no CanTransition: only write can grant (fail closed).
type plainAuthz struct {
	authz.Authorizer
	writeErr error
}

func (a plainAuthz) CanWrite(context.Context, pgx.Tx, identity.Principal, string, *authz.Row, *authz.Row, []string) error {
	return a.writeErr
}

// DecideTransition is the one decision behind GET and POST (ADR-007-A2): the
// published edge first, then write on both rows or a transition rule.
func TestDecideTransition(t *testing.T) {
	d, err := metadata.Template("incident")
	if err != nil {
		t.Fatal(err)
	}
	def, err := metadata.Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	p := identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	row := func(state string) authz.Row { return authz.Row{ID: uuid.New(), State: state} }
	for _, tc := range []struct {
		name      string
		a         authz.Authorizer
		from, to  string
		want      bool
		wantErr   bool
		wantCalls int
	}{
		{"a rule grants a published edge", transitionAuthz{writeErr: authz.ErrForbidden}, "resolved", "in_progress", true, false, 1},
		{"write grants without asking the rule", transitionAuthz{transitionErr: boom}, "resolved", "in_progress", true, false, 0},
		{"neither grants", transitionAuthz{writeErr: authz.ErrForbidden, transitionErr: authz.ErrForbidden}, "resolved", "in_progress", false, false, 1},
		// SEC condition 3: no published edge, no grant, whatever the rules say.
		{"no edge, a rule grants", transitionAuthz{writeErr: authz.ErrForbidden}, "in_progress", "closed", false, false, 0},
		{"no edge, write grants", transitionAuthz{}, "in_progress", "closed", false, false, 0},
		{"a state the model lacks", transitionAuthz{}, "resolved", "ghost", false, false, 0},
		{"staying put", transitionAuthz{}, "resolved", "resolved", false, false, 0},
		{"an empty target", transitionAuthz{}, "resolved", "", false, false, 0},
		{"write cannot decide", transitionAuthz{writeErr: boom}, "resolved", "in_progress", false, true, 0},
		// ADR-010-A7: a write grant that does not list the state is no write.
		{"write does not cover the state, a rule grants", transitionAuthz{writeErr: &authz.ErrFieldNotWritable{Fields: []string{"state"}}}, "resolved", "in_progress", true, false, 1},
		{"write does not cover the state, no rule", transitionAuthz{writeErr: &authz.ErrFieldNotWritable{Fields: []string{"state"}}, transitionErr: authz.ErrForbidden}, "resolved", "in_progress", false, false, 1},
		{"the rule cannot decide", transitionAuthz{writeErr: authz.ErrForbidden, transitionErr: boom}, "resolved", "in_progress", false, true, 1},
		{"an authorizer with no transition check", plainAuthz{writeErr: authz.ErrForbidden}, "resolved", "in_progress", false, false, 0},
		{"such an authorizer still grants by write", plainAuthz{}, "resolved", "in_progress", true, false, 0},
	} {
		calls := 0
		a := tc.a
		if ta, ok := a.(transitionAuthz); ok {
			ta.transitionCalls = &calls
			a = ta
		}
		got, err := pipeline.DecideTransition(context.Background(), nil, a, p, "incident", def, row(tc.from), tc.to)
		if got != tc.want || (err != nil) != tc.wantErr || calls != tc.wantCalls {
			t.Errorf("%s: got %v, %v, %d rule checks; want %v, error %v, %d", tc.name, got, err, calls, tc.want, tc.wantErr, tc.wantCalls)
		}
	}
}

// The after row of the write alternative is the before row with the new state:
// write must hold on both, so a requester with write only while new cannot
// move a new record on by write.
func TestDecideTransitionChecksWriteOnTheRowAfterTheMove(t *testing.T) {
	d, _ := metadata.Template("incident")
	def, err := metadata.Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	var seen []string
	a := writeSpy{seen: &seen}
	before := authz.Row{ID: uuid.New(), State: "new"}
	if ok, err := pipeline.DecideTransition(context.Background(), nil, a, identity.Principal{}, "incident", def, before, "in_progress"); ok || err != nil {
		t.Fatalf("= %v, %v; want a refusal", ok, err)
	}
	if len(seen) != 3 || seen[0] != "new" || seen[1] != "in_progress" || seen[2] != "state" {
		t.Errorf("write was checked on states and fields %v, want [new in_progress state]", seen)
	}
}

// writeSpy refuses a write whose after row is not new, as the default rule
// "requester writes while new" does, and records the
// states and fields it was asked.
type writeSpy struct {
	authz.Authorizer
	seen *[]string
}

func (w writeSpy) CanWrite(_ context.Context, _ pgx.Tx, _ identity.Principal, _ string, before, after *authz.Row, written []string) error {
	*w.seen = append(append(*w.seen, before.State, after.State), written...)
	if before.State == "new" && after.State == "new" {
		return nil
	}
	return authz.ErrForbidden
}

// noReaderAuthz can write but cannot give the policy the mask check needs.
type noReaderAuthz struct{ authz.Authorizer }

func (noReaderAuthz) CanWrite(context.Context, pgx.Tx, identity.Principal, string, *authz.Row, *authz.Row, []string) error {
	return nil
}

// policyErrAuthz can write and fails to read the policy with err.
type policyErrAuthz struct {
	authz.Authorizer
	err error
}

func (policyErrAuthz) CanWrite(context.Context, pgx.Tx, identity.Principal, string, *authz.Row, *authz.Row, []string) error {
	return nil
}

func (a policyErrAuthz) Policy(context.Context, pgx.Tx, identity.Principal, string) (*authz.Policy, error) {
	return nil, a.err
}

// The mask check fails closed: no policy reader and a principal who may not
// see the type refuse; any other failure to read the policy is an error, not a
// grant (SEC review of PR #1215).
func TestDecideTransitionMaskCheckFailsClosed(t *testing.T) {
	d, _ := metadata.Template("incident")
	def, err := metadata.Compile(d)
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("boom")
	row := authz.Row{ID: uuid.New(), State: "resolved"}
	for name, tc := range map[string]struct {
		a       authz.Authorizer
		wantErr bool
	}{
		"no policy reader":   {noReaderAuthz{}, false},
		"not visible":        {policyErrAuthz{err: authz.ErrNotVisible}, false},
		"policy read failed": {policyErrAuthz{err: boom}, true},
	} {
		ok, err := pipeline.DecideTransition(context.Background(), nil, tc.a, identity.Principal{}, "incident", def, row, "in_progress")
		if ok || (err != nil) != tc.wantErr {
			t.Errorf("%s: got %v, %v; want a refusal, error %v", name, ok, err, tc.wantErr)
		}
	}
}
