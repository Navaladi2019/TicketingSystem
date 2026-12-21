package externalaccess

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
)

func TestParse(t *testing.T) {
	t.Parallel()
	on := `{"enabled": true, "types": {"ticket": {"read": ["subject", "state", "subject"], "write": ["subject"]}, "change": {}}}`
	s, err := Parse([]byte(on))
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Types(); !slices.Equal(got, []string{"change", "ticket"}) {
		t.Errorf("types = %v", got)
	}
	ticket, ok := s.Type("ticket")
	if !ok || !slices.Equal(ticket.Read, []string{"state", "subject"}) || !slices.Equal(ticket.Write, []string{"subject"}) {
		t.Errorf("ticket = %+v, %v", ticket, ok)
	}
	if !ticket.Readable("state") || ticket.Writable("state") || ticket.Readable("assignee") {
		t.Errorf("ticket field answers wrong: %+v", ticket)
	}
	if change, ok := s.Type("change"); !ok || len(change.Read) != 0 || len(change.Write) != 0 || change.Read == nil {
		t.Errorf("a type with no lists = %+v, %v; want exposed with empty, non-nil lists", change, ok)
	}
	if _, ok := s.Type("problem"); ok {
		t.Error("an unlisted type is exposed")
	}
	for name, doc := range map[string]string{
		"off":          `{"enabled": false, "types": {"ticket": {"read": ["subject"]}}}`,
		"enabled left": `{"types": {"ticket": {"read": ["subject"]}}}`,
		"empty":        `{}`,
	} {
		s, err := Parse([]byte(doc))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := s.Types(); len(got) != 0 {
			t.Errorf("%s: types %v, want none", name, got)
		}
	}
	for name, doc := range map[string]string{
		"unknown key":          `{"enabled": true, "registration": "open"}`,
		"unknown type key":     `{"enabled": true, "types": {"ticket": {"read": [], "hidden": []}}}`,
		"duplicate key":        `{"enabled": true, "enabled": false}`,
		"enabled not a bool":   `{"enabled": "yes"}`,
		"field not a string":   `{"enabled": true, "types": {"ticket": {"read": [1]}}}`,
		"empty type key":       `{"enabled": true, "types": {"": {}}}`,
		"empty field name":     `{"enabled": true, "types": {"ticket": {"write": [""]}}}`,
		"not an object":        `[]`,
		"off but still broken": `{"enabled": false, "types": {"ticket": {"read": [""]}}}`,
	} {
		if _, err := Parse([]byte(doc)); !errors.Is(err, ErrInvalidSettings) {
			t.Errorf("%s: %v, want ErrInvalidSettings", name, err)
		}
	}
}

// rowTx answers the one query Load makes.
type rowTx struct {
	pgx.Tx
	doc []byte
	err error
}

func (r rowTx) QueryRow(context.Context, string, ...any) pgx.Row { return r }

func (r rowTx) Scan(dest ...any) error {
	if r.err != nil {
		return r.err
	}
	*dest[0].(*[]byte) = r.doc
	return nil
}

func TestLoad(t *testing.T) {
	t.Parallel()
	s, err := Load(t.Context(), rowTx{err: pgx.ErrNoRows})
	if err != nil || len(s.Types()) != 0 {
		t.Errorf("no row = %v, %v; want everything off", s.Types(), err)
	}
	s, err = Load(t.Context(), rowTx{doc: []byte(`{"enabled": true, "types": {"ticket": {}}}`)})
	if err != nil || !slices.Equal(s.Types(), []string{"ticket"}) {
		t.Errorf("a row = %v, %v", s.Types(), err)
	}
	boom := errors.New("connection reset")
	if _, err := Load(t.Context(), rowTx{err: boom}); !errors.Is(err, boom) || errors.Is(err, ErrInvalidSettings) {
		t.Errorf("a failed read = %v, want it wrapped", err)
	}
	if _, err := Load(t.Context(), rowTx{doc: []byte(`{"enabled": 1}`)}); !errors.Is(err, ErrInvalidSettings) {
		t.Errorf("a bad document = %v, want ErrInvalidSettings", err)
	}
}
