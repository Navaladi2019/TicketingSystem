package catalog

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The functions below read and write tenant_adapter, a tenant's setting of one
// connector (ADR-023 D16). Each takes the caller's tenancy.InTenantTx and names
// that transaction's tenant in every statement, besides row-level security.
// Nothing is cached: a change applies to the next read, on every server.

var (
	// ErrUnknown means the catalogue has no connector with the key.
	ErrUnknown = errors.New("catalog: unknown connector")
	// ErrDisabled means the connector is off for the tenant.
	ErrDisabled = errors.New("catalog: connector is disabled")
	// ErrVersionUnsupported means the catalogue lacks the connector's version.
	ErrVersionUnsupported = errors.New("catalog: connector version is not supported")
	// ErrHostApp means the request came through a host app, which may not change
	// a connector.
	ErrHostApp = errors.New("catalog: a host app may not change a connector")
	// ErrNoActor means a write has no principal to name in its audit entry.
	ErrNoActor = errors.New("catalog: write needs a principal")
)

// ConflictError means the tenant's setting is at version Current, which the
// caller did not name. Nothing was written.
type ConflictError struct{ Current int64 }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("catalog: setting is at version %d", e.Current)
}

// Setting is a connector with the tenant's state.
type Setting struct {
	// Versions are the connector's descriptors, the oldest first.
	Versions []adapter.Descriptor
	Enabled  bool
	Pin      adapter.Pin
	// Version is the version of the tenant's row, 0 without one.
	Version int64
}

// Current is the descriptor that names the connector: the newest version that
// is not deprecated, or the newest when all are.
func (s Setting) Current() adapter.Descriptor { return current(s.Versions) }

func current(versions []adapter.Descriptor) adapter.Descriptor {
	for _, d := range slices.Backward(versions) {
		if !d.Deprecated {
			return d
		}
	}
	return versions[len(versions)-1]
}

func descriptors() []adapter.Descriptor {
	var out []adapter.Descriptor
	for _, a := range Webhooks() {
		out = append(out, a.Descriptor())
	}
	return out
}

// Has reports whether the catalogue has the connector in this version.
func Has(key string, version int) bool {
	_, ok := find(versionsOf(descriptors(), key), version)
	return ok
}

func versionsOf(list []adapter.Descriptor, key string) []adapter.Descriptor {
	var out []adapter.Descriptor
	for _, d := range list {
		if d.Key == key {
			out = append(out, d)
		}
	}
	slices.SortFunc(out, func(a, b adapter.Descriptor) int { return a.Version - b.Version })
	return out
}

func find(versions []adapter.Descriptor, version int) (adapter.Descriptor, bool) {
	i := slices.IndexFunc(versions, func(d adapter.Descriptor) bool { return d.Version == version })
	if i < 0 {
		return adapter.Descriptor{}, false
	}
	return versions[i], true
}

// unset is the state of a tenant that has no row.
func unset(versions []adapter.Descriptor) Setting {
	d := current(versions)
	return Setting{Versions: versions, Enabled: d.DefaultEnabled, Pin: adapter.Pin{Version: d.Version, Config: json.RawMessage(`{}`)}}
}

type row struct {
	id      uuid.UUID
	enabled bool
	pin     adapter.Pin
	version int64
}

func (r *row) setting(versions []adapter.Descriptor) Setting {
	return Setting{Versions: versions, Enabled: r.enabled, Pin: r.pin, Version: r.version}
}

const selectRow = `SELECT id, enabled, adapter_version, config, version FROM tenant_adapter WHERE tenant_id = $1 AND adapter_key = $2`

// readRow returns nil when the tenant has no row.
func readRow(ctx context.Context, tx pgx.Tx, sql string, tenant uuid.UUID, key string) (*row, error) {
	var r row
	err := tx.QueryRow(ctx, sql, tenant, key).Scan(&r.id, &r.enabled, &r.pin.Version, &r.pin.Config, &r.version)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("catalog: read tenant_adapter: %w", err)
	}
	return &r, nil
}

// Enabled returns the version and configuration of the connector that the
// tenant of tx uses, and whether it is on. It never writes. An unknown key, a
// stored version that the catalogue lacks and a failed query are errors, never
// "off".
func Enabled(ctx context.Context, tx pgx.Tx, key string) (adapter.Pin, bool, error) {
	return enabled(ctx, tx, descriptors(), key)
}

func enabled(ctx context.Context, tx pgx.Tx, list []adapter.Descriptor, key string) (adapter.Pin, bool, error) {
	_, s, _, err := read(ctx, tx, list, key)
	if err != nil {
		return adapter.Pin{}, false, err
	}
	return s.Pin, s.Enabled, nil
}

