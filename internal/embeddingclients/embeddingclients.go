// Package embeddingclients is the tenant's opt-in to a host app: it reads and
// writes embedding_client rows and audits each (ADR-007 D2, D13; ADR-007-A1
// D1-A1.7; TICK-815). A row is the tenant's enable, allowed browser origins,
// state and share of one registered client (embedding_client_registry).
//
// Every function takes the caller's transaction, opened by
// tenancy.InTenantTx, so row-level security scopes each query to the tenant
// of that transaction. Each query on embedding_client also names the tenant
// itself (AND tenant_id = $n), bound by the caller to the tenant of the
// validated token, so a row of another tenant reads as ErrNotFound even if
// RLS were off (TICK-1276, as the client gate does since TICK-1261). The registry is a platform table: its public columns
// are readable by nava_app, and only an active client may be enabled.
package embeddingclients

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
)

var (
	// ErrNotFound means the tenant has no row for the client.
	ErrNotFound = errors.New("embeddingclients: not found")
	// ErrNotRegistered means the client is not in the registry, or is retired.
	ErrNotRegistered = errors.New("embeddingclients: client not registered")
	// ErrNoActor means a write named no principal: created_by is never taken
	// from the request.
	ErrNoActor = errors.New("embeddingclients: write needs a principal")
)

// keyConstraint is the primary key of embedding_client (db/migrations).
const keyConstraint = "embedding_client_key"

// DefaultShare is the rate_limit_share of a new row (ADR-007 D6).
const DefaultShare = 0.50

// Limits on the allowed origins of one row.
const (
	MaxOrigins     = 20
	MaxOriginBytes = 255
)

// Store reads and writes embedding_client rows. It holds no state.
type Store struct{}

// Row is one tenant's opt-in to one host app.
type Row struct {
	ID             uuid.UUID
	ClientID       string
	AllowedOrigins []string
	State          string
	Share          float64
	Version        int64
	CreatedBy      uuid.UUID
	CreatedAt      time.Time
	UpdatedAt      time.Time
}

// PutInput is the input of Put. Share is nil to keep a row's current share
// (a new row takes DefaultShare). ExpectedVersions is the caller's If-Match;
// it is read only when the row exists.
type PutInput struct {
	TenantID         uuid.UUID
	ClientID         string
	AllowedOrigins   []string
	State            string
	Share            *float64
	By               uuid.UUID
	ExpectedVersions []int64
	// HaveIfMatch is false when the caller sent no usable If-Match.
	HaveIfMatch bool
}

// ErrIfMatchRequired means the row exists and the caller sent no If-Match.
var ErrIfMatchRequired = errors.New("embeddingclients: if-match required")

// ConflictError means the row is at version Current, not one the caller
// named. Nothing was written.
type ConflictError struct{ Current int64 }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("embeddingclients: row is at version %d", e.Current)
}

// Registered reports whether clientID is an active client of the registry.
func (Store) Registered(ctx context.Context, tx pgx.Tx, clientID string) (bool, error) {
	var state string
	err := tx.QueryRow(ctx, `SELECT state FROM embedding_client_registry WHERE client_id = $1`, clientID).Scan(&state)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("embeddingclients: read registry: %w", err)
	}
	return state == "active", nil
}

// selectRow reads one row: tenant $1, client $2.
const selectRow = `SELECT id, client_id, allowed_origins, state, rate_limit_share::float8, version, created_by, created_at, updated_at
FROM embedding_client WHERE tenant_id = $1 AND client_id = $2`

func scanRow(row pgx.Row) (*Row, error) {
	var r Row
	err := row.Scan(&r.ID, &r.ClientID, &r.AllowedOrigins, &r.State, &r.Share, &r.Version, &r.CreatedBy, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("embeddingclients: read row: %w", err)
	}
	return &r, nil
}

