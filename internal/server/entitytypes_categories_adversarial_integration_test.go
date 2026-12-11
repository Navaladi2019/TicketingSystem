//go:build integration

// TICK-1462 security review: adversarial checks on the category bytes that
// the unit tests reach only in part. A secret-shaped string anywhere in the
// categories, not only at a marked field's value, must be refused before the
// version is stored, and nothing may be written for either tenant.

package server_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

func TestCategoriesSecretShapeIsRefused(t *testing.T) {
	e := newETEnv(t)
	e.inTenant(t, e.a, func(tx pgx.Tx) { e.storeCreate(t, tx, e.a, catDefinition(t, "", "")) })
	versionsBefore := superCount(t, e)

	// No x-nava-secret marker anywhere: only the audit's shape scan over the
	// whole document can catch it.
	token := "ghp_" + strings.Repeat("A1b2C3", 6)
	for name, cats := range map[string]string{
		"title":      catField(`{"type":"string","title":"` + token + `"}`),
		"enum":       catField(`{"type":"string","enum":["` + token + `"]}`),
		"field name": catItems(`"hardware":{"properties":{"` + token + `":{"type":"string"}}}`),
	} {
		t.Run(name, func(t *testing.T) {
			var pubErr error
			err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
				_, pubErr = storePublish(t, tx, e.a, entitytypes.PublishInput{Definition: catDefinition(t, "", cats)})
				return pubErr
			})
			if err == nil {
				t.Fatal("a publish with a secret-shaped string in its categories was stored")
			}
			secret, ok := errors.AsType[*entitytypes.SecretInContentError](pubErr)
			if !ok {
				t.Fatalf("err = %v, want *SecretInContentError", pubErr)
			}
			if !strings.HasPrefix(secret.Path, "/categories") {
				t.Errorf("path %q, want one under /categories", secret.Path)
			}
			if strings.Contains(pubErr.Error(), token) {
				t.Error("the error echoes the secret")
			}
		})
	}
	if after := superCount(t, e); after != versionsBefore {
		t.Errorf("versions %d -> %d: a refused publish wrote a row", versionsBefore, after)
	}
}

// superCount is the number of version rows of every tenant, read past RLS.
func superCount(t *testing.T, e *etEnv) int {
	t.Helper()
	var n int
	if err := e.super.QueryRow(t.Context(), countVersions).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
