// Package deadchain is the one test for a dead date-sweep chain (ADR-019 D11,
// annex section 2). It imports nothing, so internal/db/catalog can pin the
// policy without importing the sweep and its dependencies (TICK-1577).
// Package datesweep re-exports these as DeadAfter, DeadPredicate and
// DeadPolicyQual.
package deadchain

import "time"

// After is how overdue the next run must be before the chain is dead
// (annex 2, Alerts: more than 10 minutes).
const After = 10 * time.Minute

// Predicate is the dead-chain test on a date_sweep_head row. A head with no
// next_at (the chain ended) does not match: NULL is not less than now.
const Predicate = "next_at < now() - interval '10 minutes'"

// PolicyQual is Predicate as PostgreSQL deparses it into pg_policies.qual,
// for the date_sweep_head_purge_select policy.
const PolicyQual = "(next_at < (now() - '00:10:00'::interval))"
