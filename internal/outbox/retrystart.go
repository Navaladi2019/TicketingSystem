package outbox

import (
	"context"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
)

// EnqueueRetryStart is not built yet.
func EnqueueRetryStart(context.Context, pgx.Tx, cascade.RetryClaim) (uuid.UUID, error) {
	return uuid.Nil, ErrInvalidEntry
}
