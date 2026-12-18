package tenancy

import "errors"

// ErrSnapshotFirstBatch is InTenantTx given both ReadOnlySnapshot and
// BeginInFirstBatch. The first batch sends its own BEGIN, which would drop
// the snapshot and the read-only mode, so the pair is refused before begin.
var ErrSnapshotFirstBatch = errors.New("tenancy: ReadOnlySnapshot cannot be combined with BeginInFirstBatch")

// snapshotBeginPrefix opens ReadOnlySnapshot's transaction: the same BEGIN
// round trip as beginSQL, with the isolation level and access mode on the
// BEGIN itself. The set_config that follows is the transaction's first
// statement, so it takes the snapshot every later statement reads.
const snapshotBeginPrefix = "BEGIN ISOLATION LEVEL REPEATABLE READ, READ ONLY; SELECT set_config('app.tenant_id', '"

// ReadOnlySnapshot makes InTenantTx open a REPEATABLE READ, READ ONLY
// transaction: every statement fn runs reads one snapshot, and any write
// fails (25006). The date sweep reads a field's index state and a page of its
// due records in one (ADR-019 annex 2, "The sweep's query"). It cannot be
// combined with BeginInFirstBatch: InTenantTx refuses the pair with
// ErrSnapshotFirstBatch.
func ReadOnlySnapshot() TxOption {
	return func(o *txOptions) { o.readOnlySnapshot = true }
}
