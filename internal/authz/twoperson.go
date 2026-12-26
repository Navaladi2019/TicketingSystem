package authz

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
)

// The two-person rule (ADR-012-A1 A1-7, A1-8; TICK-1420). While
// tenants.access_two_person is on, a widening access version is published only
// by approving a change request that another admin filed. This file holds the
// gate publishRaw runs, the checks on the approver, and the audit entries of a
// request. changerequest.go has the operations.

// SecondApprovalError is ErrSecondApprovalRequired with the reasons the change
// is widening.
type SecondApprovalError struct{ Reasons []ChangeReason }

func (e *SecondApprovalError) Error() string { return ErrSecondApprovalRequired.Error() }

// Unwrap makes errors.Is(err, ErrSecondApprovalRequired) hold.
func (e *SecondApprovalError) Unwrap() error { return ErrSecondApprovalRequired }

const twoPersonSQL = `SELECT access_two_person FROM tenants WHERE id = $1`

// twoPersonOn is the tenant's two-person setting, read in tx.
func twoPersonOn(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) (on bool, err error) {
	if err := tx.QueryRow(ctx, twoPersonSQL, tenant).Scan(&on); err != nil {
		return false, fmt.Errorf("authz: read access_two_person: %w", err)
	}
	return on, nil
}

// approval says that a publication applies an approved change request. Only
// approveACL makes one (arch_test.go), and the gate does not take its word for
// it: see verify.
type approval struct {
	request uuid.UUID
	// createdEntry is the audit entry of the request's filing, the cause of
	// the publish entry.
	createdEntry uuid.UUID
}

const approvedSQL = `
SELECT EXISTS (
    SELECT 1 FROM access_change_request
    WHERE tenant_id = $1 AND id = $2 AND kind = 'acl' AND state = 'approved' AND decided_at = now() AND decided_by = $3
      AND definition_id = $4 AND base_acl_version = $5::integer AND applied_version = $5::integer + 1
      AND rules::text = $6::text AND masks::text = $7::text)`

// verify reads that the request was approved in this transaction, by the
// publisher, for exactly this publication: definition, version and bytes.
func (a *approval) verify(ctx context.Context, tx pgx.Tx, p publication) error {
	var ok bool
	if err := tx.QueryRow(ctx, approvedSQL, p.tenant, a.request, p.by.Principal, p.def, p.expected, string(p.rules), string(p.masks)).Scan(&ok); err != nil {
		return fmt.Errorf("authz: read approved change request: %w", err)
	}
	if !ok {
		return fmt.Errorf("%w: change request %s does not approve this version", ErrSecondApprovalRequired, a.request)
	}
	return nil
}

// gate is the two-person rule on one publication (A1-7), under the
// definition's lock: a widening version above 1 needs an approval while the
// tenant's setting is on. cur is the newest version, nil for none.
func gate(ctx context.Context, tx pgx.Tx, p publication, cur, next *Published) error {
	if p.approval != nil {
		return p.approval.verify(ctx, tx, p)
	}
	if cur == nil {
		return nil
	}
	change := ClassifyChange(cur.prepared(0), next.prepared(p.format))
	if change.Kind == ChangeNarrowing {
		return nil
	}
	on, err := twoPersonOn(ctx, tx, p.tenant)
	if err != nil {
		return err
	}
	if on {
		return &SecondApprovalError{Reasons: change.Reasons}
	}
	return nil
}

// requireAdmin is RequireTenantAdminTx for by's principal, with the groups it
// has in tx. A system actor is refused.
func requireAdmin(ctx context.Context, tx pgx.Tx, by Publisher) error {
	if by.Principal == nil {
		return ErrForbidden
	}
	p, found, err := PrincipalOf(ctx, tx, *by.Principal)
	if err != nil {
		return err
	}
	if !found {
		return ErrForbidden
	}
	return RequireTenantAdminTx(ctx, tx, p)
}

// userKind is principals.kind of a person; the other kind is integration.
const userKind = "user"

const principalKindSQL = `SELECT kind FROM principals WHERE tenant_id = $1 AND id = $2`

