package externalaccess

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/sharedissuer"
)

var (
	// ErrUnknownTenant means there is no such tenant, or its setup was
	// cancelled.
	ErrUnknownTenant = errors.New("externalaccess: unknown tenant")
	// ErrSharedIssuer means the connection would let in people of any
	// organisation its issuer serves (ADR-017-E3 E3-8).
	ErrSharedIssuer = errors.New("externalaccess: shared issuer")
	// ErrConnectionInUse means the issuer or the client id of a connection
	// someone has signed in through would change.
	ErrConnectionInUse = errors.New("externalaccess: connection in use")
	// ErrConnectionExists means the tenant has another connection with the same
	// customer company, issuer and client id.
	ErrConnectionExists = errors.New("externalaccess: connection exists")
	// ErrConnectionAlreadyEnabled means the customer company has another
	// enabled connection.
	ErrConnectionAlreadyEnabled = errors.New("externalaccess: customer has an enabled connection")
)

// The limits external_connection's checks set, in characters.
const (
	maxLabelRunes    = 60
	maxIssuerRunes   = 500
	maxClientIDRunes = 500
)

var secretRefPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)

// ConnectionInput is the body of a connection's POST and PUT.
type ConnectionInput struct {
	Label           string
	CustomerID      *uuid.UUID // nil for the tenant's own sign-in
	Issuer          string     // exactly as sent
	ClientID        string
	ClientSecretRef *string // the secret's name, never the secret
	Listed          bool
	Enabled         bool
	SSOOnly         bool
	AdmitsNewPeople *bool // set exactly when CustomerID is nil
}

// Connection links a tenant's support page to one company's sign-in system.
type Connection struct {
	ID uuid.UUID
	ConnectionInput
	Version   int64
	CreatedAt time.Time
}

// ConnectionSummary is what the tenant's administrator sees of a connection.
type ConnectionSummary struct {
	ID              uuid.UUID
	Label           string
	CustomerID      *uuid.UUID
	Listed          bool
	Enabled         bool
	SSOOnly         bool
	AdmitsNewPeople *bool
}

// DecodeConnection reads the operator's document and the tenant it names. It
// checks everything that needs no database and no name lookup. A refusal is an
// *InvalidError.
func DecodeConnection(raw json.RawMessage) (uuid.UUID, ConnectionInput, error) {
	in := ConnectionInput{Enabled: true}
	var tenant uuid.UUID
	d := &decoder{}
	m := d.object(raw, "", "tenant_id", "label", "customer_id", "issuer", "client_id", "client_secret_ref",
		"listed", "enabled", "sso_only", "admits_new_people")
	if len(d.problems) > 0 {
		return uuid.Nil, ConnectionInput{}, &InvalidError{Problems: d.problems}
	}
	present := func(name string) bool { v, ok := m[name]; return ok && string(v) != "null" }
	if !present("tenant_id") {
		d.bad("/tenant_id", "required")
	} else if id := d.id(m["tenant_id"], "/tenant_id"); id != nil {
		tenant = *id
	}
	if d.text(m, "label", "", maxLabelRunes, false, &in.Label); in.Label == "" && !d.has("/label") {
		d.bad("/label", "required")
	}
	if present("customer_id") {
		in.CustomerID = d.id(m["customer_id"], "/customer_id")
	}
	d.exact(m, "issuer", maxIssuerRunes, &in.Issuer)
	d.exact(m, "client_id", maxClientIDRunes, &in.ClientID)
	if present("client_secret_ref") {
		var ref string
		if d.value(m, "client_secret_ref", "", &ref) {
			if !secretRefPattern.MatchString(ref) {
				d.bad("/client_secret_ref", "name")
			}
			in.ClientSecretRef = &ref
		}
	}
	d.value(m, "listed", "", &in.Listed)
	d.value(m, "enabled", "", &in.Enabled)
	d.value(m, "sso_only", "", &in.SSOOnly)
	if present("admits_new_people") {
		var yes bool
		if d.value(m, "admits_new_people", "", &yes) {
			in.AdmitsNewPeople = &yes
		}
	}
	switch {
	case d.has("/customer_id"): // whether there is one is not known
	case in.CustomerID == nil:
		if in.SSOOnly {
			d.bad("/sso_only", "customer_required")
		}
		if in.AdmitsNewPeople == nil && !d.has("/admits_new_people") {
			d.bad("/admits_new_people", "required")
		}
	default:
		if in.Listed {
			d.bad("/listed", "customer_not_allowed")
		}
		if in.AdmitsNewPeople != nil {
			d.bad("/admits_new_people", "customer_not_allowed")
		}
	}
	if len(d.problems) > 0 {
		slices.SortFunc(d.problems, compareProblems)
		return uuid.Nil, ConnectionInput{}, &InvalidError{Problems: d.problems}
	}
	return tenant, in, nil
}

