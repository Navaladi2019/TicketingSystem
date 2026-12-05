package embeddingclients

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

func TestValidOrigin(t *testing.T) {
	long := "https://" + strings.Repeat("a", MaxOriginBytes) + ".example"
	for _, tc := range []struct {
		origin string
		dev    bool
		want   bool
	}{
		{"https://host.example.test", false, true},
		{"https://host.example.test:8443", false, true},
		{"https://host.example.test:443", false, false},
		{"http://localhost:80", true, false},
		{"http://localhost:8080", true, true},
		{"https://host.example.test:80", false, true},
		{"https://host.example.test.", false, false},
		{"https://host.example.test.:8443", false, false},
		{"http://localhost.", true, false},
		{"https://localhost", false, true},
		{"http://localhost", true, true},
		{"http://localhost:3000", true, true},
		{"http://localhost:3000", false, false},
		{"http://host.example.test", true, false},
		{"http://127.0.0.1:3000", true, false},
		{"https://127.0.0.1", false, true},
		{"", false, false},
		{"*", false, false},
		{"https://*.example.test", false, false},
		{"https://host.example.test/", false, false},
		{"https://host.example.test/path", false, false},
		{"https://host.example.test?x=1", false, false},
		{"https://host.example.test#f", false, false},
		{"https://host.example.test:", false, false},
		{"https://host.example.test:0", false, false},
		{"https://host.example.test:070", false, false},
		{"https://host.example.test:65536", false, false},
		{"https://host.example.test:123456", false, false},
		{"https://host.example.test:80a", false, false},
		{"https://Host.example.test", false, false},
		{"HTTPS://host.example.test", false, false},
		{"https://user@host.example.test", false, false},
		{"https://host.example.test ", false, false},
		{"ftp://host.example.test", false, false},
		{"//host.example.test", false, false},
		{"host.example.test", false, false},
		{"https://", false, false},
		{"https:host.example.test", false, false},
		{long, false, false},
	} {
		if got := ValidOrigin(tc.origin, tc.dev); got != tc.want {
			t.Errorf("ValidOrigin(%q, dev=%v) = %v, want %v", tc.origin, tc.dev, got, tc.want)
		}
	}
}

func TestValidState(t *testing.T) {
	for s, want := range map[string]bool{"enabled": true, "disabled": true, "": false, "paused": false, "Enabled": false} {
		if got := ValidState(s); got != want {
			t.Errorf("ValidState(%q) = %v, want %v", s, got, want)
		}
	}
}

func TestPutAndReadRefuseAnUnnamedActor(t *testing.T) {
	if _, err := (Store{}).Put(t.Context(), nil, PutInput{}); !errors.Is(err, ErrNoActor) {
		t.Errorf("Put without a principal: %v, want ErrNoActor", err)
	}
	if _, err := (Store{}).Read(t.Context(), nil, uuid.New(), "c", uuid.Nil); !errors.Is(err, ErrNoActor) {
		t.Errorf("Read without a principal: %v, want ErrNoActor", err)
	}
}

// insertFailsTx is a transaction whose INSERT fails with err.
type insertFailsTx struct {
	pgx.Tx
	err error
}

func (f insertFailsTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, f.err
}

// A concurrent first PUT that wins the race leaves the loser with a unique
// violation on the key: a 428 (ErrIfMatchRequired), not a 500. Any other
// error, or another constraint, stays an error.
func TestCreateMapsAConcurrentFirstPutTo428(t *testing.T) {
	in := PutInput{By: uuid.New(), TenantID: uuid.New(), ClientID: "c", State: "enabled"}
	_, err := (Store{}).create(t.Context(), insertFailsTx{err: &pgconn.PgError{Code: "23505", ConstraintName: "embedding_client_key"}}, in)
	if !errors.Is(err, ErrIfMatchRequired) {
		t.Errorf("23505 on embedding_client_key: %v, want ErrIfMatchRequired", err)
	}
	for _, e := range []error{
		&pgconn.PgError{Code: "23505", ConstraintName: "other_key"},
		&pgconn.PgError{Code: "23503", ConstraintName: "embedding_client_key"},
		errors.New("connection reset"),
	} {
		if _, err := (Store{}).create(t.Context(), insertFailsTx{err: e}, in); err == nil || errors.Is(err, ErrIfMatchRequired) {
			t.Errorf("%v mapped to %v, want a plain error", e, err)
		}
	}
}
