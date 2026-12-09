//go:build integration

package dbtest

import (
	"context"
	"io/fs"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"

	"github.com/Navaladi2019/TicketingSystem/internal/tenantsettings"
)

// TICK-1393 (ADR-013-E1 E1-3): the Go validator and the CHECK on
// tenants.display_name agree on one corpus. Per case:
//
//	(a) Go refuses: the DB refuses the raw input;
//	(b) Go accepts v': the DB accepts v';
//	(c) Go accepts and v' != raw (NFD, padding): the DB refuses the raw input.
//
// Cs has no CHECK range and is covered by a Go unit test.
func TestTick1393DisplayNameAgreement(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA}, nil)

	corpus := []string{
		"Acme", "a b", "a@b", "x\uFF20y", "x\uFE6By", " x", "x ", "\u00A0x", "x\u3000", "\u200B", "\u0085",
		"\u009F", "a\u009Fb", "a\u00ADb", "a\u2028b", "a\u2029b", "a\u202Eb", "a\u2066b", "a\uFEFFb", "\uFEFF",
		"a\uE000b", "a\tb", "\tx", "x\n", "a\u0001b", "a\u007Fb", "a\u200Bb", "a\u180Eb", "a\U000E0001b",
		"a\U000F0000b", "a\u0600b", "x\u1680", "\u2000x", "x\u202F", "x\u205F", "a\u2007b",
		strings.Repeat("a", 128), strings.Repeat("a", 129), strings.Repeat("\u00E9", 128),
		strings.Repeat("e\u0301", 64), "e\u0301", "\u00E9", "A\u030A", "\u00C5", "\u2126", "\u212B",
		"a\u2060b", "\u3042\u3099", "\uFB01", "x\u02BCy",
	}
	for _, raw := range corpus {
		stored, goErr := tenantsettings.NormalizeDisplayName(raw)
		_, dbRawErr := super.Exec(context.Background(), "UPDATE tenants SET display_name = $2 WHERE id = $1", tenantA, raw)
		label := strings.ToValidUTF8(raw, "?")
		switch {
		case goErr != nil: // (a)
			if code, con := pgErrDetail(dbRawErr); code != "23514" || con != "tenants_display_name_check" {
				t.Errorf("Go refuses %+q but the DB accepts or fails otherwise: %v", label, dbRawErr)
			}
		default:
			if stored != raw { // (c)
				if code, con := pgErrDetail(dbRawErr); code != "23514" || con != "tenants_display_name_check" {
					t.Errorf("Go normalises %+q to %+q but the DB accepts the raw form: %v", label, stored, dbRawErr)
				}
			} else if dbRawErr != nil {
				t.Errorf("Go accepts %+q, the DB refuses it: %v", label, dbRawErr)
			}
			// (b)
			if _, err := super.Exec(context.Background(), "UPDATE tenants SET display_name = $2 WHERE id = $1", tenantA, stored); err != nil {
				t.Errorf("Go stores %+q, the DB refuses it: %v", stored, err)
			}
		}
	}
	// The NULL clear and the validated constraint.
	if _, err := super.Exec(context.Background(), "UPDATE tenants SET display_name = NULL WHERE id = $1", tenantA); err != nil {
		t.Errorf("NULL refused: %v", err)
	}
	if got := queryString(t, super, `SELECT convalidated::text FROM pg_constraint WHERE conname = 'tenants_display_name_check'`); got != "true" {
		t.Errorf("tenants_display_name_check validated = %s, want true", got)
	}
	if _, err := super.Exec(context.Background(), "UPDATE tenants SET display_name = '' WHERE id = $1", tenantA); err == nil {
		t.Error("empty string accepted by the CHECK")
	}
}

// tenantsDisplayNameMigration adds tenants.display_name (TICK-1393).
const tenantsDisplayNameMigration = "20261209120000_tenants_display_name.sql"

// beforeTenantsDisplayName is m without tenants.display_name when fsys stops
// before tenantsDisplayNameMigration; see beforeNumberFormats.
func beforeTenantsDisplayName(fsys fs.FS, m *grants.Manifest) *grants.Manifest {
	if _, err := fs.Stat(fsys, tenantsDisplayNameMigration); err == nil {
		return m
	}
	gm := *m
	gm.Roles = make(map[string]grants.Role, len(m.Roles))
	for name, r := range m.Roles {
		if privs, ok := r.Tables["tenants"]; ok {
			r.Tables = maps.Clone(r.Tables)
			kept := make(map[string][]string, len(privs))
			for priv, cols := range privs {
				if len(cols) == 0 {
					kept[priv] = cols
					continue
				}
				if cols = slices.DeleteFunc(slices.Clone(cols), func(c string) bool { return c == "display_name" }); len(cols) > 0 {
					kept[priv] = cols
				}
			}
			r.Tables["tenants"] = kept
		}
		gm.Roles[name] = r
	}
	return &gm
}