// requireUser refuses a requester that is not a person.
func requireUser(ctx context.Context, tx pgx.Tx, tenant, principal uuid.UUID) error {
	var kind string
	if err := tx.QueryRow(ctx, principalKindSQL, tenant, principal).Scan(&kind); err != nil {
		return fmt.Errorf("authz: read requester: %w", err)
	}
	if kind != userKind {
		return ErrRequesterNotUser
	}
	return nil
}

// separationSQL reads the approver $3 and the requester of request $2, and
// whether the approver was an admin before the request was filed: NULL when
// the membership has no time.
const separationSQL = `
SELECT a.kind, a.email, a.federated_links, q.kind, q.email, q.federated_links,
       (SELECT gm.added_at < r.created_at
        FROM tenant_admin_group ag
        JOIN group_members gm ON gm.tenant_id = ag.tenant_id AND gm.group_id = ag.group_id
        WHERE ag.tenant_id = r.tenant_id AND gm.principal_id = a.id)
FROM access_change_request r
JOIN principals q ON q.tenant_id = r.tenant_id AND q.id = r.requested_by
JOIN principals a ON a.tenant_id = r.tenant_id AND a.id = $3
WHERE r.tenant_id = $1 AND r.id = $2`

// checkApprover is who may approve r (A1-8): an admin who is a user, is on a
// first-party client, is not the requester, and does not look like the
// requester's second account. The client matters because a script on a host
// application's page can read the signed-in person's token (AR-TICK-792-01), so
// an approval through one does not show that a second person agreed.
func checkApprover(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, r *ChangeRequest, by Publisher) error {
	if by.Principal == nil || by.Source != audit.SourceUser {
		return ErrApproverNotUser
	}
	if _, embedded := embedding.FromContext(ctx); embedded {
		return ErrApproverClient
	}
	if err := requireAdmin(ctx, tx, by); err != nil {
		return err
	}
	var (
		kind, requesterKind   string
		email, requesterEmail *string
		links, requesterLinks []byte
		adminBefore           *bool
	)
	if err := tx.QueryRow(ctx, separationSQL, tenant, r.ID, *by.Principal).Scan(&kind, &email, &links, &requesterKind, &requesterEmail, &requesterLinks, &adminBefore); err != nil {
		return fmt.Errorf("authz: read approver: %w", err)
	}
	if kind != userKind {
		return ErrApproverNotUser
	}
	if *by.Principal == r.RequestedBy {
		return ErrApproverIsRequester
	}
	if requesterKind != userKind {
		return fmt.Errorf("%w: the requester is not a person", ErrApproverNotSeparate)
	}
	if adminBefore == nil || !*adminBefore {
		return fmt.Errorf("%w: admin membership is not older than the request", ErrApproverNotSeparate)
	}
	if sharedEmail(email, requesterEmail) {
		return fmt.Errorf("%w: same or unknown email address", ErrApproverNotSeparate)
	}
	shared, err := sharedLink(links, requesterLinks)
	if err != nil {
		return err
	}
	if shared {
		return fmt.Errorf("%w: same federated identity", ErrApproverNotSeparate)
	}
	return nil
}

// sharedEmail reports whether two principals may have one email address,
// compared without case and surrounding space. It fails closed: a missing or
// blank address may hide a shared one (ADR-012-E1).
func sharedEmail(a, b *string) bool {
	if a == nil || b == nil {
		return true
	}
	x, y := strings.ToLower(strings.TrimSpace(*a)), strings.ToLower(strings.TrimSpace(*b))
	return x == "" || y == "" || x == y
}

// sharedLink reports whether two principals.federated_links values have an
// upstream identity (provider and user id) in common. It fails closed: NULL
// (never synced) and a link of the same provider with no user id (groupsync's
// marker for a provider the tenant does not bind) may hide a shared one.
func sharedLink(a, b []byte) (bool, error) {
	if a == nil || b == nil {
		return true, nil
	}
	type link struct {
		Provider string `json:"identityProvider"`
		UserID   string `json:"userId"`
	}
	var as, bs []link
	if err := errors.Join(json.Unmarshal(a, &as), json.Unmarshal(b, &bs)); err != nil {
		return false, fmt.Errorf("authz: decode federated links: %w", err)
	}
	for _, x := range as {
		for _, y := range bs {
			if x.Provider == y.Provider && (x.UserID == y.UserID || x.UserID == "" || y.UserID == "") {
				return true, nil
			}
		}
	}
	return false, nil
}

