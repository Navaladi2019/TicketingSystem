//go:build integration && recordhistories

package adkhost

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"google.golang.org/protobuf/encoding/protojson"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// recordedKey is the key of every recorded run: no secret, and it looks like none.
const recordedKey = "made-up key of a recorded run..."

// fileName makes a test case's name a file's: "1, rejected" of ci3 is ci3-1-rejected.
func fileName(test, name string) string {
	return test + "-" + strings.ReplaceAll(strings.ReplaceAll(strings.ReplaceAll(name, ",", ""), "'", ""), " ", "-")
}

// TestRecordHistories (`make agent-record-histories`) writes the recordings that
// TestReplayRecordedRuns needs and that aren't there yet.
func TestRecordHistories(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	accept := func(r *rig) { r.start().decide(true); r.ended(workerguard.ExitNext, 1) }
	type recorded struct {
		step
		script []fake.Step
		run    func(*rig)
	}
	one := []fake.Step{propose("a")}
	all := map[string]recorded{
		"accepted":                 {step{}, one, accept},
		"rejected":                 {step{}, one, func(r *rig) { r.start().decide(false); r.ended(workerguard.ExitOnRejected, 0) }},
		"continued-while-waiting":  {step{history: 12}, one, accept},
		"continued-while-settling": {step{history: 24}, []fake.Step{says("Nothing to do.")}, func(r *rig) { r.store(7); accept(r) }},
		"held-for-suspended-tenant": {step{}, one, func(r *rig) {
			r.start().f.AwaitTimer()
			r.tenantIs("suspended")
			r.decide(true)
			r.held(1)
			r.tenantIs("active")
			r.ended(workerguard.ExitNext, 1)
		}},
		"timed-out": {step{}, one, func(r *rig) {
			r.start().f.AwaitTimer()
			r.Unchecked("UPDATE ai_suggestion SET expires_at = now() WHERE run_id = $1", r.run.ID)
			r.f.FireTimers()
			r.ended(workerguard.ExitOnTimeout, 0)
		}},
		"wake-after-timeout": {step{}, one, func(r *rig) {
			r.start().f.AwaitTimer()
			r.Unchecked("UPDATE ai_suggestion SET expires_at = now() WHERE run_id = $1", r.run.ID)
			r.wake()
			r.ended(workerguard.ExitOnTimeout, 0) // and no timer fired
		}},
	}
	for name, c := range ci3Cases() {
		all[fileName("ci3", name)] = recorded{c.step, c.script, c.play}
	}
	for name, c := range ci4Cases() {
		all[fileName("ci4", name)] = recorded{c.step, c.script, c.play}
	}
	for name, c := range all {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(recordingsDir, name+".json")
			if _, err := os.Stat(file); !errors.Is(err, fs.ErrNotExist) {
				t.Skip("it is there")
			}
			r := newRig(t, db, c.step, c.script...)
			r.Unchecked("UPDATE agent_run_key SET key = $2 WHERE run_id = $1", r.run.ID, []byte(recordedKey))
			c.run(r)
			rec := recording{RunID: r.run.ID, MaxHistory: c.history, Key: recordedKey}
			for _, h := range r.histories() {
				b, err := protojson.Marshal(h)
				if err != nil {
					t.Fatal(err)
				}
				rec.Histories = append(rec.Histories, b)
			}
			rows, err := r.Super.Query(context.Background(), "SELECT mac, encoding, bytes FROM agent_payload WHERE run_id = $1 ORDER BY mac", r.run.ID)
			if err != nil {
				t.Fatal(err)
			}
			var mac, text []byte
			var encoding string
			if _, err := pgx.ForEachRow(rows, []any{&mac, &encoding, &text}, func() error {
				rec.Texts = append(rec.Texts, recordedText{base64.StdEncoding.EncodeToString(mac), encoding, base64.StdEncoding.EncodeToString(text)})
				return nil
			}); err != nil {
				t.Fatal(err)
			}
			b, err := json.MarshalIndent(rec, "", " ")
			if err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(recordingsDir, 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(file, append(b, '\n'), 0o600); err != nil {
				t.Fatal(err)
			}
		})
	}
}