// read returns the tenant and its state for key; stored is false when that is
// the connector's default.
func read(ctx context.Context, tx pgx.Tx, list []adapter.Descriptor, key string) (tenant uuid.UUID, s Setting, stored bool, err error) {
	versions := versionsOf(list, key)
	if len(versions) == 0 {
		return uuid.Nil, Setting{}, false, ErrUnknown
	}
	if tenant, err = tenancy.TenantOf(ctx, tx); err != nil {
		return uuid.Nil, Setting{}, false, err
	}
	r, err := readRow(ctx, tx, selectRow, tenant, key)
	switch {
	case err != nil:
		return uuid.Nil, Setting{}, false, err
	case r == nil:
		return tenant, unset(versions), false, nil
	}
	if _, ok := find(versions, r.pin.Version); !ok {
		return uuid.Nil, Setting{}, false, fmt.Errorf("%w: %s version %d is stored", ErrVersionUnsupported, key, r.pin.Version)
	}
	return tenant, r.setting(versions), true, nil
}

// EnsurePinned stores the tenant's default for the connector when the tenant has
// no row, so that a later release cannot change the version it uses. It is
// called when an admin creates the first resource that uses the connector, and
// the audit entry names the principal of ctx. It returns ErrDisabled, and writes
// nothing, when the connector is off.
func EnsurePinned(ctx context.Context, tx pgx.Tx, key string) (adapter.Pin, error) {
	return ensurePinned(ctx, tx, descriptors(), key)
}

func ensurePinned(ctx context.Context, tx pgx.Tx, list []adapter.Descriptor, key string) (adapter.Pin, error) {
	tenant, s, stored, err := read(ctx, tx, list, key)
	switch {
	case err != nil:
		return adapter.Pin{}, err
	case !s.Enabled:
		return adapter.Pin{}, ErrDisabled
	case stored:
		return s.Pin, nil
	}
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return adapter.Pin{}, ErrNoActor
	}
	r, err := insert(ctx, tx, tenant, key, true, s.Pin)
	if err != nil {
		return adapter.Pin{}, err
	}
	if r != nil {
		if err := appendEntry(ctx, tx, audit.ActionCreate, nil, r, p.PrincipalID); err != nil {
			return adapter.Pin{}, err
		}
		return r.pin, nil
	}
	// Another transaction stored the row first.
	_, s, stored, err = read(ctx, tx, list, key)
	switch {
	case err != nil:
		return adapter.Pin{}, err
	case !stored:
		return adapter.Pin{}, errors.New("catalog: the row of a concurrent insert is not visible")
	case !s.Enabled:
		return adapter.Pin{}, ErrDisabled
	}
	return s.Pin, nil
}

// insert returns nil when the tenant already has a row.
func insert(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, key string, on bool, pin adapter.Pin) (*row, error) {
	r, err := readBack(tx.QueryRow(ctx, `
INSERT INTO tenant_adapter (tenant_id, adapter_key, enabled, adapter_version, config)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT (tenant_id, adapter_key) DO NOTHING
RETURNING id, enabled, adapter_version, config, version`, tenant, key, on, pin.Version, pin.Config))
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	return r, err
}

func readBack(from pgx.Row) (*row, error) {
	var r row
	if err := from.Scan(&r.id, &r.enabled, &r.pin.Version, &r.pin.Config, &r.version); err != nil {
		if refusesConfig(err) {
			return nil, &ConfigError{Fields: []FieldError{{Rule: "storage"}}}
		}
		return nil, fmt.Errorf("catalog: write tenant_adapter: %w", err)
	}
	return &r, nil
}

// refusesConfig reports that PostgreSQL cannot store the configuration: it is
// over the table's size limit, or has a value that jsonb lacks, such as U+0000.
func refusesConfig(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && (pg.ConstraintName == "tenant_adapter_config_check" || strings.HasPrefix(pg.Code, "22"))
}

// List returns every connector with the state of tx's tenant, sorted by key. A
// stored version that the catalogue lacks is returned as stored.
func List(ctx context.Context, tx pgx.Tx) ([]Setting, error) {
	return list(ctx, tx, descriptors())
}

