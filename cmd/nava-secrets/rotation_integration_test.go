//go:build integration

package main

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
)

// The cases T12 to T29 are named after the spikes in docs/adr/ADR-023/spikes.

const inbound = secret.KindInboundHMAC

// rotation is a store with an old and a new inbound key.
type rotation struct {
	*store
	old, new       keyFiles
	oldKey, newKey *secret.Sealer // nava-core before and after step 3
	service        *open.Opener   // holds both private halves (step 2)
	names          map[string]string
}

func newRotation(t *testing.T) *rotation {
	t.Helper()
	r := &rotation{store: newStore(t), old: newKeyFiles(t, secret.PairInbound), new: newKeyFiles(t, secret.PairInbound)}
	r.oldKey, r.newKey = sealerFor(t, r.old), sealerFor(t, r.new)
	r.service = openerFor(t, r.old, r.new)
	r.names = map[string]string{r.old.id: "old", r.new.id: "new"}
	return r
}

func (r *rotation) rekeyWith(t *testing.T, rot *rotator) (int, error) {
	t.Helper()
	to, err := secret.ReadPublicFile(r.new.public, r.new.pair)
	if err != nil {
		t.Fatal(err)
	}
	return rot.rekey(t.Context(), r.new.pair, openerFor(t, r.old), to)
}

func (r *rotation) env() env {
	return env{"NAVA_SECRETS_DATABASE_URL": roleURL("nava_rekey"), "NAVA_SECRETS_PRIVATE_FILE": r.old.private}
}

func rekeyArgs(k keyFiles) []string {
	return []string{"rekey", "--pair", string(k.pair), "--to", k.public, "--expect", k.id}
}

func dropArgs(old, target keyFiles) []string {
	return []string{"drop", "--pair", string(old.pair), "--old", old.id, "--target", target.id}
}

// must runs a command that has to finish cleanly.
func (r *rotation) must(t *testing.T, args []string) {
	t.Helper()
	if code, lines := cli(t, r.env(), args...); code != exitDone {
		t.Fatalf("%v: exit %d, %v", args, code, lines)
	}
}

// both gives a secret a wrap under both keys.
func (r *rotation) both(t *testing.T) secret.Ref {
	t.Helper()
	id := r.put(t, r.oldKey, inbound)
	r.must(t, rekeyArgs(r.new))
	return id
}

func (r *rotation) check(t *testing.T, id secret.Ref, wraps string) {
	t.Helper()
	if got := r.wraps(t, id, r.names); got != wraps {
		t.Errorf("wraps = %s, want %s", got, wraps)
	}
	if wraps == "none" {
		return
	}
	if err := r.opens(r.service, id, inbound); err != nil {
		t.Errorf("the service can't use the secret: %v", err)
	}
}

func reasons(t *testing.T, out string) []string {
	t.Helper()
	var got []string
	for _, l := range logLines(t, out) {
		if l["msg"] == "secret skipped" {
			got = append(got, l["reason"].(string))
		}
	}
	return got
}

// T12: a Replace whose snapshot is older than a new wrap. In REPEATABLE READ it
// would miss that wrap, so it is refused and writes nothing.
func TestT12StrictReplaceDuringRekey(t *testing.T) {
	r := newRotation(t)
	id := r.put(t, r.oldKey, inbound)
	cfg := r.app.Config()
	cfg.ConnConfig.RuntimeParams["default_transaction_isolation"] = "repeatable read"
	strict, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer strict.Close()
	err = r.request(strict, func(tx pgx.Tx) error {
		var n int
		if err := tx.QueryRow(r.ctx, "SELECT count(*) FROM tenant_secret_key").Scan(&n); err != nil { // takes the snapshot
			return err
		}
		r.must(t, rekeyArgs(r.new))
		return r.newKey.Replace(r.ctx, tx, id, inbound, value("lost"))
	})
	if !errors.Is(err, secret.ErrIsolation) {
		t.Errorf("Replace: %v, want ErrIsolation", err)
	}
	r.check(t, id, "old@1 new@1")
}

