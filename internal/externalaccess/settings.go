// Package externalaccess reads a tenant's outside-access settings (ADR-017
// D9, D14): whether outside users may use the tenant's API at all, which
// entity types they see, and, per type, the fields they may read and write.
// The row is external_access_settings (docs/data/identity.md); this package
// only reads it. The settings route that writes it is story S70's.
package externalaccess

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/strictjson"
)

// ErrInvalidSettings is a stored document Load cannot read: an unknown key, a
// wrong type, a duplicate member or an empty name. The caller fails the
// request (500): an unreadable document opens nothing.
var ErrInvalidSettings = errors.New("externalaccess: invalid settings document")

// TypeAccess is one exposed entity type: the top-level fields an outside user
// may read and may write. They are only the tenant's lists. The field masks,
// and the fields no outside user ever reads or writes, still apply on top.
type TypeAccess struct {
	Read  []string
	Write []string
}

// Readable reports whether the tenant listed field as readable.
func (a TypeAccess) Readable(field string) bool { return slices.Contains(a.Read, field) }

// Writable reports whether the tenant listed field as writable.
func (a TypeAccess) Writable(field string) bool { return slices.Contains(a.Write, field) }

// Settings is a tenant's outside access as read on one request. The zero
// value is everything off: no type is exposed.
type Settings struct {
	types map[string]TypeAccess
}

// Type returns the access of the entity type key, and false when the type is
// not exposed to outside users (or access is off).
func (s Settings) Type(key string) (TypeAccess, bool) {
	a, ok := s.types[key]
	return a, ok
}

// Types lists the exposed entity type keys, sorted.
func (s Settings) Types() []string {
	out := make([]string, 0, len(s.types))
	for k := range s.types {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// loadSQL reads the settings of the tenant the transaction runs as. The
// table has at most one row per tenant, and its row-level security is
// enabled and forced (external_access_settings_select), so the one row
// nava_app sees is its own tenant's, and none with no tenant set.
const loadSQL = `SELECT doc FROM external_access_settings`

// Load reads the outside-access settings of the tenant tx runs as
// (tenancy.InTenantTx). No row, or "enabled": false, is everything off. It is
// read on every outside user's request and never cached, so switching access
// off takes effect on the next request.
func Load(ctx context.Context, tx pgx.Tx) (Settings, error) {
	var doc []byte
	switch err := tx.QueryRow(ctx, loadSQL).Scan(&doc); {
	case errors.Is(err, pgx.ErrNoRows):
		return Settings{}, nil
	case err != nil:
		return Settings{}, fmt.Errorf("externalaccess: read settings: %w", err)
	}
	return Parse(doc)
}

// document is the part of the stored document S69 reads. S70 adds keys; until
// then an unknown key is an error, never ignored.
type document struct {
	Enabled bool                    `json:"enabled"`
	Types   map[string]typeDocument `json:"types"`
}

type typeDocument struct {
	Read  []string `json:"read"`
	Write []string `json:"write"`
}

// Parse reads a settings document: {"enabled": bool, "types": {"<entity type
// key>": {"read": ["<field>"], "write": ["<field>"]}}}. Every key is optional;
// a missing "enabled" is off. When access is off no type is returned, whatever
// "types" holds.
func Parse(doc []byte) (Settings, error) {
	var d document
	if err := strictjson.Unmarshal(doc, &d, json.RejectUnknownMembers(true)); err != nil {
		return Settings{}, fmt.Errorf("%w: %w", ErrInvalidSettings, err)
	}
	types := make(map[string]TypeAccess, len(d.Types))
	for key, t := range d.Types {
		if key == "" || slices.Contains(t.Read, "") || slices.Contains(t.Write, "") {
			return Settings{}, fmt.Errorf("%w: an empty type or field name", ErrInvalidSettings)
		}
		types[key] = TypeAccess{Read: sorted(t.Read), Write: sorted(t.Write)}
	}
	if !d.Enabled {
		return Settings{}, nil
	}
	return Settings{types: types}, nil
}

// sorted returns fields sorted, without repeats, never nil.
func sorted(fields []string) []string {
	out := slices.Clone(fields)
	if out == nil {
		out = []string{}
	}
	slices.Sort(out)
	return slices.Compact(out)
}
