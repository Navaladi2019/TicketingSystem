package onboard

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
)

// Errors of the cancel of a failed setup (ADR-018 D4). Each doc says what the
// cancel has changed when it is returned.
var (
	// ErrNoSlot: every connection slot is taken. Nothing was changed.
	ErrNoSlot = errors.New("onboard: no free connection slot")
	// ErrLockBusy: a setup or another cancel of the tenant holds its lock.
	// Nothing was changed.
	ErrLockBusy = errors.New("onboard: the tenant's setup lock is held")
	// ErrUnknownTenant: there is no such tenant.
	ErrUnknownTenant = errors.New("onboard: unknown tenant")
	// ErrNotAbandonable: the tenant is active or suspended. Nothing was changed.
	ErrNotAbandonable = errors.New("onboard: the tenant is live")
	// ErrAbandonCheck: Keycloak could not be checked before the first write.
	// Nothing was changed.
	ErrAbandonCheck = errors.New("onboard: cancel: check keycloak")
	// ErrAbandonConflict: Keycloak ties the tenant to something outside it, a
	// person must clear it. Before the first write nothing was changed; after
	// it the tenant is abandoned with its domains claimed.
	ErrAbandonConflict = errors.New("onboard: cancel: tied to something outside the tenant")
	// ErrAbandonIncomplete: the tenant is abandoned, the clean-up did not
	// finish and its domains are still claimed. Repeating finishes it.
	ErrAbandonIncomplete = errors.New("onboard: cancel not finished")
)

// AbandonRequest is one operator's cancel of a failed setup, with a body the
// caller has already checked.
type AbandonRequest struct {
	// TenantID is the id of the operator route's path, parsed once after the
	// operator token was verified (ADR-018 D11). It is the app.tenant_id of
	// every transaction and the source of every Keycloak name.
	TenantID uuid.UUID
	Operator identity.Operator
	// ConfirmDomain is the domain the operator typed, compared only while the
	// tenant is provisioning (D3).
	ConfirmDomain string
	ReasonCode    string
	Reference     string
}

// AbandonTarget is what the cancel reads of the tenant before it decides.
type AbandonTarget struct {
	State     string
	CreatedAt time.Time
	Domains   []string
}

// AbandonStore is the part of PGStore the cancel uses. It adds no method to
// Store.
type AbandonStore interface {
	TryLock(ctx context.Context, tenantID uuid.UUID) (TenantLock, error)
	AbandonTarget(ctx context.Context, tenantID uuid.UUID) (AbandonTarget, error)
	MarkAbandoned(ctx context.Context, r AbandonRequest) (stateVersion int64, err error)
	ReleaseDomains(ctx context.Context, tenantID uuid.UUID, op identity.Operator) (freed []string, err error)
}

// TenantRemover is the Keycloak side of the cancel (keycloak.Directory).
type TenantRemover interface {
	CheckTenantRemoval(ctx context.Context, r keycloak.TenantRemoval) error
	RemoveTenant(ctx context.Context, r keycloak.TenantRemoval) (keycloak.RemovalReport, error)
}

// Abandoner cancels a customer setup that failed halfway (ADR-018).
type Abandoner struct {
	store AbandonStore
	dir   TenantRemover
	log   *slog.Logger
}

// NewAbandoner returns an Abandoner; it needs all three.
func NewAbandoner(store AbandonStore, dir TenantRemover, log *slog.Logger) (*Abandoner, error) {
	if store == nil || dir == nil || log == nil {
		return nil, errors.New("onboard: the cancel needs a store, a directory and a logger")
	}
	return &Abandoner{store: store, dir: dir, log: log}, nil
}

var errStub = errors.New("onboard: cancel: not written yet")

// Abandon cancels the setup.
func (a *Abandoner) Abandon(context.Context, AbandonRequest) (int64, error) { return 0, errStub }