// T13: a late nava-core replica still locks with the old key while the drop
// runs. The drop leaves its wrap, and the next round moves the secret.
func TestT13LateReplica(t *testing.T) {
	r := newRotation(t)
	id := r.both(t)
	g := newGate("commit")
	late := openPool(t, "nava_app", g)
	done := make(chan error, 1)
	go func() { done <- r.replace(late, r.oldKey, id, inbound) }()
	g.wait(t)
	rot, out := newTestRotator(t, nil)
	code, err := rot.drop(t.Context(), r.old.id, r.new.id)
	if err != nil || code != exitSkipped || !slices.Equal(reasons(t, out.String()), []string{"lock_timeout"}) {
		t.Errorf("drop beside the Replace: exit %d, %v, %s; want 3 for lock_timeout", code, err, out)
	}
	g.open()
	if err := <-done; err != nil {
		t.Errorf("the replica's Replace failed: %v", err)
	}
	r.check(t, id, "old@2")
	if code, _ := cli(t, r.env(), dropArgs(r.old, r.new)...); code != exitSkipped {
		t.Errorf("drop of the only wrap: exit %d, want %d", code, exitSkipped)
	}
	r.check(t, id, "old@2")
	r.must(t, rekeyArgs(r.new))
	r.must(t, dropArgs(r.old, r.new))
	r.check(t, id, "new@2")
}

// T15d: a Replace pauses before it adds its own wrap, for longer than
// PostgreSQL's deadlock_timeout of 1 s, while the rekey waits for its row.
// Without lock_timeout the rekey would still wait then, holding the same new
// wrap, and PostgreSQL would cancel the customer's Replace as the deadlock's
// victim. With it, the rekey has given way.
func TestT15dRekeyInsideReplace(t *testing.T) {
	r := newRotation(t)
	id := r.put(t, r.oldKey, inbound)
	// Listed before the Replace starts, so the rekey still tries version 1.
	rekeyGate := newGate("begin")
	rot, out := newTestRotator(t, rekeyGate)
	rot.wait = 2 * time.Second // so that the second pass comes after the Replace
	type result struct {
		code int
		err  error
	}
	rekeyed := make(chan result, 1)
	go func() {
		code, err := r.rekeyWith(t, rot)
		rekeyed <- result{code, err}
	}()
	rekeyGate.wait(t)

	replaceGate := newGate("INSERT INTO tenant_secret_key")
	replaced := make(chan error, 1)
	go func() { replaced <- r.replace(openPool(t, "nava_app", replaceGate), r.newKey, id, inbound) }()
	replaceGate.wait(t)
	rekeyGate.open()
	r.waits(t, "nava_rekey")
	time.Sleep(1500 * time.Millisecond) // the pause itself: past deadlock_timeout
	replaceGate.open()
	if err := <-replaced; err != nil {
		t.Errorf("Replace failed: %v", err)
	}
	if got := <-rekeyed; got.err != nil || got.code != exitDone {
		t.Errorf("rekey: exit %d, %v, %s", got.code, got.err, out)
	}
	r.check(t, id, "new@2")
}

// A secret that is replaced or deleted after the rekey has listed it. The
// foreign key refuses the wrap made for the old version, and the next pass sees
// what is there now.
func TestSecretChangedSinceListed(t *testing.T) {
	r := newRotation(t)
	replaced, deleted := r.put(t, r.oldKey, inbound), r.put(t, r.oldKey, inbound)
	g := newGate("begin")
	rot, out := newTestRotator(t, g)
	rekeyed := make(chan error, 1)
	go func() {
		code, err := r.rekeyWith(t, rot)
		if err == nil && code != exitDone {
			err = fmt.Errorf("exit %d", code)
		}
		rekeyed <- err
	}()
	g.wait(t)
	// By a late replica, so version 2 has a wrap under the old key only.
	err := errors.Join(r.replace(r.app, r.oldKey, replaced, inbound),
		r.request(r.app, func(tx pgx.Tx) error { return secret.Delete(r.ctx, tx, deleted) }))
	g.open()
	if err := errors.Join(err, <-rekeyed); err != nil {
		t.Errorf("%v, %s", err, out)
	}
	r.check(t, replaced, "old@2 new@2")
	r.check(t, deleted, "none")
}