func list(ctx context.Context, tx pgx.Tx, all []adapter.Descriptor) ([]Setting, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT adapter_key, id, enabled, adapter_version, config, version FROM tenant_adapter WHERE tenant_id = $1`, tenant)
	if err != nil {
		return nil, fmt.Errorf("catalog: list tenant_adapter: %w", err)
	}
	stored := map[string]*row{}
	var key string
	var r row
	if _, err := pgx.ForEachRow(rows, []any{&key, &r.id, &r.enabled, &r.pin.Version, &r.pin.Config, &r.version}, func() error {
		c := r
		c.pin.Config = slices.Clone(r.pin.Config)
		stored[key] = &c
		return nil
	}); err != nil {
		return nil, fmt.Errorf("catalog: list tenant_adapter: %w", err)
	}
	var keys []string
	for _, d := range all {
		keys = append(keys, d.Key)
	}
	slices.Sort(keys)
	var out []Setting
	for _, k := range slices.Compact(keys) {
		versions := versionsOf(all, k)
		if r := stored[k]; r != nil {
			out = append(out, r.setting(versions))
		} else {
			out = append(out, unset(versions))
		}
	}
	return out, nil
}

// PutInput is a tenant admin's change to one connector.
type PutInput struct {
	Key     string
	Enabled bool
	Pin     adapter.Pin
	// Match reports whether the caller's If-Match names this version of the
	// row; 0 is "no row".
	Match func(version int64) bool
	By    uuid.UUID
}

// Check refuses a change that the catalogue does not allow, before anything is
// read: ErrUnknown, ErrVersionUnsupported or a *ConfigError.
func (in PutInput) Check() error { return in.check(descriptors()) }

func (in PutInput) check(all []adapter.Descriptor) error {
	versions := versionsOf(all, in.Key)
	if len(versions) == 0 {
		return ErrUnknown
	}
	d, ok := find(versions, in.Pin.Version)
	if !ok {
		return ErrVersionUnsupported
	}
	return checkConfig(d, in.Pin.Config)
}

// RefuseHostApp returns ErrHostApp when the request came through a host app of
// any kind. A script on a host app's page can copy the signed-in admin's token,
// and a changed connector outlasts that token (ADR-012-E7, AR-TICK-792-01).
func RefuseHostApp(ctx context.Context) error {
	if _, embedded := embedding.FromContext(ctx); embedded {
		return ErrHostApp
	}
	return nil
}

// Put stores the change with its audit entry: enable or disable when the
// connector's effective state changes, otherwise update. An unchanged setting
// still gets a new version. It returns what RefuseHostApp and Check return, or a
// *ConflictError.
func Put(ctx context.Context, tx pgx.Tx, in PutInput) (Setting, error) {
	return put(ctx, tx, descriptors(), in)
}

func put(ctx context.Context, tx pgx.Tx, all []adapter.Descriptor, in PutInput) (Setting, error) {
	if err := RefuseHostApp(ctx); err != nil {
		return Setting{}, err
	}
	if err := in.check(all); err != nil {
		return Setting{}, err
	}
	if in.By == uuid.Nil {
		return Setting{}, ErrNoActor
	}
	versions := versionsOf(all, in.Key)
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return Setting{}, err
	}
	before, err := readRow(ctx, tx, selectRow+" FOR UPDATE", tenant, in.Key)
	if err != nil {
		return Setting{}, err
	}
	was := unset(versions)
	if before != nil {
		was = before.setting(versions)
	}
	if !in.Match(was.Version) {
		return Setting{}, &ConflictError{Current: was.Version}
	}
	var after *row
	if before == nil {
		after, err = insert(ctx, tx, tenant, in.Key, in.Enabled, in.Pin)
		if err == nil && after == nil {
			return Setting{}, conflictWithInsert(ctx, tx, tenant, in.Key)
		}
	} else {
		after, err = readBack(tx.QueryRow(ctx, `
UPDATE tenant_adapter
SET enabled = $3, adapter_version = $4, config = $5, version = version + 1, updated_at = now()
WHERE tenant_id = $1 AND adapter_key = $2
RETURNING id, enabled, adapter_version, config, version`, tenant, in.Key, in.Enabled, in.Pin.Version, in.Pin.Config))
	}
	if err != nil {
		return Setting{}, err
	}
	action := audit.ActionUpdate
	switch {
	case in.Enabled && !was.Enabled:
		action = audit.ActionEnable
	case !in.Enabled && was.Enabled:
		action = audit.ActionDisable
	}
	if err := appendEntry(ctx, tx, action, before, after, in.By); err != nil {
		return Setting{}, err
	}
	return after.setting(versions), nil
}

// conflictWithInsert is the conflict of a caller that saw no row and lost to a
// concurrent insert.
func conflictWithInsert(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, key string) error {
	r, err := readRow(ctx, tx, selectRow, tenant, key)
	if err != nil {
		return err
	}
	if r == nil {
		return errors.New("catalog: the row of a concurrent insert is not visible")
	}
	return &ConflictError{Current: r.version}
}

// document is the audited content of a row.
func (r *row) document() (json.RawMessage, error) {
	return json.Marshal(struct {
		Enabled        bool            `json:"enabled"`
		AdapterVersion int             `json:"adapter_version"`
		Config         json.RawMessage `json:"config"`
	}{r.enabled, r.pin.Version, r.pin.Config})
}

func appendEntry(ctx context.Context, tx pgx.Tx, action audit.Action, before, after *row, by uuid.UUID) error {
	doc, err := after.document()
	if err != nil {
		return fmt.Errorf("catalog: encode audit document: %w", err)
	}
	sum := sha256.Sum256(doc)
	e := audit.Entry{
		Domain: audit.DomainConfig, Action: action,
		SubjectType: audit.SubjectTenantAdapter, SubjectID: after.id,
		VersionAfter: &after.version, ContentSHA256: &sum,
		Actor: audit.Actor{PrincipalID: &by}, Source: audit.SourceUser,
	}
	var old json.RawMessage
	if before != nil {
		e.VersionBefore = &before.version
		if old, err = before.document(); err != nil {
			return fmt.Errorf("catalog: encode audit document: %w", err)
		}
	}
	if e.Diff, err = jsondiff.Diff(old, doc); err != nil {
		return fmt.Errorf("catalog: diff audit document: %w", err)
	}
	if rid := requestid.FromContext(ctx); rid != "" {
		e.RequestID = &rid
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("catalog: audit %s: %w", action, err)
	}
	return nil
}
