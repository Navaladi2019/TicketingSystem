package platform_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// execCounter is a pgx.Tx that counts Exec; any other method panics through
// the nil embedded interface.
type execCounter struct {
	pgx.Tx
	n int
}

func (c *execCounter) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	c.n++
	return pgconn.NewCommandTag("INSERT 0 1"), nil
}

// Types declared outside the package that embed a detail type satisfy
// platform.Detail through the promoted method. They could carry any field.
type registryWithEmail struct {
	platform.RegistryDetail
	OwnerEmail string `json:"owner_email"`
}

type tenantWithToken struct {
	*platform.TenantDetail
	Token string `json:"token"`
}

// PA-8 (TICK-1267 review): the Detail seal holds against embedding. An
// external type that embeds RegistryDetail or TenantDetail, by value or by
// pointer, on either side of the Change, is refused with ErrInvalidEntry
// before any statement reaches the transaction.
func TestDetailSealRefusesEmbeddingTypes(t *testing.T) {
	op, err := platform.OperatorActor(identity.Operator{PrincipalID: "sub-1"})
	if err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		subject subjects.PlatformType
		change  platform.Change
	}{
		"registry after": {subjects.PlatformEmbeddingClientRegistry,
			platform.Change{After: registryWithEmail{RegistryDetail: platform.RegistryDetail{ClientID: "c"}, OwnerEmail: "a@b.com"}}},
		"registry after, pointer": {subjects.PlatformEmbeddingClientRegistry,
			platform.Change{After: &registryWithEmail{OwnerEmail: "a@b.com"}}},
		"registry before": {subjects.PlatformEmbeddingClientRegistry,
			platform.Change{Before: registryWithEmail{OwnerEmail: "a@b.com"}, After: platform.RegistryDetail{ClientID: "c"}}},
		"tenant, embedded pointer": {subjects.PlatformTenant,
			platform.Change{After: tenantWithToken{TenantDetail: &platform.TenantDetail{State: "active"}, Token: "t"}}},
	} {
		t.Run(name, func(t *testing.T) {
			tx := &execCounter{}
			_, err := platform.AppendPlatform(t.Context(), tx, platform.PlatformEntry{
				Actor: op, Action: platform.ActionCreate, SubjectType: c.subject, SubjectKey: "c",
				Source: platform.SourceSystem, Detail: c.change,
			})
			if !errors.Is(err, platform.ErrInvalidEntry) {
				t.Errorf("err = %v, want ErrInvalidEntry", err)
			}
			if tx.n != 0 {
				t.Errorf("Exec called %d times, want 0", tx.n)
			}
		})
	}

	// Control: the sealed types themselves, by value and by pointer, pass.
	for name, d := range map[string]platform.Detail{
		"value":   platform.RegistryDetail{ClientID: "c"},
		"pointer": &platform.RegistryDetail{ClientID: "c"},
	} {
		tx := &execCounter{}
		if _, err := platform.AppendPlatform(t.Context(), tx, platform.PlatformEntry{
			Actor: op, Action: platform.ActionCreate, SubjectType: subjects.PlatformEmbeddingClientRegistry, SubjectKey: "c",
			Source: platform.SourceSystem, Detail: platform.Change{After: d},
		}); err != nil || tx.n != 1 {
			t.Errorf("%s: err %v, Exec %d; want nil and 1", name, err, tx.n)
		}
	}
}