// T16a: a Delete while a rekey's wrap is not yet committed. It waits for the
// wrap and deletes it too.
func TestT16aDeleteDuringRekey(t *testing.T) {
	r := newRotation(t)
	id := r.put(t, r.oldKey, inbound)
	g := newGate("commit")
	rot, _ := newTestRotator(t, g)
	rekeyed := make(chan error, 1)
	go func() { _, err := r.rekeyWith(t, rot); rekeyed <- err }()
	g.wait(t)
	deleted := make(chan error, 1)
	go func() {
		deleted <- r.request(r.app, func(tx pgx.Tx) error { return secret.Delete(r.ctx, tx, id) })
	}()
	r.waits(t, "nava_app")
	g.open()
	if err := errors.Join(<-rekeyed, <-deleted); err != nil {
		t.Error(err)
	}
	r.check(t, id, "none")
	if n := r.one(t, "SELECT count(*)::text FROM tenant_secret WHERE id = $1", id); n != "0" {
		t.Error("the secret is still there")
	}
}

// T17: one customer transaction replaces two secrets in the other order than
// the drop goes through them. With one secret per transaction the drop never
// holds one while it waits for the other.
func TestT17DropAgainstTwoReplaces(t *testing.T) {
	r := newRotation(t)
	first, second := r.put(t, r.oldKey, inbound), r.both(t)
	if first.String() > second.String() {
		first, second = second, first
	}
	rot, out := newTestRotator(t, nil)
	dropped := make(chan struct{})
	if err := r.request(r.app, func(tx pgx.Tx) error {
		if err := r.newKey.Replace(r.ctx, tx, second, inbound, value("secret")); err != nil {
			return err
		}
		go func() {
			defer close(dropped)
			if _, err := rot.drop(t.Context(), r.old.id, r.new.id); err != nil {
				t.Errorf("drop: %v", err)
			}
		}()
		r.waits(t, "nava_rekey") // the first is done, it waits for the second
		return r.newKey.Replace(r.ctx, tx, first, inbound, value("secret"))
	}); err != nil {
		t.Errorf("the customer's transaction failed: %v", err)
	}
	<-dropped
	if strings.Contains(out.String(), "deadlock") {
		t.Errorf("deadlock: %s", out)
	}
	r.must(t, dropArgs(r.old, r.new))
	r.check(t, first, "new@2")
	r.check(t, second, "new@2")
}

// T24: after a cancelled move, a secret has its old wrap and one that only the
// other copy of the platform opens. That one doesn't make the old one safe to
// drop.
func TestT24DropNeedsTheTargetKey(t *testing.T) {
	r := newRotation(t)
	id := r.put(t, r.oldKey, inbound)
	pod := newKeyFiles(t, secret.PairInbound)
	r.names[pod.id] = "pod"
	r.must(t, rekeyArgs(pod))
	code, lines := cli(t, r.env(), dropArgs(r.old, r.new)...)
	if code != exitSkipped || len(lines) != 2 || lines[0]["reason"] != noTargetWrap || lines[0]["secret_id"] != id.String() ||
		lines[1]["skipped"] != 1.0 || lines[1]["changed"] != 0.0 || lines[1]["passes"] != 3.0 {
		t.Errorf("exit %d, %v; want 3 and the secret with its reason", code, lines)
	}
	r.check(t, id, "old@1 pod@1")
}

// T25: two opposite drops at once would each see the other's wrap and delete
// both. The lock makes the second one wait, and look again.
func TestT25OppositeDrops(t *testing.T) {
	r := newRotation(t)
	id := r.both(t)
	g := newGate("commit")
	one, _ := newTestRotator(t, g)
	two, out := newTestRotator(t, nil)
	first := make(chan error, 1)
	go func() { _, err := one.drop(t.Context(), r.old.id, r.new.id); first <- err }()
	g.wait(t)
	second := make(chan error, 1)
	go func() {
		code, err := two.drop(t.Context(), r.new.id, r.old.id)
		if err == nil && code != exitSkipped {
			err = fmt.Errorf("exit %d, want %d", code, exitSkipped)
		}
		second <- err
	}()
	r.waits(t, "nava_rekey")
	g.open()
	if err := errors.Join(<-first, <-second); err != nil {
		t.Error(err)
	}
	if got := reasons(t, out.String()); len(got) != 1 {
		t.Errorf("the second drop skipped %v, want the one secret", got)
	}
	r.check(t, id, "new@1")
}

