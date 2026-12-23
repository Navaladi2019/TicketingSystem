package keycloak

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
)

// ErrRemovalConflict is a stub.
var ErrRemovalConflict = errors.New("keycloak: an account or organization link has a tie outside the tenant")

const (
	removalRounds     = 5
	removalSettleTime = time.Second
)

// TenantRemoval is a stub.
type TenantRemoval struct {
	TenantID  uuid.UUID
	CreatedAt time.Time
	Domains   []string
}

// RemovalReport is a stub.
type RemovalReport struct{ AccountsDeleted, AccountsLeft int }

type removalScope struct {
	tenantID    uuid.UUID
	orgID       string
	createdAt   time.Time
	defaultRole string
}

type accountFacts struct {
	serviceAccount bool
	email          string
	ownedDomain    string
	created        time.Time
	links          []string
	credentials    int
	realmRoles     []string
	clientRoles    []string
	groups         []string
	orgIDs         []string
}

func keepReason(removalScope, accountFacts) string { return "" }

// CheckTenantRemoval is a stub.
func (d *Directory) CheckTenantRemoval(context.Context, TenantRemoval) error { return nil }

// RemoveTenant is a stub.
func (d *Directory) RemoveTenant(context.Context, TenantRemoval) (RemovalReport, error) {
	return RemovalReport{}, nil
}

func (d *Directory) linkedAccounts(context.Context, string) ([]kcUser, error) { return nil, nil }