// Get returns tenant's row for clientID, or ErrNotFound. tenant is the
// tenant of the validated token, never a value from the request body. It does
// not consult the registry: a retired client's row reads as a row, and the
// caller decides what a retired client means (the GET route hides it).
func (Store) Get(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, clientID string) (*Row, error) {
	return scanRow(tx.QueryRow(ctx, selectRow, tenant, clientID))
}

// Read returns tenant's row for an active registry client and writes the
// read's audit entry (config / read, the row's version before and after, the
// hash of that version's content, no diff). A client that is retired or
// unknown, and one the tenant has no row for, are all ErrNotFound.
func (s Store) Read(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, clientID string, by uuid.UUID) (*Row, error) {
	if by == uuid.Nil {
		return nil, ErrNoActor
	}
	active, err := s.Registered(ctx, tx, clientID)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, ErrNotFound
	}
	r, err := s.Get(ctx, tx, tenant, clientID)
	if err != nil {
		return nil, err
	}
	if err := appendEntry(ctx, tx, audit.ActionRead, r, &r.Version, nil, by); err != nil {
		return nil, err
	}
	return r, nil
}

// Put creates or updates the tenant's row for the client and audits it, in
// the caller's transaction. The client must be an active registry client
// (ErrNotRegistered). A new row needs no If-Match; an existing one needs one
// that names its version (ErrIfMatchRequired, *ConflictError). created_by is
// the principal of the token, set on insert only. in.TenantID is the tenant
// of the token; every read and write of the row is scoped to it.
func (s Store) Put(ctx context.Context, tx pgx.Tx, in PutInput) (*Row, error) {
	if in.By == uuid.Nil {
		return nil, ErrNoActor
	}
	active, err := s.Registered(ctx, tx, in.ClientID)
	if err != nil {
		return nil, err
	}
	if !active {
		return nil, ErrNotRegistered
	}
	before, err := scanRow(tx.QueryRow(ctx, selectRow+` FOR UPDATE`, in.TenantID, in.ClientID))
	switch {
	case errors.Is(err, ErrNotFound):
		return s.create(ctx, tx, in)
	case err != nil:
		return nil, err
	}
	if !in.HaveIfMatch {
		return nil, ErrIfMatchRequired
	}
	ok := false
	for _, v := range in.ExpectedVersions {
		ok = ok || v == before.Version
	}
	if !ok {
		return nil, &ConflictError{Current: before.Version}
	}
	share := before.Share
	if in.Share != nil {
		share = *in.Share
	}
	// The row is locked and its version matched: the update cannot miss.
	if _, err := tx.Exec(ctx, `
UPDATE embedding_client
SET allowed_origins = $3, state = $4, rate_limit_share = $5, version = version + 1, updated_at = now()
WHERE tenant_id = $1 AND client_id = $2`, in.TenantID, in.ClientID, in.AllowedOrigins, in.State, share); err != nil {
		return nil, fmt.Errorf("embeddingclients: update row: %w", err)
	}
	after, err := s.Get(ctx, tx, in.TenantID, in.ClientID)
	if err != nil {
		return nil, err
	}
	if err := appendEntry(ctx, tx, audit.ActionUpdate, after, &before.Version, before, in.By); err != nil {
		return nil, err
	}
	return after, nil
}

func (s Store) create(ctx context.Context, tx pgx.Tx, in PutInput) (*Row, error) {
	share := DefaultShare
	if in.Share != nil {
		share = *in.Share
	}
	if _, err := tx.Exec(ctx, `
INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, rate_limit_share, created_by)
VALUES ($1, $2, $3, $4, $5, $6)`,
		in.TenantID, in.ClientID, in.AllowedOrigins, in.State, share, in.By); err != nil {
		// A concurrent first PUT committed the row between our read and this
		// insert: this caller holds no If-Match for it, so it is a 428, as for
		// a PUT that finds the row (numberformats does the same).
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == keyConstraint {
			return nil, ErrIfMatchRequired
		}
		return nil, fmt.Errorf("embeddingclients: insert row: %w", err)
	}
	r, err := s.Get(ctx, tx, in.TenantID, in.ClientID)
	if err != nil {
		return nil, err
	}
	if err := appendEntry(ctx, tx, audit.ActionCreate, r, nil, nil, in.By); err != nil {
		return nil, err
	}
	return r, nil
}