// T28c: in REPEATABLE READ even the lock doesn't help, because the second drop
// keeps the snapshot from before it waited. Both must be refused.
func TestT28cRepeatableReadIsRefused(t *testing.T) {
	r := newRotation(t)
	id := r.both(t)
	for _, keys := range [][2]string{{r.old.id, r.new.id}, {r.new.id, r.old.id}} {
		rot, _ := newTestRotator(t, nil)
		rot.isolation = pgx.RepeatableRead
		if _, err := rot.drop(t.Context(), keys[0], keys[1]); !errors.Is(err, errIsolation) {
			t.Errorf("drop: %v, want errIsolation", err)
		}
	}
	rot, _ := newTestRotator(t, nil)
	rot.isolation = pgx.Serializable
	other := newKeyFiles(t, secret.PairInbound)
	to, err := secret.ReadPublicFile(other.public, other.pair)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rot.rekey(t.Context(), other.pair, openerFor(t, r.old), to); !errors.Is(err, errIsolation) {
		t.Errorf("rekey: %v, want errIsolation", err)
	}
	r.check(t, id, "old@1 new@1")
}

// T29: a nava-secrets session that is killed or freezes in the middle of its
// transaction, while a Replace waits for it.
func TestT29DeadSession(t *testing.T) {
	for name, tc := range map[string]struct {
		kill bool
		max  time.Duration
	}{
		"killed": {true, 4 * time.Second},
		// 5 s until PostgreSQL ends the session, and room for a slow machine.
		"frozen": {false, 9 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRotation(t)
			id := r.put(t, r.oldKey, inbound)
			g := newGate("commit")
			rot, _ := newTestRotator(t, g)
			rekeyed := make(chan error, 1)
			go func() { _, err := r.rekeyWith(t, rot); rekeyed <- err }()
			g.wait(t)
			start := time.Now()
			replaced := make(chan error, 1)
			go func() { replaced <- r.replace(r.app, r.newKey, id, inbound) }()
			r.waits(t, "nava_app")
			if tc.kill {
				r.exec(t, "SELECT pg_terminate_backend(pid) FROM pg_stat_activity WHERE usename = 'nava_rekey'")
			}
			select {
			case err := <-replaced:
				if err != nil {
					t.Errorf("Replace: %v", err)
				}
				if took := time.Since(start); took > tc.max {
					t.Errorf("Replace took %s, want at most %s", took, tc.max)
				}
			case <-time.After(30 * time.Second):
				t.Error("Replace is still waiting after 30 s")
			}
			g.open()
			if err := <-rekeyed; err == nil {
				t.Error("the dead session's rekey reported success")
			}
			r.check(t, id, "new@2")
			r.must(t, rekeyArgs(r.new)) // the lock is free again
		})
	}
}

// killer cancels a run before the nth statement that starts with match.
type killer struct {
	match  string
	left   int
	cancel context.CancelFunc
}

func (k *killer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(d.SQL, k.match) {
		if k.left--; k.left == 0 {
			k.cancel()
		}
	}
	return ctx
}

