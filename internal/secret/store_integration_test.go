//go:build integration

package secret_test

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

var errUndo = errors.New("undo")

type storeFixture struct {
	itEnv
	keys   map[secret.Pair]testKey
	sealer *secret.Sealer
	a, b   customer
}

func newStore(t *testing.T) storeFixture {
	t.Helper()
	f := storeFixture{itEnv: migrated(t), keys: map[secret.Pair]testKey{
		secret.PairInbound: newKey(t, secret.PairInbound), secret.PairOutbound: newKey(t, secret.PairOutbound),
	}}
	var err error
	if f.sealer, err = secret.NewSealer(f.keys[secret.PairInbound].public, f.keys[secret.PairOutbound].public); err != nil {
		t.Fatal(err)
	}
	f.a, f.b = newCustomer(t, f.itEnv), newCustomer(t, f.itEnv)
	return f
}

func (c customer) in(pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	return tenancy.InTenantTx(c.ctx, pool, c.tenant, fn)
}

func (f storeFixture) put(t *testing.T, c customer, kind secret.Kind, plain string) secret.Ref {
	t.Helper()
	var ref secret.Ref
	if err := c.in(f.app, func(tx pgx.Tx) (err error) {
		ref, err = f.sealer.Put(c.ctx, tx, kind, newValue(t, []byte(plain)))
		return err
	}); err != nil {
		t.Fatalf("Put: %v", err)
	}
	return ref
}

func (f storeFixture) load(c customer, kind secret.Kind, refs ...secret.Ref) (out []secret.Sealed, err error) {
	pair, _ := kind.Pair()
	err = c.in(f.readers[pair], func(tx pgx.Tx) (err error) {
		out, err = secret.Load(c.ctx, tx, kind, refs...)
		return err
	})
	return out, err
}

// plain loads and opens one secret, as a service does.
func (f storeFixture) plain(t *testing.T, c customer, kind secret.Kind, ref secret.Ref) string {
	t.Helper()
	got, err := f.load(c, kind, ref)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	pair, _ := kind.Pair()
	v, err := f.keys[pair].opener.Open(c.ctx, got[0])
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	var s string
	_ = v.Expose(func(b []byte) error { s = string(b); return nil })
	return s
}