func (d *decoder) has(pointer string) bool {
	return slices.ContainsFunc(d.problems, func(p Problem) bool { return p.Pointer == pointer })
}

// exact reads a required text that is stored as sent. The other company's
// system compares it character by character, so it is refused, not repaired.
func (d *decoder) exact(m map[string]json.RawMessage, name string, maxRunes int, to *string) {
	at := "/" + name
	if _, ok := m[name]; !ok {
		d.bad(at, "required")
		return
	}
	if !d.value(m, name, "", to) {
		return
	}
	switch {
	case *to == "":
		d.bad(at, "required")
	case utf8.RuneCountInString(*to) > maxRunes:
		d.bad(at, "max_length")
	case !plainText(*to, false):
		d.bad(at, "characters")
	}
}

// admitsStrangers reports whether the issuer serves many organisations and
// nothing would keep the others out (ADR-017-E3 E3-8): the tenant's own
// sign-in admits new people, or no claim tells a customer company's accounts
// from the rest.
func (in ConnectionInput) admitsStrangers() bool {
	claim, shared := sharedissuer.Lookup(in.Issuer)
	if !shared {
		return false
	}
	if in.CustomerID != nil {
		return claim == ""
	}
	return *in.AdmitsNewPeople
}

func equal[T comparable](a, b *T) bool { return a == b || a != nil && b != nil && *a == *b }

func (in ConnectionInput) sameKey(o ConnectionInput) bool {
	return equal(in.CustomerID, o.CustomerID) && in.Issuer == o.Issuer && in.ClientID == o.ClientID
}

func (in ConnectionInput) same(o ConnectionInput) bool {
	return in.sameKey(o) && in.Label == o.Label && equal(in.ClientSecretRef, o.ClientSecretRef) && in.Listed == o.Listed &&
		in.Enabled == o.Enabled && in.SSOOnly == o.SSOOnly && equal(in.AdmitsNewPeople, o.AdmitsNewPeople)
}

// clash is the 409 of in beside the tenant's other connections: all of them
// but the one with id self.
func (in ConnectionInput) clash(all []Connection, self uuid.UUID) error {
	var second error
	for _, c := range all {
		switch {
		case c.ID == self:
		case in.sameKey(c.ConnectionInput):
			return ErrConnectionExists
		case in.Enabled && c.Enabled && in.CustomerID != nil && equal(in.CustomerID, c.CustomerID):
			second = ErrConnectionAlreadyEnabled
		}
	}
	return second
}

// ListConnections returns every connection of the tenant, the oldest first, to
// the operator.
func ListConnections(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]Connection, error) {
	if err := tenantExists(ctx, tx, `SELECT 1 FROM tenants WHERE id = $1`, tenant); err != nil {
		return nil, err
	}
	return readConnections(ctx, tx, tenant)
}

func tenantExists(ctx context.Context, tx pgx.Tx, sql string, tenant uuid.UUID) error {
	var one int
	err := tx.QueryRow(ctx, sql, tenant).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrUnknownTenant
	}
	if err != nil {
		return fmt.Errorf("externalaccess: read tenant: %w", err)
	}
	return nil
}

