package authz_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// extTx is a transaction of tenant: it answers tenancy.TenantOf, the
// external_access_settings read (doc, or no row when doc is empty, or
// settingsErr), and the ReadMasks query with one type "ticket" of
// definition defID and no stored masks.
type extTx struct {
	pgx.Tx
	tenant      uuid.UUID
	doc         string
	settingsErr error
	defID       uuid.UUID
}

func (x extTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	if !strings.Contains(sql, "external_access_settings") {
		return rowFunc(func(dest ...any) error { *dest[0].(*string) = x.tenant.String(); return nil })
	}
	return rowFunc(func(dest ...any) error {
		switch {
		case x.settingsErr != nil:
			return x.settingsErr
		case x.doc == "":
			return pgx.ErrNoRows
		}
		*dest[0].(*[]byte) = []byte(x.doc)
		return nil
	})
}

func (x extTx) Query(context.Context, string, ...any) (pgx.Rows, error) {
	return &maskRow{defID: x.defID}, nil
}

// maskRow is one currentMasksSQL row: (definition id, "ticket", 1, []).
type maskRow struct {
	defID uuid.UUID
	read  bool
}

func (*maskRow) Close()                                       {}
func (*maskRow) Err() error                                   { return nil }
func (*maskRow) CommandTag() pgconn.CommandTag                { return pgconn.CommandTag{} }
func (*maskRow) FieldDescriptions() []pgconn.FieldDescription { return nil }
func (*maskRow) Values() ([]any, error)                       { return nil, nil }
func (*maskRow) RawValues() [][]byte                          { return nil }
func (*maskRow) Conn() *pgx.Conn                              { return nil }
func (*maskRow) TypeMap() *pgtype.Map                         { return nil }
func (r *maskRow) Next() bool {
	first := !r.read
	r.read = true
	return first
}

func (r *maskRow) Scan(dest ...any) error {
	*dest[0].(*uuid.UUID) = r.defID
	*dest[1].(*string) = "ticket"
	*dest[2].(*int) = 1
	*dest[3].(*[]byte) = []byte(`[]`)
	return nil
}

const ticketOpen = `{"enabled": true, "types": {"ticket": {"read": ["title", "state", "category", "model"], "write": ["title"]}}}`

