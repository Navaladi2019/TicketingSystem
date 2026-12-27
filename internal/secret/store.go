package secret

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Errors of the stored secrets; test for them with errors.Is.
var (
	// ErrNotFound means a secret is unknown, another tenant's or of another
	// kind; the caller can't tell which.
	ErrNotFound = errors.New("secret: not found")
	// ErrNoSealingKey means there is no public key for the kind's pair. The API
	// answers 422 secret_store_not_available.
	ErrNoSealingKey = errors.New("secret: no public key for this kind")
	// ErrIsolation means the transaction isn't READ COMMITTED. Under a stricter
	// level Replace and Delete would miss a wrap that a rotation just added.
	ErrIsolation = errors.New("secret: the transaction must be READ COMMITTED")
	// ErrNoActor means the context has no principal to name in the audit entry.
	ErrNoActor = errors.New("secret: a write needs a principal")
)

// NoWrapMetric counts loads of a secret that has no wrap the role can see, by
// kind. Nobody can open such a secret.
const NoWrapMetric = "nava.secrets.no_wrap"

const (
	insertSecretSQL = `INSERT INTO tenant_secret (tenant_id, id, kind, version, ciphertext) VALUES ($1, $2, $3, $4, $5)`
	insertWrapSQL   = `INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) VALUES ($1, $2, $3, $4, $5)`

	// lockSQL locks the secret's row and reads the isolation level in one
	// statement. It always returns a row, so a wrong level is seen even when
	// the secret isn't, and under a wrong level it locks nothing.
	lockSQL = `WITH s AS (
	SELECT version, kind FROM tenant_secret
	WHERE tenant_id = $1 AND id = $2 AND current_setting('transaction_isolation') = 'read committed'
	FOR UPDATE)
SELECT current_setting('transaction_isolation'), (SELECT version FROM s), (SELECT kind FROM s)`

	deleteWrapsSQL  = `DELETE FROM tenant_secret_key WHERE tenant_id = $1 AND secret_id = $2`
	deleteSecretSQL = `DELETE FROM tenant_secret WHERE tenant_id = $1 AND id = $2`
	updateSecretSQL = `UPDATE tenant_secret SET ciphertext = $3, version = $4, replaced_at = now() WHERE tenant_id = $1 AND id = $2` //nolint:gosec // G101: a statement with parameters, not a credential

	loadSQL = `SELECT s.id, s.version, s.ciphertext, k.kek_id, k.wrapped_dek
FROM tenant_secret s
LEFT JOIN tenant_secret_key k ON k.tenant_id = s.tenant_id AND k.secret_id = s.id AND k.secret_version = s.version
WHERE s.tenant_id = $1 AND s.id = ANY($2::uuid[]) AND s.kind = $3
ORDER BY s.id, k.kek_id`
)

// Sealer stores secrets. It holds public keys only, so it can't read one back.
// It is safe for concurrent use.
type Sealer struct {
	keys map[Pair]PublicKey
}

// NewSealer returns a Sealer with at most one key per pair. With none for a
// kind's pair, Put and Replace return ErrNoSealingKey.
func NewSealer(keys ...PublicKey) (*Sealer, error) {
	s := &Sealer{keys: make(map[Pair]PublicKey, len(keys))}
	for _, k := range keys {
		if k.key == nil {
			return nil, fmt.Errorf("%w: zero public key", ErrInvalidArgument)
		}
		if _, ok := s.keys[k.pair]; ok {
			return nil, fmt.Errorf("%w: two public keys for pair %s", ErrInvalidArgument, k.pair)
		}
		s.keys[k.pair] = k
	}
	return s, nil
}

func (s *Sealer) keyFor(kind Kind) (PublicKey, error) {
	pair, ok := kind.Pair()
	if !ok {
		return PublicKey{}, fmt.Errorf("%w: unknown kind", ErrInvalidArgument)
	}
	k, ok := s.keys[pair]
	if !ok {
		return PublicKey{}, ErrNoSealingKey
	}
	return k, nil
}

