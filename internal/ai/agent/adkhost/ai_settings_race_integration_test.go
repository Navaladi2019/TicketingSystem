//go:build integration

package adkhost

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
)

// ADR-012-E8, E8-4: once a save is done, no check that runs after it lets a
// call through. An attempt that began before the save and waits for the run's
// row must see the saved settings, so they are read after the lock and not in
// an older snapshot.
func TestE8SavedWhileAnAttemptWaits(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for name, c := range map[string]struct {
		save string
		want agent.Failure
	}{
		"off":            {aiOff, agent.FailNotOptedIn},
		"another region": {aiOnlyUS, agent.FailNoModel},
	} {
		t.Run(name, func(t *testing.T) {
			r := aiRig(t, db, step{config: "region = 'eu'"})
			ctx, cancel := context.WithTimeout(r.as(), 30*time.Second)
			defer cancel()
			holder := db.Pool("nava_worker", func(c *pgxpool.Config) {
				c.ConnConfig.User, c.ConnConfig.Password = db.Super.Config().User, db.Super.Config().Password
			})
			tx, err := holder.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(context.Background()) }()
			if _, err := tx.Exec(ctx, "SELECT 1 FROM agent_run WHERE id = $1 FOR UPDATE", r.run.ID); err != nil {
				t.Fatal(err)
			}
			type answer struct {
				reply agent.Reply
				err   error
			}
			done := make(chan answer, 1)
			go func() {
				reply, err := agent.Turns{Runs: r.runs, Provider: r.wire, Tools: r.tools}.Ask(ctx, r.run, agent.Question{})
				done <- answer{reply, err}
			}()
			for r.Count("SELECT count(*) FROM pg_stat_activity WHERE usename = 'nava_worker' AND wait_event_type = 'Lock'") == 0 {
				select {
				case got := <-done:
					t.Fatalf("the attempt didn't wait for the run's row: %+v", got)
				case <-time.After(10 * time.Millisecond):
				}
			}
			r.save(aitest.TenantA, c.save)
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			got := <-done
			if got.err != nil || got.reply.Failure != c.want {
				t.Errorf("got %q and error %v, want %q", got.reply.Failure, got.err, c.want)
			}
			if n := r.wire.count(); n != 0 {
				t.Errorf("%d requests to the model after the save, want 0", n)
			}
		})
	}
}
