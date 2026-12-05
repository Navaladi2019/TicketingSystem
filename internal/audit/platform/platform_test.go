package platform

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// recTx is a pgx.Tx that records Exec. Every other method panics through the
// nil embedded interface, so a test fails loudly if AppendPlatform reaches
// for anything else (app.tenant_id included).
type recTx struct {
	pgx.Tx
	sql  []string
	args [][]any
	err  error
}

func (r *recTx) Exec(_ context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	r.sql = append(r.sql, sql)
	r.args = append(r.args, args)
	return pgconn.NewCommandTag("INSERT 0 1"), r.err
}

func operator(t *testing.T, sub string) Actor {
	t.Helper()
	a, err := OperatorActor(identity.Operator{PrincipalID: sub})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func goodEntry(t *testing.T) PlatformEntry {
	t.Helper()
	return PlatformEntry{
		Actor:       operator(t, "4c1f0f6e-2a8a-4e43-9a3b-0d6f6b8c2f11"),
		Action:      ActionCreate,
		SubjectType: subjects.PlatformEmbeddingClientRegistry,
		SubjectKey:  "host-app",
		Source:      SourceSystem,
		RequestID:   "req-1",
		Detail:      Change{After: RegistryDetail{ClientID: "host-app", DisplayName: "Host", Kind: "spa", State: "active"}},
	}
}

// Every action, source and subject type is stored as its own text, and the
// writer touches the transaction with exactly one INSERT.
func TestAppendPlatformRoundTripsEveryValue(t *testing.T) {
	for _, a := range Actions() {
		for _, s := range Sources() {
			for _, st := range subjects.Platform() {
				e := goodEntry(t)
				e.Action, e.Source, e.SubjectType = a, s, st
				if st == subjects.PlatformTenant {
					e.Detail = Change{After: TenantDetail{State: "active"}}
				}
				tx := &recTx{}
				id, err := AppendPlatform(t.Context(), tx, e)
				if err != nil {
					t.Fatalf("%s/%s/%s: %v", a, s, st, err)
				}
				if len(tx.sql) != 1 || !strings.HasPrefix(tx.sql[0], "INSERT INTO platform_audit_log") {
					t.Fatalf("statements = %q, want one INSERT", tx.sql)
				}
				got := tx.args[0]
				if got[0] != id || id.Version() != 7 {
					t.Errorf("id = %v (returned %v), want a UUIDv7", got[0], id)
				}
				if got[1] != string(a) || got[2] != string(st) || got[3] != "host-app" || got[5] != string(s) {
					t.Errorf("args = %v, want %s %s host-app %s", got, a, st, s)
				}
				if got[4] != "operator:4c1f0f6e-2a8a-4e43-9a3b-0d6f6b8c2f11" {
					t.Errorf("actor = %v", got[4])
				}
				if rid, ok := got[6].(*string); !ok || rid == nil || *rid != "req-1" {
					t.Errorf("request_id = %v", got[6])
				}
			}
		}
	}
}

func TestAppendPlatformKeepsTheCallerID(t *testing.T) {
	e := goodEntry(t)
	e.ID = uuid.New()
	tx := &recTx{}
	if id, err := AppendPlatform(t.Context(), tx, e); err != nil || id != e.ID || tx.args[0][0] != e.ID {
		t.Fatalf("id = %v, %v; arg %v; want %v", id, err, tx.args[0][0], e.ID)
	}
}

func TestAppendPlatformEmptyRequestIDAndDetailAreNull(t *testing.T) {
	e := goodEntry(t)
	e.RequestID, e.Detail = "", Change{}
	tx := &recTx{}
	if _, err := AppendPlatform(t.Context(), tx, e); err != nil {
		t.Fatal(err)
	}
	if rid := tx.args[0][6].(*string); rid != nil {
		t.Errorf("request_id = %q, want NULL", *rid)
	}
	if d := tx.args[0][7].(*string); d != nil {
		t.Errorf("detail = %q, want NULL", *d)
	}
}

// The detail is the RFC 6902 patch from Before to After.
func TestAppendPlatformDetailIsAPatch(t *testing.T) {
	admin := uuid.MustParse("0190f3a0-0000-7000-8000-000000000001")
	for name, c := range map[string]struct {
		subject subjects.PlatformType
		change  Change
		want    string
	}{
		"registry create": {subjects.PlatformEmbeddingClientRegistry, Change{After: RegistryDetail{ClientID: "c", State: "active"}},
			`[{"op":"add","path":"/client_id","value":"c"},{"op":"add","path":"/state","value":"active"}]`},
		"registry state change": {subjects.PlatformEmbeddingClientRegistry,
			Change{Before: RegistryDetail{ClientID: "c", State: "active"}, After: RegistryDetail{ClientID: "c", State: "disabled"}},
			`[{"op":"replace","path":"/state","value":"disabled"}]`},
		"registry delete": {subjects.PlatformEmbeddingClientRegistry, Change{Before: RegistryDetail{ClientID: "c"}},
			`[{"op":"remove","path":"/client_id"}]`},
		"tenant bind": {subjects.PlatformTenant,
			Change{Before: TenantDetail{State: "provisioning"}, After: TenantDetail{State: "provisioning", Issuer: "https://idp.example/realms/nava", AdminGroupID: &admin, EmailDomains: []string{"example.com"}}},
			`[{"op":"add","path":"/admin_group_id","value":"0190f3a0-0000-7000-8000-000000000001"},{"op":"add","path":"/email_domains","value":["example.com"]},{"op":"add","path":"/issuer","value":"https://idp.example/realms/nava"}]`},
	} {
		t.Run(name, func(t *testing.T) {
			e := goodEntry(t)
			e.SubjectType, e.Detail = c.subject, c.change
			tx := &recTx{}
			if _, err := AppendPlatform(t.Context(), tx, e); err != nil {
				t.Fatal(err)
			}
			got := tx.args[0][7].(*string)
			if got == nil {
				t.Fatal("detail is NULL")
			}
			var g, w any
			if err := json.Unmarshal([]byte(*got), &g); err != nil {
				t.Fatal(err)
			}
			if err := json.Unmarshal([]byte(c.want), &w); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(g, w) {
				t.Errorf("detail = %s\nwant     %s", *got, c.want)
			}
		})
	}
}

// Every refusal happens before the transaction is used.
func TestAppendPlatformRefusesBeforeSQL(t *testing.T) {
	var nilReg *RegistryDetail
	for name, edit := range map[string]func(*PlatformEntry){
		"zero actor":              func(e *PlatformEntry) { e.Actor = Actor{} },
		"empty action":            func(e *PlatformEntry) { e.Action = "" },
		"unknown action":          func(e *PlatformEntry) { e.Action = "erase" },
		"empty subject type":      func(e *PlatformEntry) { e.SubjectType = "" },
		"tenant audit subject":    func(e *PlatformEntry) { e.SubjectType = "record" },
		"unknown source":          func(e *PlatformEntry) { e.Source = "api" },
		"empty key":               func(e *PlatformEntry) { e.SubjectKey = "" },
		"key over 255 characters": func(e *PlatformEntry) { e.SubjectKey = strings.Repeat("é", 256) },
		"key not utf-8":           func(e *PlatformEntry) { e.SubjectKey = "a\xffb" },
		"key with NUL":            func(e *PlatformEntry) { e.SubjectKey = "a\x00b" },
		"request id with NUL":     func(e *PlatformEntry) { e.RequestID = "a\x00b" },
		"tenant detail on registry": func(e *PlatformEntry) {
			e.Detail = Change{After: TenantDetail{State: "active"}}
		},
		"registry detail on tenant before": func(e *PlatformEntry) {
			e.SubjectType = subjects.PlatformTenant
			e.Detail = Change{Before: RegistryDetail{ClientID: "x"}, After: TenantDetail{}}
		},
		"nil detail pointer": func(e *PlatformEntry) { e.Detail = Change{After: nilReg} },
		"detail over 64 KB": func(e *PlatformEntry) {
			d := make([]string, 0, 7000)
			for i := range 7000 {
				d = append(d, strings.Repeat("d", 5)+string(rune('a'+i%26))+".example")
			}
			e.SubjectType, e.Detail = subjects.PlatformTenant, Change{After: TenantDetail{EmailDomains: d}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := goodEntry(t)
			edit(&e)
			tx := &recTx{}
			_, err := AppendPlatform(t.Context(), tx, e)
			if !errors.Is(err, ErrInvalidEntry) {
				t.Errorf("err = %v, want ErrInvalidEntry", err)
			}
			if len(tx.sql) != 0 {
				t.Errorf("statements sent: %q", tx.sql)
			}
		})
	}
}

// The longest key is accepted: 255 characters, not bytes.
func TestAppendPlatformKeyBoundIsCharacters(t *testing.T) {
	e := goodEntry(t)
	e.SubjectKey = strings.Repeat("é", 255)
	if _, err := AppendPlatform(t.Context(), &recTx{}, e); err != nil {
		t.Fatal(err)
	}
}

// PA-8: a secret-shaped detail value is refused before the INSERT, and the
// error never holds the value.
func TestAppendPlatformRefusesSecretDetail(t *testing.T) {
	const akid = "AKIAABCDEFGHIJKLMNOP"
	for name, d := range map[string]Detail{
		"aws key in display name":  RegistryDetail{ClientID: "c", DisplayName: "key " + akid},
		"jwt in kind":              RegistryDetail{ClientID: "c", Kind: "eyJhbGciOiJSUzI1NiJ9.eyJzdWIiOiJ4In0.sig"},
		"userinfo url in issuer":   TenantDetail{Issuer: "https://admin:hunter2@idp.example/realms/nava"},
		"github token in an alias": TenantDetail{IdPAliases: []string{"ghp_" + strings.Repeat("a", 36)}},
		"pem in org id":            TenantDetail{OrgID: "-----BEGIN PRIVATE KEY-----"},
	} {
		t.Run(name, func(t *testing.T) {
			e := goodEntry(t)
			e.SubjectType = d.subjectType()
			e.Detail = Change{After: d}
			tx := &recTx{}
			_, err := AppendPlatform(t.Context(), tx, e)
			var se *secrets.ErrSecretInDiff
			if !errors.As(err, &se) {
				t.Fatalf("err = %v, want *secrets.ErrSecretInDiff", err)
			}
			if len(tx.sql) != 0 {
				t.Errorf("statements sent: %q", tx.sql)
			}
			if strings.Contains(err.Error(), akid) || strings.Contains(err.Error(), "hunter2") {
				t.Errorf("error holds the secret: %v", err)
			}
		})
	}
}

// PA-8: a spoofed operator name anywhere in the entry's request-derived
// fields never becomes the actor; only the validated sub does.
func TestAppendPlatformActorIgnoresSpoofedNames(t *testing.T) {
	e := goodEntry(t)
	e.Actor = operator(t, "validated-sub")
	e.RequestID = "operator:attacker"
	e.SubjectKey = "operator:attacker"
	e.Detail = Change{After: RegistryDetail{ClientID: "operator:attacker", DisplayName: "operator:attacker"}}
	tx := &recTx{}
	if _, err := AppendPlatform(t.Context(), tx, e); err != nil {
		t.Fatal(err)
	}
	if got := tx.args[0][4]; got != "operator:validated-sub" {
		t.Errorf("actor_system = %v, want operator:validated-sub", got)
	}
}

func TestOperatorActor(t *testing.T) {
	if a := operator(t, "f:realm:sub-1"); a.String() != "operator:f:realm:sub-1" || a.IsZero() {
		t.Errorf("actor = %q", a)
	}
	if a := Onboarding(); a.String() != "onboarding" || a.IsZero() {
		t.Errorf("onboarding = %q", a)
	}
	for name, sub := range map[string]string{
		"empty":       "",
		"space":       "a b",
		"newline":     "a\nb",
		"control":     "a\x01b",
		"not utf-8":   "a\xff",
		"over 255":    strings.Repeat("s", 256),
		"only blanks": "   ",
	} {
		if a, err := OperatorActor(identity.Operator{PrincipalID: sub}); !errors.Is(err, ErrInvalidEntry) || !a.IsZero() {
			t.Errorf("%s: actor %q, err %v; want the zero actor and ErrInvalidEntry", name, a, err)
		}
	}
}

// PA-8 / A3-13: Actor is sealed. It has no exported field, so outside this
// package a value comes only from OperatorActor or Onboarding.
func TestActorIsSealed(t *testing.T) {
	typ := reflect.TypeFor[Actor]()
	for i := range typ.NumField() {
		if f := typ.Field(i); f.IsExported() {
			t.Errorf("Actor has an exported field %s", f.Name)
		}
	}
}

// PA-8: no field of the entry or a detail can carry an email address, a
// secret or a token. EmailDomains is domain names, by name.
func TestNoEmailOrSecretField(t *testing.T) {
	forbidden := []string{"secret", "token", "password", "passwd", "credential", "apikey", "api_key", "privatekey", "private_key", "bearer", "cookie"}
	var walk func(path string, typ reflect.Type, seen map[reflect.Type]bool)
	walk = func(path string, typ reflect.Type, seen map[reflect.Type]bool) {
		for typ.Kind() == reflect.Pointer || typ.Kind() == reflect.Slice {
			typ = typ.Elem()
		}
		if typ.Kind() != reflect.Struct || seen[typ] || typ.PkgPath() != reflect.TypeFor[PlatformEntry]().PkgPath() {
			return
		}
		seen[typ] = true
		for i := range typ.NumField() {
			f := typ.Field(i)
			for _, name := range []string{strings.ToLower(f.Name), strings.ToLower(strings.Split(f.Tag.Get("json"), ",")[0])} {
				if strings.Contains(name, "email") && !strings.Contains(name, "domain") {
					t.Errorf("%s.%s names an email address", path, f.Name)
				}
				for _, bad := range forbidden {
					if strings.Contains(name, bad) {
						t.Errorf("%s.%s names a %s", path, f.Name, bad)
					}
				}
			}
			walk(path+"."+f.Name, f.Type, seen)
		}
	}
	seen := map[reflect.Type]bool{}
	for _, typ := range []reflect.Type{reflect.TypeFor[PlatformEntry](), reflect.TypeFor[RegistryDetail](), reflect.TypeFor[TenantDetail]()} {
		walk(typ.Name(), typ, seen)
	}
	// The walk reached every struct it must check.
	for _, typ := range []reflect.Type{reflect.TypeFor[PlatformEntry](), reflect.TypeFor[Actor](), reflect.TypeFor[Change](), reflect.TypeFor[RegistryDetail](), reflect.TypeFor[TenantDetail]()} {
		if !seen[typ] {
			t.Errorf("%s was not checked", typ.Name())
		}
	}
}

func TestInsertErrorMapsOnlyTheCommitKey(t *testing.T) {
	dup := &pgconn.PgError{Code: "23505", ConstraintName: "platform_audit_log_commit_key"}
	if err := insertError(dup); !errors.Is(err, ErrDuplicateEntry) || !errors.Is(err, dup) {
		t.Errorf("commit key: %v", err)
	}
	for _, pe := range []*pgconn.PgError{
		{Code: "23505", ConstraintName: "platform_audit_log_pkey"},
		{Code: "23505", ConstraintName: "audit_log_commit_key"},
		{Code: "42501"},
	} {
		if err := insertError(pe); errors.Is(err, ErrDuplicateEntry) || !errors.Is(err, pe) {
			t.Errorf("%s %s: %v", pe.Code, pe.ConstraintName, err)
		}
	}
	tx := &recTx{err: dup}
	if _, err := AppendPlatform(t.Context(), tx, goodEntry(t)); !errors.Is(err, ErrDuplicateEntry) {
		t.Errorf("AppendPlatform: %v", err)
	}
}
