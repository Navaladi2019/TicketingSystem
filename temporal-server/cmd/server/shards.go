package main

import (
	"errors"
	"fmt"

	"go.temporal.io/server/common/config"
)

// minHistoryShards is the fewest history shards a server outside development
// and compose may start with (ADR-020 D1, D4).
const minHistoryShards = 512

// checkPersistence refuses to start on too few history shards or without a
// connection limit on either store. It must run before temporal.NewServer,
// which already writes the shard number into a new database for good.
func checkPersistence(env string, cfg *config.Config) error {
	p := cfg.Persistence
	err := errors.Join(
		checkShardMinimum(env, p.NumHistoryShards),
		checkMaxConns("default", p.DefaultStore, p),
		checkMaxConns("visibility", p.VisibilityStore, p),
	)
	if err != nil {
		return fmt.Errorf("refusing to start: %w", err)
	}
	return nil
}

func checkShardMinimum(env string, shards int32) error {
	if env == "development" || env == "compose" || shards >= minHistoryShards {
		return nil
	}
	return fmt.Errorf("persistence.numHistoryShards is %d: environment %q needs at least %d, and the number can't be changed after the first start",
		shards, env, minHistoryShards)
}

// checkMaxConns requires a connection limit (ADR-020 D6). The server itself
// accepts 0, which a missing environment variable reads as, and means no limit.
func checkMaxConns(role, store string, p config.Persistence) error {
	ds, ok := p.DataStores[store]
	if !ok || ds.SQL == nil {
		return fmt.Errorf("the %s store %q has no SQL settings", role, store)
	}
	if ds.SQL.MaxConns < 1 {
		return fmt.Errorf("maxConns of the %s store %q is %d: it must be set to 1 or more", role, store, ds.SQL.MaxConns)
	}
	return nil
}

// checkStoredShards compares the configured number with the one
// temporal.NewServer read back from the database (ADR-020 D5). Temporal itself
// only logs a warning and runs with the stored one.
func checkStoredShards(configured, stored int32) error {
	if configured == stored {
		return nil
	}
	return fmt.Errorf("refusing to start: persistence.numHistoryShards is %d, but this database was created with %d, which can't be changed",
		configured, stored)
}
