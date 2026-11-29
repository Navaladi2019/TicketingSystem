//go:build integration

package isolation

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/schemabackfill"
)

// The schema backfill's job slots through PgBouncer (TICK-1208 review). A
// slot is a session advisory lock, pg_try_advisory_lock(SlotLockClass, k),
// which belongs to the server connection, not to the client. The worker takes
// it through the session-mode nava_slots entry
// (NAVA_SCHEMA_BACKFILL_SLOT_DATABASE_URL), never through the transaction-mode
// nava entry. The suite's PgBouncer has both, with the stack's auth_query.
//
// The worker refuses to start with a slot URL naming NAVA_DATABASE_URL's
// entry (cmd/nava-worker TestSchemaBackfillSlotURLIsRequiredAndSessionPooled).
// It cannot tell a transaction pool from a session one at run time: two
// statements on one client can land on the same server connection in either
// mode, so no probe it could run proves the mode. The second test below shows
// what that check prevents.

const slotProbe = 0 // the slot the tests take: slot 0, the first a job takes

func trySlot(t *testing.T, c *pgx.Conn) bool {
	t.Helper()
	var got bool
	if err := c.QueryRow(t.Context(), `SELECT pg_try_advisory_lock($1::int4, $2::int4)`,
		schemabackfill.SlotLockClass, slotProbe).Scan(&got); err != nil {
		t.Fatal(err)
	}
	return got
}

// slotHolders is the backend pids that hold the probe slot now.
func slotHolders(t *testing.T, super *pgx.Conn) []int {
	t.Helper()
	rows, err := super.Query(t.Context(), `SELECT pid FROM pg_locks WHERE locktype = 'advisory'
		AND classid = ($1::bigint)::oid AND objid = $2 AND objsubid = 2 AND granted`, schemabackfill.SlotLockClass, slotProbe)
	if err != nil {
		t.Fatal(err)
	}
	pids, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		t.Fatal(err)
	}
	return pids
}

// waitSlotFree waits up to 5 s for nobody to hold the probe slot.
func waitSlotFree(t *testing.T, super *pgx.Conn, why string) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); len(slotHolders(t, super)) != 0; {
		if time.Now().After(deadline) {
			t.Fatalf("%s: the slot is still held by %v after 5 s", why, slotHolders(t, super))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func dial(t *testing.T, cfg *pgx.ConnConfig) *pgx.Conn {
	t.Helper()
	c, err := pgx.ConnectConfig(t.Context(), cfg)
	if err != nil {
		t.Fatalf("connect to %s as %s: %v", cfg.Database, cfg.User, err)
	}
	t.Cleanup(func() { _ = c.Close(context.Background()) })
	return c
}

// Through nava_slots, as nava_worker: a held slot is the holder's alone (a
// second client cannot take it), and closing the holder frees it (PgBouncer's
// server_reset_query, DISCARD ALL, unlocks it when the client goes), so the
// next client takes it.
func TestSlotThroughPgBouncerSessionEntry(t *testing.T) {
	super := suite.superConn(t)
	waitSlotFree(t, super, "before the test")
	holder := dial(t, suite.slotConfig("nava_worker"))
	other := dial(t, suite.slotConfig("nava_worker"))

	if !trySlot(t, holder) {
		t.Fatal("the first client through nava_slots did not get the free slot")
	}
	var pid int
	if err := holder.QueryRow(t.Context(), `SELECT pg_backend_pid()`).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	if got := slotHolders(t, super); len(got) != 1 || got[0] != pid {
		t.Fatalf("slot holders = %v, want only the holder's session %d", got, pid)
	}
	if trySlot(t, other) {
		t.Fatal("a second client through nava_slots took a slot another client holds: two jobs would share it")
	}
	if err := holder.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitSlotFree(t, super, "after the holder closed")
	if !trySlot(t, other) {
		t.Fatal("the slot freed by the holder's Close could not be taken")
	}
	if err := other.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	waitSlotFree(t, super, "after the second holder closed")
}

// What the startup check prevents: through the transaction-mode nava entry
// (one server connection for nava_worker in this suite), the lock stays on
// the pooled server connection after the client closes, and the next client
// landing there "takes" the same slot again. The slot would never be freed,
// and two jobs would hold it.
func TestSlotThroughPgBouncerTransactionEntryLeaks(t *testing.T) {
	super := suite.superConn(t)
	waitSlotFree(t, super, "before the test")
	t.Cleanup(func() {
		// End the pooled server session that kept the lock; PgBouncer opens
		// a new one for the next client.
		_, _ = super.Exec(context.Background(), `SELECT pg_terminate_backend(pid) FROM pg_locks WHERE locktype = 'advisory'
			AND classid = ($1::bigint)::oid AND objid = $2 AND objsubid = 2 AND granted`, schemabackfill.SlotLockClass, slotProbe)
	})
	first := dial(t, suite.roleConfig("nava_worker", true))
	if !trySlot(t, first) {
		t.Fatal("the first client through nava did not get the free slot")
	}
	if err := first.Close(t.Context()); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Second)
	if len(slotHolders(t, super)) != 1 {
		t.Fatalf("slot holders after Close = %v; want the pooled server connection still holding it", slotHolders(t, super))
	}
	second := dial(t, suite.roleConfig("nava_worker", true))
	if !trySlot(t, second) {
		t.Fatal("expected the second client to land on the same pooled server session and take the slot again")
	}
}
