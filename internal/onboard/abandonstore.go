package onboard

import (
	"context"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

var _ AbandonStore = (*PGStore)(nil)

// TryLock is a stub.
func (s *PGStore) TryLock(context.Context, uuid.UUID) (TenantLock, error) { return nil, errStub }

// AbandonTarget is a stub.
func (s *PGStore) AbandonTarget(context.Context, uuid.UUID) (AbandonTarget, error) {
	return AbandonTarget{}, errStub
}

// MarkAbandoned is a stub.
func (s *PGStore) MarkAbandoned(context.Context, AbandonRequest) (int64, error) { return 0, errStub }

// ReleaseDomains is a stub.
func (s *PGStore) ReleaseDomains(context.Context, uuid.UUID, identity.Operator) ([]string, error) {
	return nil, errStub
}