// document is the audited content of a row: what a tenant admin sets.
type document struct {
	AllowedOrigins []string `json:"allowed_origins"`
	State          string   `json:"state"`
	RateLimitShare float64  `json:"rate_limit_share"`
}

func (r *Row) document() (json.RawMessage, error) {
	origins := r.AllowedOrigins
	if origins == nil {
		origins = []string{}
	}
	return json.Marshal(document{origins, r.State, r.Share})
}

// appendEntry writes the config entry of a create, update or read of after.
// versionBefore is nil for a create. A read passes before nil and its own
// version: version before and after are both the version read, and the diff
// is empty. Actor and source come from the resolved principal (C12).
func appendEntry(ctx context.Context, tx pgx.Tx, action audit.Action, after *Row, versionBefore *int64, before *Row, by uuid.UUID) error {
	doc, err := after.document()
	if err != nil {
		return fmt.Errorf("embeddingclients: encode document: %w", err)
	}
	e := audit.Entry{
		Domain:        audit.DomainConfig,
		Action:        action,
		SubjectType:   audit.SubjectEmbeddingClient,
		SubjectID:     after.ID,
		VersionBefore: versionBefore,
		Actor:         audit.Actor{PrincipalID: &by},
		Source:        audit.SourceUser,
	}
	va := after.Version
	e.VersionAfter = &va
	sum := sha256.Sum256(doc)
	e.ContentSHA256 = &sum
	if action != audit.ActionRead {
		var beforeDoc json.RawMessage
		if before != nil {
			if beforeDoc, err = before.document(); err != nil {
				return fmt.Errorf("embeddingclients: encode document: %w", err)
			}
		}
		if e.Diff, err = jsondiff.Diff(beforeDoc, doc); err != nil {
			return fmt.Errorf("embeddingclients: diff document: %w", err)
		}
	}
	if rid := requestid.FromContext(ctx); rid != "" {
		e.RequestID = &rid
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("embeddingclients: audit %s: %w", action, err)
	}
	return nil
}

// ValidState reports whether s is a state a tenant admin may set.
func ValidState(s string) bool {
	for _, v := range embedding.States() {
		if v == s {
			return true
		}
	}
	return false
}

// ValidOrigin reports whether o is an allowed origin: exactly
// scheme://host[:port], lowercase, with no path, query, fragment, userinfo or
// wildcard. The scheme is https, except http for localhost when dev is set.
func ValidOrigin(o string, dev bool) bool {
	if o == "" || len(o) > MaxOriginBytes || o != strings.ToLower(o) || strings.ContainsAny(o, "*?#@ \t\r\n\\") {
		return false
	}
	u, err := url.Parse(o)
	if err != nil || u.Host == "" || u.Hostname() == "" || u.User != nil ||
		u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || u.ForceQuery {
		return false
	}
	// url.Parse accepts what it normalises; the origin must already be that
	// form, so a trailing slash or a stray colon is refused.
	if o != u.Scheme+"://"+u.Host || strings.HasSuffix(u.Host, ":") {
		return false
	}
	// A browser never sends a trailing dot or the scheme's default port in
	// Origin, so a stored origin with either would never match.
	if strings.HasSuffix(u.Hostname(), ".") {
		return false
	}
	if p := u.Port(); p != "" && (!validPort(p) || (u.Scheme == "https" && p == "443") || (u.Scheme == "http" && p == "80")) {
		return false
	}
	switch u.Scheme {
	case "https":
		return true
	case "http":
		return dev && u.Hostname() == "localhost"
	}
	return false
}

func validPort(p string) bool {
	if p == "" || len(p) > 5 || p[0] == '0' {
		return false
	}
	n := 0
	for _, c := range p {
		if c < '0' || c > '9' {
			return false
		}
		n = n*10 + int(c-'0')
	}
	return n >= 1 && n <= 65535
}
