package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// TenantEntry is one platform_audit_log entry of a tenant as the operator's
// history shows it (ADR-016 D10). The state and reason members are read back
// from the entry's detail; a member is empty when the entry has none.
type TenantEntry struct {
	ID          uuid.UUID
	OccurredAt  time.Time
	Action      Action
	Actor       string
	BeforeState string
	AfterState  string
	ReasonCode  string
	Reference   string
}

// MaxTenantEntriesPage is the most entries ListTenantEntries returns.
const MaxTenantEntriesPage = 200

// ErrNoSuchEntry means the cursor entry is not an entry of the tenant.
var ErrNoSuchEntry = errors.New("platform audit: no such entry for this tenant")

// listTenantEntriesSQL reads one page, newest first. The log is global and
// nava_onboard sees every entry, so the subject type and key are always in
// the filter. $1 tenant key, $2 the cursor's occurred_at or NULL, $3 its id,
// $4 the row count.
const listTenantEntriesSQL = `
SELECT id, occurred_at, action, actor_system, detail::text
  FROM platform_audit_log
 WHERE subject_type = 'tenant' AND subject_key = $1
   AND ($2::timestamptz IS NULL OR (occurred_at, id) < ($2::timestamptz, $3::uuid))
 ORDER BY occurred_at DESC, id DESC
 LIMIT $4`

const tenantEntryCursorSQL = `
SELECT occurred_at FROM platform_audit_log
 WHERE id = $1 AND subject_type = 'tenant' AND subject_key = $2`

// ListTenantEntries returns up to limit entries of the tenant, newest first
// (occurred_at DESC, id DESC), after the entry `after` when it is not
// uuid.Nil, and whether more follow. An `after` that is not an entry of this
// tenant returns ErrNoSuchEntry. It only reads, inside tx, which must run as
// nava_onboard.
func ListTenantEntries(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, limit int, after uuid.UUID) (entries []TenantEntry, more bool, err error) {
	if limit < 1 || limit > MaxTenantEntriesPage {
		return nil, false, invalid("limit", "out of range")
	}
	key := tenant.String()
	var afterAt *time.Time
	var afterID any
	if after != uuid.Nil {
		var at time.Time
		if err := tx.QueryRow(ctx, tenantEntryCursorSQL, after, key).Scan(&at); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil, false, ErrNoSuchEntry
			}
			return nil, false, fmt.Errorf("platform audit: read cursor: %w", err)
		}
		afterAt, afterID = &at, after
	}
	rows, err := tx.Query(ctx, listTenantEntriesSQL, key, afterAt, afterID, limit+1)
	if err != nil {
		return nil, false, fmt.Errorf("platform audit: list tenant entries: %w", err)
	}
	defer rows.Close()
	entries = []TenantEntry{}
	for rows.Next() {
		var e TenantEntry
		var action string
		var detail *string
		if err := rows.Scan(&e.ID, &e.OccurredAt, &action, &e.Actor, &detail); err != nil {
			return nil, false, fmt.Errorf("platform audit: scan entry: %w", err)
		}
		e.Action = Action(action)
		if detail != nil {
			e.applyDetail([]byte(*detail))
		}
		entries = append(entries, e)
	}
	if err := rows.Err(); err != nil {
		return nil, false, fmt.Errorf("platform audit: list tenant entries: %w", err)
	}
	if len(entries) > limit {
		entries, more = entries[:limit], true
	}
	return entries, more, nil
}

// patchOp is one operation of a stored detail.
type patchOp struct {
	Op    string          `json:"op"`
	Path  string          `json:"path"`
	Value json.RawMessage `json:"value"`
}

// applyDetail fills the state and reason members from the stored detail, an
// RFC 6902 patch from the state before to the state after. A patch keeps no
// old value, so the state before is read from what a change can mean
// (ADR-016 D3 allows three): after suspended it was active; after active it
// was suspended when an operator gave a reason, else provisioning (the
// onboarding flow's activation); after abandoned (ADR-018) it was
// provisioning. Only a state_change has one. A detail that is not a patch of
// this shape leaves the members empty.
func (e *TenantEntry) applyDetail(detail []byte) {
	if len(detail) == 0 {
		return
	}
	var ops []patchOp
	if json.Unmarshal(detail, &ops) != nil {
		return
	}
	for _, op := range ops {
		if op.Op != "add" && op.Op != "replace" {
			continue
		}
		var target *string
		switch op.Path {
		case "/state":
			target = &e.AfterState
		case "/reason_code":
			target = &e.ReasonCode
		case "/reference":
			target = &e.Reference
		default:
			continue
		}
		var v string
		if json.Unmarshal(op.Value, &v) == nil {
			*target = v
		}
	}
	if e.Action != ActionStateChange {
		return
	}
	switch e.AfterState {
	case "suspended":
		e.BeforeState = "active"
	case "active":
		e.BeforeState = "provisioning"
		if e.ReasonCode != "" {
			e.BeforeState = "suspended"
		}
	case "abandoned":
		e.BeforeState = "provisioning"
	}
}