func readConnections(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]Connection, error) {
	rows, err := tx.Query(ctx, `SELECT id, label, customer_id, issuer, client_id, client_secret_ref, listed, enabled, sso_only, admits_new_people, version, created_at
		FROM external_connection WHERE tenant_id = $1 ORDER BY created_at, id`, tenant)
	if err != nil {
		return nil, fmt.Errorf("externalaccess: read connections: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Connection, error) {
		var c Connection
		err := row.Scan(&c.ID, &c.Label, &c.CustomerID, &c.Issuer, &c.ClientID, &c.ClientSecretRef, &c.Listed, &c.Enabled, &c.SSOOnly, &c.AdmitsNewPeople, &c.Version, &c.CreatedAt)
		c.CreatedAt = c.CreatedAt.UTC()
		return c, err
	})
	if err != nil {
		return nil, fmt.Errorf("externalaccess: read connections: %w", err)
	}
	return out, nil
}

// SummarizeConnections returns every connection of the tenant, the oldest
// first, to its administrator. nava_app cannot read the other columns, nor
// created_at: the ids CreateConnection gives are in the order of creation
// (UUIDv7), so ordering by id gives the operator's order.
func SummarizeConnections(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]ConnectionSummary, error) {
	rows, err := tx.Query(ctx, `SELECT id, label, customer_id, listed, enabled, sso_only, admits_new_people
		FROM external_connection WHERE tenant_id = $1 ORDER BY id`, tenant)
	if err != nil {
		return nil, fmt.Errorf("externalaccess: read connections: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[ConnectionSummary])
	if err != nil {
		return nil, fmt.Errorf("externalaccess: read connections: %w", err)
	}
	return out, nil
}

// lockConnections takes the tenant's outside-access lock (ADR-017-E3 E3-6) and
// then reads its connections. An abandoned tenant reads as unknown.
func lockConnections(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]Connection, error) {
	if err := Lock(ctx, tx, tenant); err != nil {
		return nil, err
	}
	if err := tenantExists(ctx, tx, `SELECT 1 FROM tenants WHERE id = $1 AND state <> 'abandoned'`, tenant); err != nil {
		return nil, err
	}
	return readConnections(ctx, tx, tenant)
}

// CreateConnection adds a connection. created is false, and nothing is
// written, when the tenant has it already, every value equal. The caller has
// checked the issuer's address. operator is the caller's subject.
func CreateConnection(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, operator string, in ConnectionInput) (c Connection, created bool, err error) {
	all, err := lockConnections(ctx, tx, tenant)
	if err != nil {
		return Connection{}, false, err
	}
	for _, have := range all {
		if have.same(in) {
			return have, false, nil
		}
	}
	refused := in.clash(all, uuid.Nil)
	if in.admitsStrangers() {
		refused = ErrSharedIssuer
	}
	known := in.CustomerID == nil || slices.ContainsFunc(all, func(c Connection) bool { return equal(c.CustomerID, in.CustomerID) })
	if refused != nil && known {
		return Connection{}, false, refused
	}
	// nava_onboard cannot read external_customer, so the foreign key says
	// whether the customer is this tenant's. That answer comes before refused,
	// and an error undoes the insert.
	id, err := uuid.NewV7()
	if err != nil {
		return Connection{}, false, fmt.Errorf("externalaccess: connection id: %w", err)
	}
	c = Connection{ID: id, ConnectionInput: in, Version: 1}
	err = tx.QueryRow(ctx, `INSERT INTO external_connection (tenant_id, id, label, customer_id, issuer, client_id, client_secret_ref, listed, enabled, sso_only, admits_new_people)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11) RETURNING created_at`,
		tenant, id, in.Label, in.CustomerID, in.Issuer, in.ClientID, in.ClientSecretRef, in.Listed, in.Enabled, in.SSOOnly, in.AdmitsNewPeople).Scan(&c.CreatedAt)
	if pe, ok := errors.AsType[*pgconn.PgError](err); ok && pe.ConstraintName == "external_connection_customer_fkey" {
		return Connection{}, false, refuse("/customer_id", "unknown")
	}
	if err != nil {
		return Connection{}, false, fmt.Errorf("externalaccess: add connection: %w", err)
	}
	if refused != nil {
		return Connection{}, false, refused
	}
	c.CreatedAt = c.CreatedAt.UTC()
	return c, true, change{
		action: audit.ActionCreate, subject: audit.SubjectExternalConnection, id: id, operator: operator,
		before: struct{}{}, after: in.auditDoc(in.ClientSecretRef != nil), versionAfter: &c.Version,
	}.append(ctx, tx)
}

// PutConnection replaces a connection. An unchanged one is returned as it is,
// and changed is false. badIssuer is the refusal of the issuer's address, if
// any; it counts only when the issuer changes, so a connection made earlier
// can be disabled while its company's name does not resolve.
func PutConnection(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, operator string, id uuid.UUID, in ConnectionInput, match Match, badIssuer error) (c Connection, changed bool, err error) {
	all, err := lockConnections(ctx, tx, tenant)
	at := slices.IndexFunc(all, func(c Connection) bool { return c.ID == id })
	switch {
	case (errors.Is(err, ErrUnknownTenant) || err == nil && at < 0) && badIssuer != nil:
		return Connection{}, false, badIssuer
	case err != nil:
		return Connection{}, false, err
	case at < 0:
		return Connection{}, false, ErrNotFound
	}
	c = all[at]
	if !equal(c.CustomerID, in.CustomerID) {
		return Connection{}, false, refuse("/customer_id", "immutable")
	}
	if badIssuer != nil && c.Issuer != in.Issuer {
		return Connection{}, false, badIssuer
	}
	if err := match.check(c.Version); err != nil {
		return Connection{}, false, err
	}
	if c.same(in) {
		return c, false, nil
	}
	// Nobody signs in through a disabled connection, so one whose issuer joined
	// the shared list later can always be switched off (ADR-017-E5 E5-4).
	if in.Enabled && in.admitsStrangers() {
		return Connection{}, false, ErrSharedIssuer
	}
	if !c.sameKey(in) {
		var used bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM external_identity WHERE tenant_id = $1 AND connection_id = $2)`, tenant, id).Scan(&used); err != nil {
			return Connection{}, false, fmt.Errorf("externalaccess: read connection's use: %w", err)
		}
		if used {
			return Connection{}, false, ErrConnectionInUse
		}
	}
	if err := in.clash(all, id); err != nil {
		return Connection{}, false, err
	}
	before, from := c.ConnectionInput, c.Version
	c.ConnectionInput = in
	c.Version++
	if _, err := tx.Exec(ctx, `UPDATE external_connection SET label = $3, issuer = $4, client_id = $5, client_secret_ref = $6, listed = $7, enabled = $8, sso_only = $9,
		admits_new_people = $10, version = $11 WHERE tenant_id = $1 AND id = $2`,
		tenant, id, in.Label, in.Issuer, in.ClientID, in.ClientSecretRef, in.Listed, in.Enabled, in.SSOOnly, in.AdmitsNewPeople, c.Version); err != nil {
		return Connection{}, false, fmt.Errorf("externalaccess: set connection: %w", err)
	}
	return c, true, change{
		action: audit.ActionUpdate, subject: audit.SubjectExternalConnection, id: id, operator: operator,
		before: before.auditDoc(false), after: in.auditDoc(!equal(before.ClientSecretRef, in.ClientSecretRef)),
		versionBefore: &from, versionAfter: &c.Version,
	}.append(ctx, tx)
}

// connectionDoc is what the audit log holds of a connection. The secret's name
// is not in it, only that it changed.
type connectionDoc struct {
	Label           string     `json:"label"`
	CustomerID      *uuid.UUID `json:"customer_id"`
	Issuer          string     `json:"issuer"`
	ClientID        string     `json:"client_id"`
	Listed          bool       `json:"listed"`
	Enabled         bool       `json:"enabled"`
	SSOOnly         bool       `json:"sso_only"`
	AdmitsNewPeople *bool      `json:"admits_new_people"`
	SecretChanged   bool       `json:"client_secret_changed,omitempty"`
}

func (in ConnectionInput) auditDoc(secretChanged bool) connectionDoc {
	return connectionDoc{
		Label: in.Label, CustomerID: in.CustomerID, Issuer: in.Issuer, ClientID: in.ClientID, Listed: in.Listed,
		Enabled: in.Enabled, SSOOnly: in.SSOOnly, AdmitsNewPeople: in.AdmitsNewPeople, SecretChanged: secretChanged,
	}
}