// dump is everything stored for a tenant: both tables, byte for byte, and its
// audit entries.
func (f storeFixture) dump(t *testing.T, tenant uuid.UUID) string {
	t.Helper()
	var s string
	if err := f.super.QueryRow(t.Context(), `SELECT
		(SELECT coalesce(string_agg(s::text, E'\n' ORDER BY s.id), '') FROM tenant_secret s WHERE tenant_id = $1) || E'\n--\n' ||
		(SELECT coalesce(string_agg(k::text, E'\n' ORDER BY k.secret_id, k.kek_id), '') FROM tenant_secret_key k WHERE tenant_id = $1) || E'\n--\n' ||
		(SELECT coalesce(string_agg(a.id::text, E'\n' ORDER BY a.id), '') FROM audit_log a WHERE tenant_id = $1)`, tenant).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

func (f storeFixture) one(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var s string
	if err := f.super.QueryRow(t.Context(), sql, args...).Scan(&s); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return s
}

func kinds() []secret.Kind { return []secret.Kind{secret.KindInboundHMAC, secret.KindAIModelKey} }

// Put, Replace and Delete, each read back as the service that opens it, and
// CI-K7's audit entries: one per change, with the kind and version only.
func TestStoreLifecycle(t *testing.T) {
	f := newStore(t)
	for _, kind := range kinds() {
		t.Run(string(kind), func(t *testing.T) {
			ref := f.put(t, f.a, kind, marker)
			if got := f.plain(t, f.a, kind, ref); got != marker {
				t.Errorf("after Put: %q", got)
			}
			if err := f.a.in(f.app, func(tx pgx.Tx) error {
				return f.sealer.Replace(f.a.ctx, tx, ref, kind, newValue(t, []byte("second")))
			}); err != nil {
				t.Fatalf("Replace: %v", err)
			}
			if got := f.plain(t, f.a, kind, ref); got != "second" {
				t.Errorf("after Replace: %q", got)
			}
			if got := f.one(t, `SELECT version || ' ' || (replaced_at > created_at) || ' ' ||
				(SELECT string_agg(secret_version::text, ',') FROM tenant_secret_key WHERE secret_id = s.id)
				FROM tenant_secret s WHERE id = $1`, ref); got != "2 true 2" {
				t.Errorf("version, replaced, wraps = %s, want 2 true 2", got)
			}
			if err := f.a.in(f.app, func(tx pgx.Tx) error { return secret.Delete(f.a.ctx, tx, ref) }); err != nil {
				t.Fatalf("Delete: %v", err)
			}
			if got := f.one(t, `SELECT (SELECT count(*) FROM tenant_secret WHERE id = $1) || ' ' || (SELECT count(*) FROM tenant_secret_key WHERE secret_id = $1)`, ref); got != "0 0" {
				t.Errorf("rows left after Delete: %s", got)
			}

			doc := func(version int) string { return fmt.Sprintf(`{"kind":"%s","version":%d}`, kind, version) }
			var want []string
			for _, w := range []struct {
				action, versions string
				content          int
			}{{"create", "-/1", 1}, {"update", "1/2", 2}, {"delete", "2/-", 2}} {
				want = append(want, fmt.Sprintf(`config %s tenant_secret %s user %s - %x [{"op":"add","path":"","value":%s}]`,
					w.action, w.versions, f.a.principal, sha256.Sum256([]byte(doc(w.content))), doc(w.content)))
			}
			got := f.one(t, `SELECT string_agg(concat_ws(' ', domain, action, subject_type,
				coalesce(version_before::text, '-') || '/' || coalesce(version_after::text, '-'), source, actor_principal_id,
				coalesce(actor_system, '-'), encode(content_sha256, 'hex'), diff::text), E'\n' ORDER BY occurred_at)
				FROM audit_log WHERE tenant_id = $1 AND subject_id = $2`, f.a.tenant, ref)
			if got != strings.Join(want, "\n") {
				t.Errorf("audit entries:\n%s\nwant\n%s", got, strings.Join(want, "\n"))
			}
		})
	}
}

// CI-K1: another tenant's id, an unknown one and one of another kind can't be
// told apart, and nothing is changed.
func TestStoreNotFoundIsUniform(t *testing.T) {
	f := newStore(t)
	own := f.put(t, f.a, secret.KindInboundHMAC, "a")
	other := f.put(t, f.a, secret.KindAIModelKey, "a")
	foreign := f.put(t, f.b, secret.KindInboundHMAC, "b")
	beforeA, beforeB := f.dump(t, f.a.tenant), f.dump(t, f.b.tenant)

	check := func(what string, err error) {
		t.Helper()
		if !errors.Is(err, secret.ErrNotFound) || err.Error() != secret.ErrNotFound.Error() {
			t.Errorf("%s: %v, want exactly ErrNotFound", what, err)
		}
	}
	for name, ref := range map[string]secret.Ref{"another tenant's": foreign, "unknown": uuid.New(), "wrong kind": other} {
		got, err := f.load(f.a, secret.KindInboundHMAC, ref)
		check("Load "+name, err)
		if got != nil {
			t.Errorf("Load %s returned %d secrets", name, len(got))
		}
		_, err = f.load(f.a, secret.KindInboundHMAC, own, ref)
		check("Load own and "+name, err)
		check("Replace "+name, f.a.in(f.app, func(tx pgx.Tx) error {
			return f.sealer.Replace(f.a.ctx, tx, ref, secret.KindInboundHMAC, newValue(t, []byte("x")))
		}))
		// The superuser passes row-level security, so this is the query's own filter.
		check("Load as superuser "+name, f.a.in(f.super, func(tx pgx.Tx) error {
			_, err := secret.Load(f.a.ctx, tx, secret.KindInboundHMAC, ref)
			return err
		}))
		check("Replace as superuser "+name, f.a.in(f.super, func(tx pgx.Tx) error {
			return f.sealer.Replace(f.a.ctx, tx, ref, secret.KindInboundHMAC, newValue(t, []byte("x")))
		}))
		if ref != other {
			check("Delete "+name, f.a.in(f.app, func(tx pgx.Tx) error { return secret.Delete(f.a.ctx, tx, ref) }))
		}
	}
	if f.dump(t, f.a.tenant) != beforeA || f.dump(t, f.b.tenant) != beforeB {
		t.Error("a refused call changed something")
	}

	// No tenant set: the functions refuse, and the tables show no rows.
	for pair, pool := range f.readers {
		if err := pgx.BeginFunc(t.Context(), pool, func(tx pgx.Tx) error {
			if _, err := secret.Load(f.a.ctx, tx, secret.KindInboundHMAC, own); !errors.Is(err, tenancy.ErrNoTenant) {
				t.Errorf("%s: Load without a tenant: %v", pair, err)
			}
			var n int
			if err := tx.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM tenant_secret) + (SELECT count(*) FROM tenant_secret_key)").Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("%s sees %d rows without a tenant", pair, n)
			}
			return nil
		}); err != nil {
			t.Error(err)
		}
	}
	if err := pgx.BeginFunc(t.Context(), f.app, func(tx pgx.Tx) error {
		_, err := f.sealer.Put(f.a.ctx, tx, secret.KindInboundHMAC, newValue(t, []byte("x")))
		return err
	}); !errors.Is(err, tenancy.ErrNoTenant) {
		t.Errorf("Put without a tenant: %v", err)
	}
}

