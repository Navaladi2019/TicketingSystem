// Package actionstore reads and publishes the versions of a record type's
// action document (table entity_action_versions, ADR-019-A3).
package actionstore

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

var errTODO = errors.New("actionstore: not built yet")

// Store reads and writes in the caller's transaction.
type Store struct {
	Steps func(body json.RawMessage) map[string][]string
}

// Locked is a type whose row the transaction holds.
type Locked struct{}

// Input is a publish.
type Input struct {
	Document []byte
	By       uuid.UUID
	Trial    bool
}

// Published is what a publish answers.
type Published struct{ Report Report }

// Report lists workflow versions.
type Report struct {
	Workflows []Usage
	Total     int
}

// Usage is one workflow version.
type Usage struct {
	Key           string
	Version       int
	Current       bool
	ActionVersion int
	Steps         []string
}

// Lock is not built yet.
func (Store) Lock(context.Context, pgx.Tx, string) (*Locked, error) { return nil, errTODO }

// Publish is not built yet.
func (Store) Publish(context.Context, pgx.Tx, *Locked, Input) (*Published, error) {
	return nil, errTODO
}
