package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// store reaches the secrets as the services will: writes as nava_app, which can't
// read an encrypted value, and loads as a role that can.
type store struct {
	app, reader *pgxpool.Pool
	keys        string
}

// stored is one secret and whose it is.
type stored struct {
	tenant uuid.UUID
	kind   secret.Kind
	id     secret.Ref
}

func (s stored) String() string { return fmt.Sprintf("tenant %s %s %s", s.tenant, s.kind, s.id) }

func (s *store) sealer() (*secret.Sealer, error) {
	var keys []secret.PublicKey
	for _, p := range []secret.Pair{secret.PairInbound, secret.PairOutbound} {
		k, err := secret.ReadPublicFile(filepath.Join(s.keys, string(p)+"-public.pem"), p)
		if err != nil {
			return nil, err
		}
		keys = append(keys, k)
	}
	return secret.NewSealer(keys...)
}

func (s *store) opener(kind secret.Kind) (*open.Opener, error) {
	pair, _ := kind.Pair()
	return open.ReadPrivateFile(filepath.Join(s.keys, string(pair)+"-private.pem"), pair)
}

// as returns ctx with a user of the tenant, whom the audit entries name.
func (s *store) as(ctx context.Context, tenant uuid.UUID) (context.Context, error) {
	var id uuid.UUID
	err := tenancy.InTenantTx(ctx, s.app, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, `SELECT id FROM principals WHERE enabled AND kind = 'user' AND deleted_at IS NULL ORDER BY id LIMIT 1`).Scan(&id)
	})
	if err != nil {
		return nil, fmt.Errorf("tenant %s has no user: %w", tenant, err)
	}
	return identity.NewContext(ctx, identity.Principal{TenantID: tenant, PrincipalID: id, Kind: identity.PrincipalKindUser}), nil
}

func (s *store) putAll(ctx context.Context, tenants []uuid.UUID, kinds []secret.Kind, count int, out io.Writer) error {
	sealer, err := s.sealer()
	if err != nil {
		return err
	}
	for _, tenant := range tenants {
		actor, err := s.as(ctx, tenant)
		if err != nil {
			return err
		}
		for _, kind := range kinds {
			for range count {
				v, err := newMarker(tenant, kind)
				if err != nil {
					return err
				}
				if err := tenancy.InTenantTx(actor, s.app, tenant, func(tx pgx.Tx) error {
					_, err := sealer.Put(actor, tx, kind, v)
					return err
				}); err != nil {
					return fmt.Errorf("put, tenant %s %s: %w", tenant, kind, err)
				}
			}
			_, _ = fmt.Fprintf(out, "put: tenant %s: %d of kind %s\n", tenant, count, kind)
		}
	}
	return nil
}

func (s *store) list(ctx context.Context, tenants []uuid.UUID, kinds []secret.Kind) ([]stored, error) {
	var all []stored
	for _, tenant := range tenants {
		for _, kind := range kinds {
			found := 0
			err := tenancy.InTenantTx(ctx, s.reader, tenant, func(tx pgx.Tx) error {
				rows, err := tx.Query(ctx, `SELECT id FROM tenant_secret WHERE kind = $1 ORDER BY id`, string(kind))
				if err != nil {
					return err
				}
				var id uuid.UUID
				_, err = pgx.ForEachRow(rows, []any{&id}, func() error {
					all = append(all, stored{tenant, kind, id})
					found++
					return nil
				})
				return err
			})
			if err != nil {
				return nil, fmt.Errorf("list, tenant %s: %w", tenant, err)
			}
			if found == 0 {
				return nil, fmt.Errorf("tenant %s has no secret of kind %s: run seed put first", tenant, kind)
			}
		}
	}
	return all, nil
}

// read loads and opens one secret and checks that it is a marker of its owner.
func (s *store) read(ctx context.Context, x stored) error {
	var sealed []secret.Sealed
	if err := tenancy.InTenantTx(ctx, s.reader, x.tenant, func(tx pgx.Tx) (err error) {
		sealed, err = secret.Load(ctx, tx, x.kind, x.id)
		return err
	}); err != nil {
		return err
	}
	// After the load: a rotation puts the new key in the file before it makes a wrap
	// under it, so this file has the key of every wrap just loaded.
	opener, err := s.opener(x.kind)
	if err != nil {
		return err
	}
	v, err := opener.Open(ctx, sealed[0])
	if err != nil {
		return err
	}
	return v.Expose(func(b []byte) error { return checkMarker(b, x.tenant, x.kind) })
}

func (s *store) replace(actor context.Context, x stored) error {
	sealer, err := s.sealer()
	if err != nil {
		return err
	}
	v, err := newMarker(x.tenant, x.kind)
	if err != nil {
		return err
	}
	return tenancy.InTenantTx(actor, s.app, x.tenant, func(tx pgx.Tx) error {
		return sealer.Replace(actor, tx, x.id, x.kind, v)
	})
}

