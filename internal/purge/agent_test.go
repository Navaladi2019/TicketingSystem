package purge

import (
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// keyRuns are n runs of one tenant; the last byte of their ids counts from from.
func keyRuns(from byte, n int) []runID {
	out := make([]runID, n)
	for i := range out {
		out[i] = runID{Tenant: uuid.UUID{0: 0x0a}, Run: uuid.UUID{15: from + byte(i)}}
	}
	return out
}

func keysResult(t *testing.T, s script) (Result, *batchDB, string) {
	t.Helper()
	s.locked = true
	db := &batchDB{s: s}
	p, logs := newTestPurger(t, db, Options{})
	return p.purgeKeys(t.Context()), db, logs.String()
}

// A text stored meanwhile refuses its run's key. The other keys of the batch
// still go, and the next search starts after the batch, so that the refused run
// can't hold up those behind it.
func TestPurgeKeysSkipsARunWithALateText(t *testing.T) {
	first, second := keyRuns(1, keyBatch), keyRuns(100, 3)
	r, db, logs := keysResult(t, script{keys: [][]runID{first, second}, refused: []byte{1, 7, keyBatch, 101}})
	if r.Err != nil || r.Skipped || r.Deleted != keyBatch+3-4 {
		t.Errorf("result %+v, want %d deleted", r, keyBatch+3-4)
	}
	if len(db.afters) != 2 || db.afters[0] != (runID{}) || db.afters[1] != first[keyBatch-1] {
		t.Errorf("searched after %v, want the start, then the first batch's last run", db.afters)
	}
	if db.begins != 2 {
		t.Errorf("%d transactions, want 2", db.begins)
	}
	if got := strings.Count(logs, "purge left a key"); got != 4 {
		t.Errorf("%d keys logged as left, want 4:\n%s", got, logs)
	}
}

// A batch whose transaction fails counts none of its keys.
func TestPurgeKeysFailures(t *testing.T) {
	for _, c := range []struct {
		name string
		s    script
		want string
	}{
		{"search", script{queryErr: errBoom}, "find keys: boom"},
		{"savepoint", script{savepointErr: errBoom}, "delete: boom"},
		{"delete", script{deleteErr: errBoom}, "delete: boom"},
		{"commit", script{commitErr: errBoom}, "commit: boom"},
	} {
		c.s.keys = [][]runID{keyRuns(1, 2)}
		if r, _, _ := keysResult(t, c.s); !errors.Is(r.Err, errBoom) || r.Err.Error() != c.want || r.Deleted != 0 {
			t.Errorf("%s: %+v, want %q and none deleted", c.name, r, c.want)
		}
	}
}

func TestPurgeKeysSkippedWhileLocked(t *testing.T) {
	p, _ := newTestPurger(t, &batchDB{}, Options{})
	if r := p.purgeKeys(t.Context()); !r.Skipped || r.Err != nil {
		t.Errorf("%+v, want skipped", r)
	}
}
