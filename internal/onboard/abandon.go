package onboard

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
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

// Abandon runs the cancel (ADR-018 D4), every step every time, and returns the
// tenant's state_version. It holds the tenant's setup lock throughout, taken
// without waiting. Until MarkAbandoned commits nothing is changed, in the
// database or in Keycloak; the domains are freed last, and only after
// RemoveTenant succeeded, so a domain is never offered while Keycloak still
// holds it. Repeating is safe and finishes a cancel that stopped.
func (a *Abandoner) Abandon(ctx context.Context, r AbandonRequest) (int64, error) {
	lock, err := a.store.TryLock(ctx, r.TenantID)
	if err != nil {
		return 0, err
	}
	defer lock.Release()
	target, err := a.store.AbandonTarget(ctx, r.TenantID)
	if err != nil {
		return 0, err
	}
	// Every domain the tenant still owns, so that Keycloak is searched for all
	// of them.
	removal := keycloak.TenantRemoval{TenantID: r.TenantID, CreatedAt: target.CreatedAt, Domains: target.Domains}
	switch target.State {
	case stateProvisioning:
		typed := strings.ToLower(r.ConfirmDomain)
		if !slices.ContainsFunc(target.Domains, func(d string) bool { return strings.ToLower(d) == typed }) {
			return 0, &FieldError{Pointer: "/confirm_domain"}
		}
		// Step 0: step 2a's checks, changing nothing. A conflict found here
		// leaves the setup resumable.
		if err := a.dir.CheckTenantRemoval(ctx, removal); err != nil {
			if errors.Is(err, keycloak.ErrRemovalConflict) {
				return 0, fmt.Errorf("%w: %w", ErrAbandonConflict, err)
			}
			return 0, fmt.Errorf("%w: %w", ErrAbandonCheck, err)
		}
	case stateAbandoned:
		// A repeat: nothing is left to confirm.
	default:
		return 0, ErrNotAbandonable
	}

	version, err := a.store.MarkAbandoned(ctx, r) // step 1
	if err != nil {
		return 0, err
	}
	report, err := a.dir.RemoveTenant(ctx, removal) // step 2
	if err != nil {
		a.logOutcome(ctx, r, report, 0, false)
		if errors.Is(err, keycloak.ErrRemovalConflict) {
			return 0, fmt.Errorf("%w: %w", ErrAbandonConflict, err)
		}
		return 0, fmt.Errorf("%w: %w", ErrAbandonIncomplete, err)
	}
	freed, err := a.store.ReleaseDomains(ctx, r.TenantID, r.Operator) // step 3
	a.logOutcome(ctx, r, report, len(freed), err == nil)
	if err != nil {
		return 0, fmt.Errorf("%w: %w", ErrAbandonIncomplete, err)
	}
	return version, nil
}

// logOutcome writes the one line of a cancel that passed step 1: ids and
// counts, never a domain, an email address or the reference.
func (a *Abandoner) logOutcome(ctx context.Context, r AbandonRequest, rep keycloak.RemovalReport, freed int, finished bool) {
	a.log.WarnContext(ctx, "tenant setup cancelled",
		slog.String("tenant_id", r.TenantID.String()), slog.Bool("finished", finished),
		slog.String("operator", r.Operator.PrincipalID), slog.String("reason_code", r.ReasonCode),
		slog.Int("accounts_deleted", rep.AccountsDeleted), slog.Int("accounts_left", rep.AccountsLeft),
		slog.Int("domains_freed", freed))
}
