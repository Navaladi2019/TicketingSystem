package read

import (
	"context"

	"github.com/google/uuid"
)

// RawActionRuns is not written yet.
func (r *Reader) RawActionRuns(context.Context, uuid.UUID, uuid.UUID, *Position, int) ([]Entry, error) {
	return nil, nil
}