// Put stores v as a new secret of tx's tenant and returns its id.
func (s *Sealer) Put(ctx context.Context, tx pgx.Tx, kind Kind, v Value) (Ref, error) {
	key, err := s.keyFor(kind)
	if err != nil {
		return Ref{}, err
	}
	w, err := newWrite(ctx, tx)
	if err != nil {
		return Ref{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Ref{}, fmt.Errorf("secret: new id: %w", err)
	}
	sealed, err := Seal(key, w.tenant, id, kind, 1, v)
	if err != nil {
		return Ref{}, err
	}
	if _, err := tx.Exec(ctx, insertSecretSQL, w.tenant, id, string(kind), sealed.Version, sealed.Ciphertext); err != nil {
		return Ref{}, fmt.Errorf("secret: insert: %w", err)
	}
	if err := w.insertWrap(ctx, sealed); err != nil {
		return Ref{}, err
	}
	if err := w.audit(ctx, audit.ActionCreate, id, kind, nil, new(sealed.Version)); err != nil {
		return Ref{}, err
	}
	return id, nil
}

// Replace stores v as the next version of a secret and keeps its id. The errors
// come in this order: ErrNoSealingKey before any SQL, ErrIsolation, then
// ErrNotFound, also for a kind that isn't the secret's.
func (s *Sealer) Replace(ctx context.Context, tx pgx.Tx, ref Ref, kind Kind, v Value) error {
	key, err := s.keyFor(kind)
	if err != nil {
		return err
	}
	w, err := newWrite(ctx, tx)
	if err != nil {
		return err
	}
	version, stored, err := w.lock(ctx, ref)
	if err != nil {
		return err
	}
	if stored != kind {
		return ErrNotFound
	}
	// The version is part of the encryption, so it is the one read under the lock.
	sealed, err := Seal(key, w.tenant, ref, kind, version+1, v)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, deleteWrapsSQL, w.tenant, ref); err != nil {
		return fmt.Errorf("secret: delete wraps: %w", err)
	}
	if _, err := tx.Exec(ctx, updateSecretSQL, w.tenant, ref, sealed.Ciphertext, sealed.Version); err != nil {
		return fmt.Errorf("secret: update: %w", err)
	}
	if err := w.insertWrap(ctx, sealed); err != nil {
		return err
	}
	return w.audit(ctx, audit.ActionUpdate, ref, kind, &version, &sealed.Version)
}

// Delete removes a secret and its wraps. The caller has already removed the row
// that uses it.
func Delete(ctx context.Context, tx pgx.Tx, ref Ref) error {
	w, err := newWrite(ctx, tx)
	if err != nil {
		return err
	}
	version, kind, err := w.lock(ctx, ref)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, deleteWrapsSQL, w.tenant, ref); err != nil {
		return fmt.Errorf("secret: delete wraps: %w", err)
	}
	if _, err := tx.Exec(ctx, deleteSecretSQL, w.tenant, ref); err != nil {
		return fmt.Errorf("secret: delete: %w", err)
	}
	return w.audit(ctx, audit.ActionDelete, ref, kind, &version, nil)
}

// Load returns the encrypted secrets of one kind, in the order of refs, each
// with every wrap that tx's role can see. If any is missing, or has no such
// wrap, it returns ErrNotFound for the whole call. Decrypt them after the
// transaction, with package open.
func Load(ctx context.Context, tx pgx.Tx, want Kind, refs ...Ref) ([]Sealed, error) {
	if len(refs) == 0 {
		return nil, nil
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("secret: %w", err)
	}
	ids := make([]string, len(refs)) // pgx can't encode []uuid.UUID without a described statement
	for i, ref := range refs {
		ids[i] = ref.String()
	}
	rows, err := tx.Query(ctx, loadSQL, tenant, ids, string(want))
	if err != nil {
		return nil, fmt.Errorf("secret: load: %w", err)
	}
	defer rows.Close()
	found := make(map[Ref]Sealed, len(refs))
	for rows.Next() {
		var (
			r     = Sealed{Tenant: tenant, Kind: want}
			kekID *string
			dek   []byte
		)
		if err := rows.Scan(&r.ID, &r.Version, &r.Ciphertext, &kekID, &dek); err != nil {
			return nil, fmt.Errorf("secret: load: %w", err)
		}
		if have, ok := found[r.ID]; ok {
			r = have
		}
		if kekID != nil {
			r.Wraps = append(r.Wraps, Wrap{KEKID: *kekID, DEK: dek})
		}
		found[r.ID] = r
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("secret: load: %w", err)
	}

	missing := false
	for _, r := range found {
		if len(r.Wraps) == 0 {
			missing = true
			countNoWrap(ctx, want)
		}
	}
	out := make([]Sealed, 0, len(refs))
	for _, ref := range refs {
		r, ok := found[ref]
		if !ok {
			missing = true
		}
		out = append(out, r)
	}
	if missing {
		return nil, ErrNotFound
	}
	return out, nil
}