// D10: only READ COMMITTED sees a wrap that a rotation has just added, so
// Replace and Delete refuse any other level, before they look for the secret.
func TestStoreIsolationLevel(t *testing.T) {
	f := newStore(t)
	const kind = secret.KindInboundHMAC
	ref := f.put(t, f.a, kind, marker)
	before := f.dump(t, f.a.tenant)
	for name, pool := range map[string]*pgxpool.Pool{"repeatable read": f.appRR, "serializable": f.appSerial} {
		for what, id := range map[string]secret.Ref{"stored": ref, "unknown": uuid.New()} {
			if err := f.a.in(pool, func(tx pgx.Tx) error {
				return f.sealer.Replace(f.a.ctx, tx, id, kind, newValue(t, []byte("x")))
			}); !errors.Is(err, secret.ErrIsolation) {
				t.Errorf("%s: Replace of a(n) %s secret: %v, want ErrIsolation", name, what, err)
			}
			if err := f.a.in(pool, func(tx pgx.Tx) error { return secret.Delete(f.a.ctx, tx, id) }); !errors.Is(err, secret.ErrIsolation) {
				t.Errorf("%s: Delete of a(n) %s secret: %v, want ErrIsolation", name, what, err)
			}
		}
	}
	// Refused even when the caller ignores the error and commits.
	if err := f.a.in(f.appRR, func(tx pgx.Tx) error {
		_ = f.sealer.Replace(f.a.ctx, tx, ref, kind, newValue(t, []byte("x")))
		_ = secret.Delete(f.a.ctx, tx, ref)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if f.dump(t, f.a.tenant) != before {
		t.Error("a refused call changed something")
	}
	// Put doesn't care, as it changes no existing wrap.
	if err := f.a.in(f.appRR, func(tx pgx.Tx) error {
		_, err := f.sealer.Put(f.a.ctx, tx, kind, newValue(t, []byte("x")))
		return err
	}); err != nil {
		t.Errorf("Put in REPEATABLE READ: %v", err)
	}
}

// CI-K7: a rolled-back call leaves nothing changed, not even an audit entry.
func TestStoreRollback(t *testing.T) {
	f := newStore(t)
	const kind = secret.KindAIModelKey
	ref := f.put(t, f.a, kind, marker)
	before := f.dump(t, f.a.tenant)
	for name, call := range map[string]func(pgx.Tx) error{
		"Put": func(tx pgx.Tx) error {
			_, err := f.sealer.Put(f.a.ctx, tx, kind, newValue(t, []byte("x")))
			return err
		},
		"Replace": func(tx pgx.Tx) error {
			return f.sealer.Replace(f.a.ctx, tx, ref, kind, newValue(t, []byte("x")))
		},
		"Delete": func(tx pgx.Tx) error { return secret.Delete(f.a.ctx, tx, ref) },
	} {
		err := f.a.in(f.app, func(tx pgx.Tx) error {
			if err := call(tx); err != nil {
				return err
			}
			return errUndo
		})
		if !errors.Is(err, errUndo) {
			t.Errorf("%s: %v", name, err)
		}
		if f.dump(t, f.a.tenant) != before {
			t.Errorf("a rolled-back %s left a change", name)
		}
	}
	// All three in one transaction, as when an owner is made and removed.
	if err := f.a.in(f.app, func(tx pgx.Tx) error {
		id, err := f.sealer.Put(f.a.ctx, tx, kind, newValue(t, []byte("x")))
		if err != nil {
			return err
		}
		if err := f.sealer.Replace(f.a.ctx, tx, id, kind, newValue(t, []byte("y"))); err != nil {
			return err
		}
		return secret.Delete(f.a.ctx, tx, id)
	}); err != nil {
		t.Errorf("Put, Replace and Delete in one transaction: %v", err)
	}
}

// CI-K8: without the pair's key nothing is written, and an unusable value is
// refused before any write.
func TestStoreWritesNothingWhenRefused(t *testing.T) {
	f := newStore(t)
	ref := f.put(t, f.a, secret.KindAIModelKey, marker)
	before := f.dump(t, f.a.tenant)
	inboundOnly, err := secret.NewSealer(f.keys[secret.PairInbound].public)
	if err != nil {
		t.Fatal(err)
	}
	for name, tc := range map[string]struct {
		sealer *secret.Sealer
		value  secret.Value
		want   error
	}{
		"no key for the pair": {inboundOnly, newValue(t, []byte("x")), secret.ErrNoSealingKey},
		"empty value":         {f.sealer, secret.Value{}, secret.ErrEmptyValue},
	} {
		// The error is ignored and the transaction committed.
		if err := f.a.in(f.app, func(tx pgx.Tx) error {
			if _, err := tc.sealer.Put(f.a.ctx, tx, secret.KindAIModelKey, tc.value); !errors.Is(err, tc.want) {
				t.Errorf("%s: Put: %v", name, err)
			}
			if err := tc.sealer.Replace(f.a.ctx, tx, ref, secret.KindAIModelKey, tc.value); !errors.Is(err, tc.want) {
				t.Errorf("%s: Replace: %v", name, err)
			}
			return nil
		}); err != nil {
			t.Error(err)
		}
	}
	if f.dump(t, f.a.tenant) != before {
		t.Error("a refused call changed something")
	}
}

func TestLoadOrderAndMissingWraps(t *testing.T) {
	f := newStore(t)
	const kind = secret.KindInboundHMAC
	var refs []secret.Ref
	for i := range 4 {
		refs = append(refs, f.put(t, f.a, kind, fmt.Sprint("value ", i)))
	}
	for _, order := range [][]int{{0, 1, 2, 3}, {3, 1, 0, 2}, {2, 0, 2, 2}} {
		var ask []secret.Ref
		for _, i := range order {
			ask = append(ask, refs[i])
		}
		got, err := f.load(f.a, kind, ask...)
		if err != nil {
			t.Fatal(err)
		}
		var ids []secret.Ref
		for i, s := range got {
			ids = append(ids, s.ID)
			v, err := f.keys[secret.PairInbound].opener.Open(t.Context(), s)
			if err != nil {
				t.Fatal(err)
			}
			_ = v.Expose(func(b []byte) error {
				if string(b) != fmt.Sprint("value ", order[i]) {
					t.Errorf("order %v: place %d holds %q", order, i, b)
				}
				return nil
			})
		}
		if !slices.Equal(ids, ask) {
			t.Errorf("order %v: got %v, want %v", order, ids, ask)
		}
	}
	if got, err := f.load(f.a, kind); err != nil || len(got) != 0 {
		t.Errorf("Load of no refs: %v, %v", got, err)
	}

	reader := sdkmetric.NewManualReader()
	previous := otel.GetMeterProvider()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	t.Cleanup(func() { otel.SetMeterProvider(previous) })
	if _, err := f.super.Exec(t.Context(), "DELETE FROM tenant_secret_key WHERE secret_id = $1", refs[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.load(f.a, kind, refs[0], uuid.New()); !errors.Is(err, secret.ErrNotFound) {
		t.Errorf("Load of an unknown secret: %v", err)
	}
	if got := noWrapCount(t, reader); got != "" {
		t.Errorf("an unknown secret raised the counter: %s", got)
	}
	if got, err := f.load(f.a, kind, refs[0], refs[1]); !errors.Is(err, secret.ErrNotFound) || got != nil {
		t.Errorf("Load of a secret without a wrap: %v, %v; want ErrNotFound", got, err)
	}
	if got := noWrapCount(t, reader); got != "kind=inbound_hmac 1" {
		t.Errorf("counter = %q, want 1 with the kind only", got)
	}
}

// noWrapCount prints the counter's points with all their attributes.
func noWrapCount(t *testing.T, reader *sdkmetric.ManualReader) string {
	t.Helper()
	var rm metricdata.ResourceMetrics
	if err := reader.Collect(t.Context(), &rm); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			if sum, ok := m.Data.(metricdata.Sum[int64]); ok && m.Name == "nava.secrets.no_wrap" {
				for _, p := range sum.DataPoints {
					var attrs []string
					for _, kv := range p.Attributes.ToSlice() {
						attrs = append(attrs, string(kv.Key)+"="+kv.Value.String())
					}
					out = append(out, fmt.Sprintf("%s %d", strings.Join(attrs, ","), p.Value))
				}
			}
		}
	}
	return strings.Join(out, "; ")
}

// Replaces of one secret take turns: each raises the version it read under the
// lock, and what is left opens.
func TestConcurrentReplaces(t *testing.T) {
	f := newStore(t)
	const kind, writers = secret.KindInboundHMAC, 8
	ref := f.put(t, f.a, kind, marker)
	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			if err := f.a.in(f.app, func(tx pgx.Tx) error {
				return f.sealer.Replace(f.a.ctx, tx, ref, kind, newValue(t, []byte("new")))
			}); err != nil {
				t.Errorf("Replace: %v", err)
			}
		})
	}
	wg.Wait()
	if got := f.one(t, `SELECT version || ' ' || (SELECT count(*) FROM audit_log WHERE subject_id = s.id AND action = 'update')
		FROM tenant_secret s WHERE id = $1`, ref); got != "9 8" {
		t.Errorf("version and audit entries = %s, want 9 8", got)
	}
	if got := f.plain(t, f.a, kind, ref); got != "new" {
		t.Errorf("value = %q", got)
	}
}

// secret.Kinds, which nava-secrets sorts secrets by, is what the table accepts.
func TestKindsMatchTheTable(t *testing.T) {
	f := newStore(t)
	def := f.one(t, "SELECT pg_get_constraintdef(oid) FROM pg_constraint WHERE conname = 'tenant_secret_kind_check'")
	var stored []secret.Kind
	for _, m := range regexp.MustCompile(`'([a-z_]+)'`).FindAllStringSubmatch(def, -1) {
		stored = append(stored, secret.Kind(m[1]))
	}
	got := secret.Kinds()
	slices.Sort(stored)
	slices.Sort(got)
	if !slices.Equal(got, stored) {
		t.Errorf("Kinds() = %v, the table accepts %v", got, stored)
	}
}