// The audit timeline's masks for an outside user (ReadMasks, the audit
// routes' source): every property of a listed type that is not on its read
// list is hidden, assignee and group though listed; a type not exposed hides
// every property and its category; a staff caller's masks are unchanged.
func TestExternalReadMasksHideEveryUnlistedProperty(t *testing.T) {
	t.Parallel()
	tenant, defID := uuid.New(), uuid.New()
	x := identity.Principal{TenantID: tenant, PrincipalID: uuid.New(), Kind: identity.PrincipalKindExternal}
	a := authz.ACL{Policies: fakePolicies{}, Definitions: fakeDefs{def: peopleDef(t)}}

	listed := ticketOpen
	listed = strings.Replace(listed, `"model"]`, `"model", "assignee", "group"]`, 1)
	rm, err := a.ReadMasks(t.Context(), extTx{tenant: tenant, doc: listed, defID: defID}, x)
	if err != nil {
		t.Fatal(err)
	}
	if got := rm[defID].Fields; !slices.Equal(got, []string{"assignee", "cost", "group", "requester"}) {
		t.Errorf("listed type hides %v, want assignee, cost, group, requester", got)
	}
	if rm[defID].Category != nil {
		t.Errorf("category %v hidden though the selector is listed", rm[defID].Category)
	}

	for name, doc := range map[string]string{"access off": strings.Replace(ticketOpen, "true", "false", 1), "no row": ""} {
		rm, err := a.ReadMasks(t.Context(), extTx{tenant: tenant, doc: doc, defID: defID}, x)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := rm[defID].Fields; !slices.Equal(got, []string{"assignee", "category", "cost", "group", "model", "requester", "state", "title"}) {
			t.Errorf("%s: hides %v, want every property", name, got)
		}
		if !slices.Equal(rm[defID].Category, []string{"category", "model"}) {
			t.Errorf("%s: category %v, want the selector and its fields", name, rm[defID].Category)
		}
	}

	staff := identity.Principal{TenantID: tenant, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	if rm, err := a.ReadMasks(t.Context(), extTx{tenant: tenant, doc: ticketOpen, defID: defID}, staff); err != nil || len(rm[defID].Fields) != 0 {
		t.Errorf("staff masks = %+v, %v, want none", rm[defID], err)
	}
}

// An outside user's masks fail closed: a settings or definition read that
// fails, or a type with no definition, is an error, never "no masks".
func TestExternalReadMasksFailClosed(t *testing.T) {
	t.Parallel()
	tenant := uuid.New()
	x := identity.Principal{TenantID: tenant, PrincipalID: uuid.New(), Kind: identity.PrincipalKindExternal}
	boom := errors.New("injected fault")
	for name, c := range map[string]struct {
		a  authz.ACL
		tx extTx
	}{
		"settings":       {authz.ACL{Policies: fakePolicies{}, Definitions: fakeDefs{def: peopleDef(t)}}, extTx{tenant: tenant, settingsErr: boom}},
		"no definitions": {authz.ACL{Policies: fakePolicies{}}, extTx{tenant: tenant, doc: ticketOpen}},
		"definition":     {authz.ACL{Policies: fakePolicies{}, Definitions: fakeDefs{err: boom}}, extTx{tenant: tenant, doc: ticketOpen}},
		"no definition":  {authz.ACL{Policies: fakePolicies{}, Definitions: fakeDefs{}}, extTx{tenant: tenant, doc: ticketOpen}},
	} {
		if rm, err := c.a.ReadMasks(t.Context(), c.tx, x); err == nil {
			t.Errorf("%s: masks %v and no error", name, rm)
		}
	}
}

// A record of a type the tenant does not expose reads, for an outside user,
// like a record that does not exist (CanRead: ErrNotVisible) and cannot be
// written or moved (ErrForbidden); a failed settings or definition read is an
// error, never access.
func TestExternalHiddenTypeIsNotVisible(t *testing.T) {
	t.Parallel()
	tenant := uuid.New()
	x := identity.Principal{TenantID: tenant, PrincipalID: uuid.New(), Kind: identity.PrincipalKindExternal, ExternalMethod: "email"}
	row := authz.Row{ID: uuid.New(), State: "open", RequesterID: &x.PrincipalID}
	own := pol(rw("outside", authz.Subject{Users: []uuid.UUID{x.PrincipalID}}))
	a := authz.ACL{Policies: fakePolicies{pol: own}, Definitions: fakeDefs{def: peopleDef(t)}}
	hidden := extTx{tenant: tenant, doc: strings.Replace(ticketOpen, `"ticket"`, `"change"`, 1)}

	if err := a.CanRead(t.Context(), hidden, x, "ticket", row); !errors.Is(err, authz.ErrNotVisible) {
		t.Errorf("CanRead of a hidden type = %v, want ErrNotVisible", err)
	}
	if err := a.CanWrite(t.Context(), hidden, x, "ticket", &row, &row, []string{"title"}); !errors.Is(err, authz.ErrForbidden) {
		t.Errorf("CanWrite of a hidden type = %v, want ErrForbidden", err)
	}
	if err := a.CanTransition(t.Context(), hidden, x, "ticket", row, "closed"); !errors.Is(err, authz.ErrForbidden) {
		t.Errorf("CanTransition of a hidden type = %v, want ErrForbidden", err)
	}
	if err := a.CanRead(t.Context(), extTx{tenant: tenant, doc: ticketOpen}, x, "ticket", row); err != nil {
		t.Errorf("CanRead of an exposed own ticket = %v, want nil", err)
	}

	boom := errors.New("injected fault")
	for name, c := range map[string]struct {
		a  authz.ACL
		tx extTx
	}{
		"settings":       {a, extTx{tenant: tenant, settingsErr: boom}},
		"no definitions": {authz.ACL{Policies: fakePolicies{pol: own}}, extTx{tenant: tenant, doc: ticketOpen}},
		"definition":     {authz.ACL{Policies: fakePolicies{pol: own}, Definitions: fakeDefs{err: boom}}, extTx{tenant: tenant, doc: ticketOpen}},
		"no definition":  {authz.ACL{Policies: fakePolicies{pol: own}, Definitions: fakeDefs{}}, extTx{tenant: tenant, doc: ticketOpen}},
	} {
		err := c.a.CanRead(t.Context(), c.tx, x, "ticket", row)
		if err == nil || errors.Is(err, authz.ErrNotVisible) {
			t.Errorf("%s: CanRead = %v, want an error", name, err)
		}
	}
}

// methodTx answers PrincipalOf's read of an outside user, then fails the read
// of its sign-in method with err.
type methodTx struct {
	pgx.Tx
	tenant uuid.UUID
	err    error
}

func (x methodTx) QueryRow(_ context.Context, sql string, _ ...any) pgx.Row {
	return rowFunc(func(dest ...any) error {
		switch {
		case strings.Contains(sql, "current_setting"):
			*dest[0].(*string) = x.tenant.String()
		case strings.Contains(sql, "external_identity"):
			return x.err
		default:
			for _, d := range dest {
				if kind, ok := d.(*string); ok {
					*kind = identity.PrincipalKindExternal
				}
			}
		}
		return nil
	})
}

// A sign-in method that cannot be read is an error, never a person with a
// floor picked by guess (ADR-017-E4 E4-1).
func TestPrincipalOfFailsWhenTheMethodCannotBeRead(t *testing.T) {
	t.Parallel()
	boom := errors.New("injected fault")
	p, found, err := authz.PrincipalOf(t.Context(), methodTx{tenant: uuid.New(), err: boom}, uuid.New())
	if !errors.Is(err, boom) || found || p.PrincipalID != uuid.Nil {
		t.Errorf("PrincipalOf = %+v, found %t, %v; want no one and the read's error", p, found, err)
	}
}