// renewAll replaces every secret once.
func (s *store) renewAll(ctx context.Context, tenants []uuid.UUID, kinds []secret.Kind, out io.Writer) error {
	all, err := s.list(ctx, tenants, kinds)
	if err != nil {
		return err
	}
	for _, x := range all {
		actor, err := s.as(ctx, x.tenant)
		if err != nil {
			return err
		}
		if err := s.replace(actor, x); err != nil {
			return fmt.Errorf("replace, %s: %w", x, err)
		}
	}
	_, _ = fmt.Fprintf(out, "renew: %d secrets replaced\n", len(all))
	return nil
}

// openAll reads every secret once. With ok, all must open but the number locked, whose
// wraps are gone (secret.Load doesn't find those), and the number corrupt, whose wrap
// isn't one. Else each must be refused because no key here fits. It also asks for every
// secret as each other tenant.
func (s *store) openAll(ctx context.Context, tenants []uuid.UUID, kinds []secret.Kind, ok bool, locked, corrupt int, out io.Writer) error {
	all, err := s.list(ctx, tenants, kinds)
	if err != nil {
		return err
	}
	refusals := 0
	if !ok {
		refusals = len(all)
	}
	opened, refused, gone, broken, crossed, bad := 0, 0, 0, 0, 0, 0
	for _, x := range all {
		switch err := s.read(ctx, x); {
		case err == nil:
			opened++
		case errors.Is(err, open.ErrKeyUnavailable):
			refused++
		case errors.Is(err, secret.ErrNotFound):
			gone++
		case errors.Is(err, open.ErrCorrupt):
			broken++
		default:
			bad++
			_, _ = fmt.Fprintf(out, "open: FAILED %s: %v\n", x, err)
		}
		for _, other := range tenants {
			if other == x.tenant {
				continue
			}
			crossed++
			if err := s.read(ctx, stored{other, x.kind, x.id}); !errors.Is(err, secret.ErrNotFound) {
				bad++
				_, _ = fmt.Fprintf(out, "open: FAILED %s, asked for by tenant %s: got %v, want not found\n", x, other, err)
			}
		}
	}
	_, _ = fmt.Fprintf(out, "open: %d opened, %d refused because no key here fits (want %d), %d without a wrap (want %d), %d with a damaged one (want %d); %d reads by another tenant, %d calls with another answer than expected\n",
		opened, refused, refusals, gone, locked, broken, corrupt, crossed, bad)
	if bad > 0 || refused != refusals || gone != locked || broken != corrupt {
		return errors.New("not as expected")
	}
	return nil
}

// tally counts the calls of the loop.
type tally struct{ reads, replaces, failed atomic.Int64 }

// loop reads every secret and replaces the first of each tenant and kind, all at the
// same time, until the file stop exists. The others keep their wraps, so a rotation
// has something to do. A failed call is printed and counted, and the loop goes on.
func (s *store) loop(ctx context.Context, tenants []uuid.UUID, kinds []secret.Kind, stop string, out io.Writer) error {
	all, err := s.list(ctx, tenants, kinds)
	if err != nil {
		return err
	}
	var (
		t    tally
		wg   sync.WaitGroup
		mu   sync.Mutex
		done = make(chan struct{})
	)
	every := func(d time.Duration, what string, x stored, n *atomic.Int64, call func() error) {
		wg.Go(func() {
			tick := time.NewTicker(d)
			defer tick.Stop()
			for {
				select {
				case <-done:
					return
				case <-tick.C:
				}
				n.Add(1)
				if err := call(); err != nil {
					t.failed.Add(1)
					mu.Lock()
					_, _ = fmt.Fprintf(out, "loop: FAILED %s, %s, at %s: %v\n", what, x, time.Now().UTC().Format(time.RFC3339), err)
					mu.Unlock()
				}
			}
		})
	}
	actors := map[uuid.UUID]context.Context{}
	for _, tenant := range tenants {
		if actors[tenant], err = s.as(ctx, tenant); err != nil {
			return err
		}
	}
	for i, x := range all {
		every(100*time.Millisecond, "read", x, &t.reads, func() error { return s.read(ctx, x) })
		if i == 0 || all[i-1].tenant != x.tenant || all[i-1].kind != x.kind {
			every(500*time.Millisecond, "replace", x, &t.replaces, func() error { return s.replace(actors[x.tenant], x) })
		}
	}
	mu.Lock()
	_, _ = fmt.Fprintf(out, "loop: started on %d secrets\n", len(all))
	mu.Unlock()
	err = waitFor(ctx, stop)
	close(done)
	wg.Wait()
	_, _ = fmt.Fprintf(out, "loop: %d reads, %d replaces, %d failed\n", t.reads.Load(), t.replaces.Load(), t.failed.Load())
	switch {
	case err != nil:
		return err
	case t.failed.Load() > 0:
		return fmt.Errorf("%d calls failed", t.failed.Load())
	case t.reads.Load() == 0 || t.replaces.Load() == 0:
		return errors.New("the loop was stopped before it read and replaced a secret")
	}
	return nil
}

// waitFor returns nil once the file exists.
func waitFor(ctx context.Context, file string) error {
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		if _, err := os.Stat(file); err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%s never appeared: %w", file, ctx.Err())
		case <-tick.C:
		}
	}
}
