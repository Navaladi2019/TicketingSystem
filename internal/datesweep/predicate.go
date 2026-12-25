// Package datesweep holds the date-trigger sweep's shared SQL (ADR-019 D11,
// annex section 2). Its first member is the one test for a dead chain, which
// two readers use and nothing else may restate:
//
//   - the restart route (POST /api/v1/workflows/date-sweep:restart, nava_app,
//     under the head lock), allowed only while the chain is dead;
//   - the chain-dead alert (nava-purge, as nava_purge, every tenant).
//
// The nava_purge SELECT policy on date_sweep_head is the same predicate
// (migration 20261218140000); internal/db/catalog pins its deparsed form,
// DeadPolicyQual (through the leaf package deadchain), so the alert fires exactly when a restart is allowed.
package datesweep

import "github.com/Navaladi2019/TicketingSystem/internal/datesweep/deadchain"

// DeadAfter is how overdue the next run must be before the chain is dead
// (annex 2, Alerts: more than 10 minutes).
const DeadAfter = deadchain.After

// DeadPredicate is the dead-chain test on a date_sweep_head row. A head with
// no next_at (the chain ended) does not match: NULL is not less than now.
const DeadPredicate = deadchain.Predicate

// DeadPolicyQual is DeadPredicate as PostgreSQL deparses it into
// pg_policies.qual, for the date_sweep_head_purge_select policy.
const DeadPolicyQual = deadchain.PolicyQual