// countNoWrap uses the global meter, because Load is given none.
func countNoWrap(ctx context.Context, kind Kind) {
	c, err := otel.Meter("github.com/Navaladi2019/TicketingSystem/internal/secret").Int64Counter(NoWrapMetric,
		metric.WithDescription("Loads of a stored secret that has no wrap, so that nobody can open it"))
	if err != nil {
		otel.Handle(err)
		return
	}
	c.Add(ctx, 1, metric.WithAttributes(attribute.String("kind", string(kind))))
}

// write is one change of a stored secret: whose it is, and who makes it.
type write struct {
	tx     pgx.Tx
	tenant uuid.UUID
	actor  uuid.UUID
}

func newWrite(ctx context.Context, tx pgx.Tx) (write, error) {
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return write{}, ErrNoActor
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return write{}, fmt.Errorf("secret: %w", err)
	}
	return write{tx: tx, tenant: tenant, actor: p.PrincipalID}, nil
}

// lock locks the secret's row until the transaction ends (ADR-023 D10).
func (w write) lock(ctx context.Context, ref Ref) (int, Kind, error) {
	var (
		isolation string
		version   *int
		kind      *string
	)
	if err := w.tx.QueryRow(ctx, lockSQL, w.tenant, ref).Scan(&isolation, &version, &kind); err != nil {
		return 0, "", fmt.Errorf("secret: lock: %w", err)
	}
	if isolation != "read committed" {
		return 0, "", ErrIsolation
	}
	if version == nil || kind == nil {
		return 0, "", ErrNotFound
	}
	return *version, Kind(*kind), nil
}

func (w write) insertWrap(ctx context.Context, s Sealed) error {
	if _, err := w.tx.Exec(ctx, insertWrapSQL, s.Tenant, s.ID, s.Wraps[0].KEKID, s.Version, s.Wraps[0].DEK); err != nil {
		return fmt.Errorf("secret: insert wrap: %w", err)
	}
	return nil
}

// audit appends the change's entry. It holds the kind and the version, and
// nothing else (ADR-023 D8); a delete's is the version it deleted.
func (w write) audit(ctx context.Context, action audit.Action, ref Ref, kind Kind, before, after *int) error {
	version := after
	if version == nil {
		version = before
	}
	doc, err := json.Marshal(struct {
		Kind    Kind `json:"kind"`
		Version int  `json:"version"`
	}{kind, *version})
	if err != nil {
		return fmt.Errorf("secret: encode audit: %w", err)
	}
	// From nothing, not from the version before: each entry names the kind.
	diff, err := jsondiff.Diff(nil, doc)
	if err != nil {
		return fmt.Errorf("secret: audit diff: %w", err)
	}
	sum := sha256.Sum256(doc)
	e := audit.Entry{
		Domain: audit.DomainConfig, Action: action, SubjectType: subjects.TenantSecret, SubjectID: ref,
		VersionBefore: int64Ptr(before), VersionAfter: int64Ptr(after),
		Actor: audit.Actor{PrincipalID: &w.actor}, Source: audit.SourceUser, ContentSHA256: &sum, Diff: diff,
	}
	if id := requestid.FromContext(ctx); id != "" {
		e.RequestID = &id
	}
	if _, err := audit.Append(ctx, w.tx, e); err != nil {
		return fmt.Errorf("secret: audit: %w", err)
	}
	return nil
}

func int64Ptr(v *int) *int64 {
	if v == nil {
		return nil
	}
	return new(int64(*v))
}