// createdEntrySQL finds the entry CreateChangeRequest wrote: it has the
// request's created_at, the time of their transaction, so the probe reads one
// partition of audit_log through audit_log_subject.
const createdEntrySQL = `
SELECT id FROM audit_log
WHERE tenant_id = $1 AND subject_type = $2 AND subject_id = $3 AND occurred_at = $4 AND action = $5`

func createdEntry(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, r *ChangeRequest) (id uuid.UUID, err error) {
	if err := tx.QueryRow(ctx, createdEntrySQL, tenant, string(audit.SubjectAccessChangeRequest), r.ID, r.CreatedAt, string(audit.ActionCreate)).Scan(&id); err != nil {
		return uuid.Nil, fmt.Errorf("authz: read the change request's audit entry: %w", err)
	}
	return id, nil
}

// requestDoc is a request as its audit entries hold it.
type requestDoc struct {
	Kind           ChangeRequestKind  `json:"kind"`
	DefinitionID   *uuid.UUID         `json:"definition_id,omitempty"`
	BaseVersion    *int               `json:"base_acl_version,omitempty"`
	Rules          json.RawMessage    `json:"rules,omitempty"`
	Masks          json.RawMessage    `json:"masks,omitempty"`
	SettingValue   *bool              `json:"setting_value,omitempty"`
	Reasons        []ChangeReason     `json:"reasons"`
	RequestedBy    uuid.UUID          `json:"requested_by"`
	ExpiresAt      time.Time          `json:"expires_at"`
	State          ChangeRequestState `json:"state"`
	DecidedBy      *uuid.UUID         `json:"decided_by,omitempty"`
	AppliedVersion *int               `json:"applied_version,omitempty"`
}

func (r *ChangeRequest) doc() requestDoc {
	return requestDoc{
		Kind: r.Kind, DefinitionID: r.DefinitionID, BaseVersion: r.BaseVersion, Rules: r.RulesJSON, Masks: r.MasksJSON,
		SettingValue: r.SettingValue, Reasons: r.Reasons, RequestedBy: r.RequestedBy, ExpiresAt: r.ExpiresAt.UTC(),
		State: r.State, DecidedBy: r.DecidedBy, AppliedVersion: r.AppliedVersion,
	}
}

// auditRequest writes the request's entry: before is nil when it is filed.
func auditRequest(ctx context.Context, tx pgx.Tx, before, after *ChangeRequest, by Publisher) error {
	e := configEntry{action: audit.ActionCreate, subject: audit.SubjectAccessChangeRequest, id: after.ID, after: after.doc()}
	if before != nil {
		e.action, e.before = audit.ActionStateChange, before.doc()
	}
	return appendConfigEntry(ctx, tx, e, by)
}

// configEntry is a config audit entry with no versions. Its diff is from
// before (nil for none) to after.
type configEntry struct {
	action        audit.Action
	subject       audit.SubjectType
	id            uuid.UUID
	before, after any
	cause         *uuid.UUID
}

func appendConfigEntry(ctx context.Context, tx pgx.Tx, c configEntry, by Publisher) error {
	var before json.RawMessage
	var err error
	if c.before != nil {
		if before, err = json.Marshal(c.before); err != nil {
			return fmt.Errorf("authz: encode %s: %w", c.subject, err)
		}
	}
	after, err := json.Marshal(c.after)
	if err != nil {
		return fmt.Errorf("authz: encode %s: %w", c.subject, err)
	}
	diff, err := jsondiff.Diff(before, after)
	if err != nil {
		return fmt.Errorf("authz: diff %s: %w", c.subject, err)
	}
	sum := sha256.Sum256(after)
	e := audit.Entry{
		Domain: audit.DomainConfig, Action: c.action, SubjectType: c.subject, SubjectID: c.id,
		Actor: by.actor(), Source: by.Source, CausationID: c.cause, ContentSHA256: &sum, Diff: diff,
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("authz: audit %s: %w", c.subject, err)
	}
	return nil
}