func (k *killer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// Stopping a run at any secret, before or after its commit, and running it
// again ends where one undisturbed run does.
func TestRunStoppedAnywhereAndRepeated(t *testing.T) {
	r := newRotation(t)
	const secrets = 4
	for _, match := range []string{"commit", "begin"} {
		for n := 1; n <= secrets; n++ {
			r.exec(t, "TRUNCATE tenant_secret, tenant_secret_key")
			var ids []secret.Ref
			for range secrets {
				ids = append(ids, r.put(t, r.oldKey, inbound))
			}
			stopped := func(do func(context.Context, *rotator) error) {
				ctx, cancel := context.WithCancel(t.Context())
				defer cancel()
				rot, _ := newTestRotator(t, &killer{match: match, left: n, cancel: cancel})
				if err := do(ctx, rot); !errors.Is(err, context.Canceled) {
					t.Errorf("%s %d: the stopped run returned %v", match, n, err)
				}
				for _, id := range ids {
					if err := r.opens(r.service, id, inbound); err != nil {
						t.Errorf("%s %d: after the stop: %v", match, n, err)
					}
				}
			}
			to, err := secret.ReadPublicFile(r.new.public, r.new.pair)
			if err != nil {
				t.Fatal(err)
			}
			stopped(func(ctx context.Context, rot *rotator) error {
				_, err := rot.rekey(ctx, r.new.pair, openerFor(t, r.old), to)
				return err
			})
			r.must(t, rekeyArgs(r.new))
			for _, id := range ids {
				r.check(t, id, "old@1 new@1")
			}
			stopped(func(ctx context.Context, rot *rotator) error {
				_, err := rot.drop(ctx, r.old.id, r.new.id)
				return err
			})
			r.must(t, dropArgs(r.old, r.new))
			for _, id := range ids {
				r.check(t, id, "new@1")
			}
		}
	}
}

// CI-K5: steps 1 to 6 of a rotation, for each pair, while customers and
// services use the store. CI-K6: the rows from before it, as in a backup.
func TestRotationUnderUse(t *testing.T) {
	for _, pair := range []secret.Pair{secret.PairInbound, secret.PairOutbound} {
		t.Run(string(pair), func(t *testing.T) { rotateUnderUse(t, pair) })
	}
}

func rotateUnderUse(t *testing.T, pair secret.Pair) {
	s := newStore(t)
	otherPair := secret.PairInbound
	if pair == otherPair {
		otherPair = secret.PairOutbound
	}
	kind := kindOf(pair)
	old, other := newKeyFiles(t, pair), newKeyFiles(t, otherPair)
	oldSealer := sealerFor(t, old, other)
	var ids []secret.Ref
	for range 20 {
		ids = append(ids, s.put(t, oldSealer, kind))
		s.put(t, oldSealer, kindOf(otherPair))
	}
	otherBefore := s.all(t, otherPair)
	var backup []secret.Sealed
	for _, id := range ids {
		sealed, err := s.load(id, kind)
		if err != nil {
			t.Fatal(err)
		}
		backup = append(backup, sealed)
	}

	// A restart of nava-core or of the service lets its requests finish first.
	var (
		mu      sync.RWMutex
		sealer  = oldSealer
		service = openerFor(t, old)
		calls   atomic.Int64
		stop    = make(chan struct{})
		wg      sync.WaitGroup
	)
	restart := func(change func()) { mu.Lock(); defer mu.Unlock(); change() }
	loop := func(what string, call func(rng *rand.Rand) error) {
		wg.Go(func() {
			rng := rand.New(rand.NewPCG(1665, uint64(len(what))))
			for {
				select {
				case <-stop:
					return
				default:
				}
				mu.RLock()
				err := call(rng)
				mu.RUnlock()
				calls.Add(1)
				if err != nil {
					t.Errorf("%s: %v", what, err)
					return
				}
			}
		})
	}
	any := func(rng *rand.Rand) secret.Ref { return ids[rng.IntN(len(ids))] }
	loop("load", func(rng *rand.Rand) error { return s.opens(service, any(rng), kind) })
	loop("replace", func(rng *rand.Rand) error { return s.replace(s.app, sealer, any(rng), kind) })
	loop("put and delete", func(*rand.Rand) error {
		var id secret.Ref
		if err := s.request(s.app, func(tx pgx.Tx) (err error) {
			id, err = sealer.Put(s.ctx, tx, kind, value("secret"))
			return err
		}); err != nil {
			return err
		}
		if err := s.opens(service, id, kind); err != nil {
			return err
		}
		return s.request(s.app, func(tx pgx.Tx) error { return secret.Delete(s.ctx, tx, id) })
	})
	// used waits until the customers have made some more calls.
	used := func() {
		for target, deadline := calls.Load()+30, time.Now().Add(30*time.Second); calls.Load() < target; time.Sleep(time.Millisecond) {
			if t.Failed() || time.Now().After(deadline) {
				return
			}
		}
	}
	e := env{"NAVA_SECRETS_DATABASE_URL": roleURL("nava_rekey"), "NAVA_SECRETS_PRIVATE_FILE": old.private}
	// repeat runs a command until it skips nothing, as the operator is told to.
	repeat := func(args []string) {
		for range 20 {
			code, lines := cli(t, e, args...)
			if code == exitDone {
				return
			}
			if code != exitSkipped {
				t.Errorf("%v: exit %d, %v", args, code, lines)
				return
			}
		}
		t.Errorf("%v still skips secrets after 20 runs", args)
	}

	used()
	next := newKeyFiles(t, pair)                          // step 1
	restart(func() { service = openerFor(t, old, next) }) // step 2
	used()
	restart(func() { sealer = sealerFor(t, next, other) }) // step 3
	used()
	repeat(rekeyArgs(next)) // step 4
	used()
	repeat(dropArgs(old, next)) // step 5
	if code, lines := cli(t, e, "status", "--expect", next.id, "--expect", other.id); code != exitDone {
		t.Errorf("status: exit %d, %v", code, lines)
	}
	restart(func() { service = openerFor(t, next) }) // step 6
	used()
	close(stop)
	wg.Wait()
	t.Logf("%d calls during the rotation", calls.Load())

	if n := s.one(t, "SELECT count(*)::text FROM tenant_secret_key WHERE kek_id = $1", old.id); n != "0" {
		t.Errorf("%s wraps left under the old key", n)
	}
	for _, id := range ids {
		if err := s.opens(service, id, kind); err != nil {
			t.Errorf("after the rotation: %v", err)
		}
	}
	if s.all(t, otherPair) != otherBefore {
		t.Error("the other pair's rows changed")
	}
	oldService := openerFor(t, old)
	for _, sealed := range backup { // CI-K6
		if _, err := oldService.Open(t.Context(), sealed); err != nil {
			t.Errorf("a row from the backup doesn't open with the old key: %v", err)
		}
		if _, err := service.Open(t.Context(), sealed); !errors.Is(err, open.ErrKeyUnavailable) {
			t.Errorf("a row from the backup with the new key: %v, want ErrKeyUnavailable", err)
		}
	}
}

// A secret that is locked in all three passes is reported, and exit 3 asks for
// another run. The other secrets are done.
func TestSecretLockedInEveryPass(t *testing.T) {
	r := newRotation(t)
	locked, free := r.put(t, r.oldKey, inbound), r.put(t, r.oldKey, inbound)
	tx, err := r.super.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	if _, err := tx.Exec(t.Context(), "SELECT 1 FROM tenant_secret WHERE id = $1 FOR UPDATE", locked); err != nil {
		t.Fatal(err)
	}
	code, lines := cli(t, r.env(), rekeyArgs(r.new)...)
	if code != exitSkipped || len(lines) != 2 || lines[0]["secret_id"] != locked.String() || lines[0]["tenant_id"] != r.tenant.String() ||
		lines[0]["reason"] != "lock_timeout" || lines[1]["changed"] != 1.0 || lines[1]["skipped"] != 1.0 || lines[1]["passes"] != 3.0 {
		t.Errorf("exit %d, %v", code, lines)
	}
	r.check(t, locked, "old@1")
	r.check(t, free, "old@1 new@1")
	if err := tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	r.must(t, rekeyArgs(r.new))
	r.check(t, locked, "old@1 new@1")
}

// One secret that can't be rewrapped doesn't stop the others.
func TestRekeySkipsWhatItCannotOpen(t *testing.T) {
	r := newRotation(t)
	bare, corrupt, foreign, good := r.put(t, r.oldKey, inbound), r.put(t, r.oldKey, inbound), r.put(t, r.oldKey, inbound), r.put(t, r.oldKey, inbound)
	r.exec(t, "DELETE FROM tenant_secret_key WHERE secret_id = $1", bare)
	r.exec(t, "UPDATE tenant_secret_key SET wrapped_dek = sha512('x') WHERE secret_id = $1", corrupt)
	r.exec(t, "UPDATE tenant_secret_key SET kek_id = 'inbound:local:s1:00000000000000000000000000000000' WHERE secret_id = $1", foreign)
	code, lines := cli(t, r.env(), rekeyArgs(r.new)...)
	got := map[any]any{}
	for _, l := range lines {
		if l["msg"] == "secret skipped" {
			got[l["secret_id"]] = l["reason"]
		}
	}
	if code != exitSkipped || len(got) != 3 || got[bare.String()] != noUsableWrap || got[corrupt.String()] != corruptWrap || got[foreign.String()] != noUsableWrap {
		t.Errorf("exit %d, %v", code, lines)
	}
	r.check(t, good, "old@1 new@1")
}

// More secrets than a page holds, of two tenants, in one pass.
func TestRotationPagesThroughAll(t *testing.T) {
	r := newRotation(t)
	const each = 130
	id := r.put(t, r.oldKey, inbound)
	tenant2, _ := r.customer(t)
	for _, tenant := range []uuid.UUID{r.tenant, tenant2} {
		// Not real wraps, so rekey reports each of them once.
		if err := pgx.BeginFunc(t.Context(), r.super, func(tx pgx.Tx) error {
			for _, sql := range []string{
				"SET LOCAL session_replication_role = replica",
				fmt.Sprintf("INSERT INTO tenant_secret (tenant_id, id, kind, version, ciphertext) SELECT '%s', gen_random_uuid(), 'inbound_hmac', 1, sha256('x') FROM generate_series(1, %d)", tenant, each),
			} {
				if _, err := tx.Exec(t.Context(), sql); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	code, lines := cli(t, r.env(), rekeyArgs(r.new)...)
	last := lines[len(lines)-1]
	if code != exitSkipped || last["skipped"] != 2.0*each || last["changed"] != 1.0 {
		t.Errorf("rekey: exit %d, %v; want %d skipped and 1 changed", code, last, 2*each)
	}
	r.check(t, id, "old@1 new@1")
	r.exec(t, `INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek)
		SELECT s.tenant_id, s.id, k, 1, sha512('w') FROM tenant_secret s, unnest(ARRAY[$1, $2]::text[]) k ON CONFLICT DO NOTHING`, r.old.id, r.new.id)
	code, lines = cli(t, r.env(), dropArgs(r.old, r.new)...)
	if code != exitDone || lines[0]["changed"] != 2.0*each+1 {
		t.Errorf("drop: exit %d, %v; want %d changed", code, lines, 2*each+1)
	}
}

// statements records what a run sends.
type statements struct{ sql []string }

func (s *statements) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	s.sql = append(s.sql, d.SQL)
	return ctx
}

func (*statements) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// D11's order in each transaction, and nothing of it left on the connection.
func TestTransactionOrderAndLimits(t *testing.T) {
	r := newRotation(t)
	r.put(t, r.oldKey, inbound)
	rec := &statements{}
	rot, _ := newTestRotator(t, rec)
	if code, err := r.rekeyWith(t, rot); err != nil || code != exitDone {
		t.Fatalf("exit %d, %v", code, err)
	}
	begin := slices.IndexFunc(rec.sql, func(s string) bool { return strings.HasPrefix(s, "begin") })
	if begin < 0 {
		t.Fatalf("no transaction in %q", rec.sql)
	}
	want := []string{
		"begin isolation level read committed",
		"SET LOCAL lock_timeout = '200ms'", "SET LOCAL idle_in_transaction_session_timeout = '5s'", "SET LOCAL statement_timeout = '5s'",
		"SELECT current_setting('transaction_isolation')", "SELECT pg_advisory_xact_lock($1)", addWrapSQL, "commit",
	}
	if got := rec.sql[begin:min(begin+len(want), len(rec.sql))]; !slices.Equal(got, want) {
		t.Errorf("statements:\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	var left string
	if err := rot.pool.QueryRow(t.Context(), `SELECT concat_ws(' ', current_setting('lock_timeout'), current_setting('idle_in_transaction_session_timeout'),
		current_setting('statement_timeout'), (SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND pid = pg_backend_pid()))`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != "0 0 0 0" {
		t.Errorf("limits and locks left on the connection: %s", left)
	}
}

// CI-K10: status exits 4 for each of its findings, and 0 on a clean store.
func TestStatus(t *testing.T) {
	r := newRotation(t)
	out := newKeyFiles(t, secret.PairOutbound)
	sealer := sealerFor(t, r.new, out)
	expect := []string{"status", "--expect", r.new.id, "--expect", out.id}
	id := r.put(t, sealer, inbound)
	r.put(t, sealer, secret.KindAIModelKey)

	run := func(args ...string) (int, map[string]float64, []map[string]any) {
		code, lines := cli(t, r.env(), args...)
		found := map[string]float64{}
		for _, l := range lines {
			if l["msg"] == "finding" {
				found[l["finding"].(string)] = l["count"].(float64)
			}
		}
		return code, found, lines
	}
	code, found, lines := run(expect...)
	if code != exitDone || len(found) != 4 {
		t.Errorf("clean store: exit %d, %v", code, lines)
	}
	wraps := map[any]any{}
	for _, l := range lines {
		if l["msg"] == "wraps" {
			wraps[l["kek_id"]] = l["count"]
		}
	}
	if len(wraps) != 2 || wraps[r.new.id] != 1.0 || wraps[out.id] != 1.0 {
		t.Errorf("wraps per key: %v", wraps)
	}

	wrap := "INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) VALUES ($1, $2, $3, 1, sha512('w'))"
	for name, tc := range map[string]struct {
		change func()
		want   map[string]float64
	}{
		"no wrap": {func() { r.exec(t, "DELETE FROM tenant_secret_key WHERE secret_id = $1", id) },
			map[string]float64{findingNoWrap: 1}},
		"not rekeyed": {func() { r.exec(t, "UPDATE tenant_secret_key SET kek_id = $2 WHERE secret_id = $1", id, r.old.id) },
			map[string]float64{findingNotRekeyed: 1, findingUnexpectedKey: 1}},
		"wrong pair": {func() { r.exec(t, wrap, r.tenant, id, out.id) },
			map[string]float64{findingWrongPair: 1}},
		"unexpected key": {func() { r.exec(t, wrap, r.tenant, id, r.old.id) },
			map[string]float64{findingUnexpectedKey: 1}},
	} {
		r.exec(t, "CREATE TABLE saved AS TABLE tenant_secret_key")
		tc.change()
		code, found, lines := run(append(slices.Clone(expect), "--by-tenant")...)
		if code != exitFinding {
			t.Errorf("%s: exit %d, want %d", name, code, exitFinding)
		}
		for _, f := range findings() {
			if found[f] != tc.want[f] {
				t.Errorf("%s: %s = %v, want %v", name, f, found[f], tc.want[f])
			}
		}
		for f := range tc.want {
			if !slices.ContainsFunc(lines, func(l map[string]any) bool {
				return l["msg"] == "finding by tenant" && l["finding"] == f && l["tenant_id"] == r.tenant.String() && l["kind"] == string(inbound) && l["count"] == 1.0
			}) {
				t.Errorf("%s: no line for the tenant's %s: %v", name, f, lines)
			}
		}
		r.exec(t, "TRUNCATE tenant_secret_key")
		r.exec(t, "INSERT INTO tenant_secret_key SELECT * FROM saved")
		r.exec(t, "DROP TABLE saved")
	}
	if code, _, _ := run(expect...); code != exitDone {
		t.Errorf("restored store: exit %d", code)
	}
}

// The command refuses to run as a role that could read values, and against a
// database that is newer than itself.
func TestRefusesWrongRoleAndNewerDatabase(t *testing.T) {
	r := newRotation(t)
	id := r.put(t, r.oldKey, inbound)
	for _, role := range []string{"", "nava_app"} {
		e := r.env()
		e["NAVA_SECRETS_DATABASE_URL"] = roleURL(role)
		if code, lines := cli(t, e, rekeyArgs(r.new)...); code != exitRefused {
			t.Errorf("as %q: exit %d, %v", role, code, lines)
		}
	}
	r.exec(t, "ALTER TABLE tenant_secret DROP CONSTRAINT tenant_secret_kind_check")
	t.Cleanup(func() {
		ctx := context.WithoutCancel(t.Context())
		for _, sql := range []string{
			"TRUNCATE tenant_secret, tenant_secret_key",
			"ALTER TABLE tenant_secret ADD CONSTRAINT tenant_secret_kind_check CHECK (kind IN ('inbound_hmac', 'ai_model_key'))",
		} {
			if _, err := r.super.Exec(ctx, sql); err != nil {
				t.Error(err)
			}
		}
	})
	if err := pgx.BeginFunc(t.Context(), r.super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), "INSERT INTO tenant_secret (tenant_id, kind, version, ciphertext) VALUES ($1, 'later_kind', 1, sha256('x'))", r.tenant)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{rekeyArgs(r.new), {"status", "--expect", r.new.id}} {
		if code, lines := cli(t, r.env(), args...); code != exitError {
			t.Errorf("%s with an unknown kind: exit %d, %v", args[0], code, lines)
		}
	}
	r.check(t, id, "old@1")
}
