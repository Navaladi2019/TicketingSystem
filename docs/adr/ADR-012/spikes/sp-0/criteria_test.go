package spike

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/client"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/adkhost"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/rows"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

func hosts(t *testing.T, f func(t *testing.T, host string)) {
	for _, h := range []string{hostADK, hostLoop} {
		t.Run(h, func(t *testing.T) { f(t, h) })
	}
}

func requireClean(t *testing.T, ps ...*proc) {
	t.Helper()
	for _, p := range ps {
		if e := p.errors(); len(e) > 0 {
			t.Errorf("guard denials or alerts: %s", strings.Join(e, "\n"))
		}
	}
}

// The whole sample: classify, one write approved, one rejected. TA-N9 (CI-2,
// CI-5, calls visible), (a), (b converter), (c), (g zero denials), (h).
func TestSample(t *testing.T) {
	hosts(t, func(t *testing.T, host string) {
		requireNoServerDenial(t)
		w := startWorker(t, st.cur, host, queueCur)
		s := start(t, host, rows.Run{})
		s.waitPending(t, model.Escalate)
		// A wake with no decision applies nothing and keeps waiting.
		s.wake(t)
		time.Sleep(3 * time.Second)
		if n := s.effects(t, model.Escalate); n != 0 {
			t.Fatalf("a bare wake applied %d escalations", n)
		}
		s.decide(t, model.Escalate, rows.Approved)
		s.decide(t, model.Comment, rows.Rejected)
		if r := s.waitStatus(t, "done"); !strings.Contains(r.Outcome, "category=network") {
			t.Errorf("outcome %q", r.Outcome)
		}
		if a, c := s.effects(t, model.Escalate), s.effects(t, model.Comment); a != 1 || c != 0 {
			t.Errorf("effects: escalate %d, comment %d; want 1, 0", a, c)
		}
		requireClean(t, w)
		hs := s.histories(t)
		requireNoText(t, hs)
		calls := s.modelCalls(t)
		if host == hostADK {
			// Visible before it runs, and a rejected action is never scheduled.
			if a, c := scheduled(hs, model.Escalate), scheduled(hs, model.Comment); a != 1 || c != 0 {
				t.Errorf("scheduled: escalate %d, comment %d; want 1, 0", a, c)
			}
			if n := scheduled(hs, "googleadk.InvokeModel"); n != calls {
				t.Errorf("%d model calls scheduled, %d made", n, calls)
			}
			claims := 0
			for _, h := range hs {
				for _, e := range h.Events {
					if e.GetEventType() == enumspb.EVENT_TYPE_MARKER_RECORDED {
						t.Errorf("marker event: a side effect was recorded")
					}
					for _, p := range e.GetActivityTaskScheduledEventAttributes().GetInput().GetPayloads() {
						if string(p.GetMetadata()["encoding"]) == claimcheck.Encoding {
							claims++
						}
					}
				}
			}
			if claims == 0 {
				t.Error("no claim-check payload: another converter is in effect")
			}
		}
		// CI-2 and (h): replays call nothing and write nothing.
		before := s.count(t, `SELECT count(*) FROM agent_payload WHERE tenant_id = $1`)
		target := chain(t, s.target)
		for _, h := range target {
			r, _ := replay(t, st.cur, host, h)
			if r.Error != "" {
				t.Errorf("replay: %s", r.Error)
			}
			t.Logf("COST replay %s: events=%d blob_loads=%d insert_or_gets=%d rows=%d", host, len(h.Events), r.Loads, r.Saves, before)
		}
		if n := s.count(t, `SELECT count(*) FROM agent_payload WHERE tenant_id = $1`); n != before {
			t.Errorf("replay wrote %d agent_payload rows", n-before)
		}
		if n := s.modelCalls(t); n != calls {
			t.Errorf("replay made %d model calls", n-calls)
		}
	})
}

// CI-3 and (c): the process dies at each point; another process finishes the
// run with one effect per key.
func TestWorkerKilled(t *testing.T) {
	for _, point := range []string{"model", model.Escalate + ":before", model.Escalate + ":after"} {
		t.Run(point, func(t *testing.T) {
			hosts(t, func(t *testing.T, host string) {
				w1 := startWorker(t, st.cur, host, queueCur, "-crash", point)
				s := start(t, host, rows.Run{})
				if point != "model" {
					s.decide(t, model.Escalate, rows.Approved)
				}
				w1.waitCrash(t)
				w2 := startWorker(t, st.cur, host, queueCur)
				if point == "model" {
					s.decide(t, model.Escalate, rows.Approved)
				}
				s.waitPending(t, model.Comment)
				w2.kill() // the approval arrives while no worker runs
				if err := st.db.Decide(t.Context(), s.tenant, s.id, model.Comment, rows.Rejected); err != nil {
					t.Fatal(err)
				}
				s.wake(t)
				w3 := startWorker(t, st.cur, host, queueCur)
				s.waitStatus(t, "done")
				if a, c := s.effects(t, model.Escalate), s.effects(t, model.Comment); a != 1 || c != 0 {
					t.Errorf("effects: escalate %d, comment %d; want 1, 0", a, c)
				}
				requireClean(t, w1, w2, w3)
				requireNoText(t, s.histories(t))
			})
		})
	}
}

// (e) and CI-2 after continue-as-new: the run continues as new with a
// confirmation pending; the decision after it applies once, or never.
func TestContinueAsNewWhilePending(t *testing.T) {
	for _, d := range []struct {
		decision string
		want     int
	}{{rows.Approved, 1}, {rows.Rejected, 0}} {
		t.Run(d.decision, func(t *testing.T) {
			hosts(t, func(t *testing.T, host string) {
				w := startWorker(t, st.cur, host, queueCur)
				s := start(t, host, rows.Run{CANPending: true})
				s.waitPending(t, model.Escalate)
				eventually(t, "continued as new", func() bool { return len(chain(t, s.target)) > 1 })
				s.decide(t, model.Escalate, d.decision)
				s.decide(t, model.Comment, rows.Rejected)
				s.waitStatus(t, "done")
				if n := s.effects(t, model.Escalate); n != d.want {
					t.Errorf("escalate applied %d times, want %d", n, d.want)
				}
				requireClean(t, w)
				requireNoText(t, s.histories(t))
				for i, h := range chain(t, s.target) {
					if r, _ := replay(t, st.cur, host, h); r.Error != "" {
						t.Errorf("replay of run %d: %s", i, r.Error)
					}
				}
			})
		})
	}
}

// F10: a blob store slower than the SDK's one-second deadlock detector, but
// inside StoreTimeout, delays the run and fails no workflow task.
func TestSlowBlobStore(t *testing.T) {
	w := startWorker(t, st.cur, hostADK, queueCur, "-slow-store", "1200ms")
	s := start(t, hostADK, rows.Run{})
	s.decide(t, model.Escalate, rows.Approved)
	s.decide(t, model.Comment, rows.Rejected)
	s.waitStatus(t, "done")
	if n := s.effects(t, model.Escalate); n != 1 {
		t.Errorf("escalate applied %d times, want 1", n)
	}
	for _, h := range chain(t, s.target) {
		for _, e := range h.Events {
			if a := e.GetWorkflowTaskFailedEventAttributes(); a != nil {
				t.Errorf("workflow task failed: %s", a.GetFailure().GetMessage())
			}
		}
	}
	requireClean(t, w)
}

// CI-5: with the workflow's gate lost, the write activity's own read of the
// decision row still applies nothing.
func TestLostGateWritesNothing(t *testing.T) {
	startWorker(t, st.cur, hostADK, queueCur, "-ungated")
	s := start(t, hostADK, rows.Run{})
	s.waitStatus(t, "done")
	if n := scheduled(s.histories(t), model.Escalate); n != 1 {
		t.Errorf("escalate scheduled %d times: the gate was not bypassed", n)
	}
	if a, c := s.effects(t, model.Escalate), s.effects(t, model.Comment); a != 0 || c != 0 {
		t.Errorf("unapproved writes: escalate %d, comment %d", a, c)
	}
}

// CI-5: the approval timeout takes on_timeout and applies nothing.
func TestApprovalTimeout(t *testing.T) {
	hosts(t, func(t *testing.T, host string) {
		startWorker(t, st.cur, host, queueCur)
		s := start(t, host, rows.Run{TimeoutMS: 1500})
		if r := s.waitStatus(t, "done"); r.Outcome != "on_timeout" {
			t.Errorf("outcome %q", r.Outcome)
		}
		if n := s.effects(t, model.Escalate); n != 0 {
			t.Errorf("applied %d", n)
		}
	})
}

// (a), failures: a provider error that quotes the prompt reaches no history.
func TestProviderErrorText(t *testing.T) {
	hosts(t, func(t *testing.T, host string) {
		w := startWorker(t, st.cur, host, queueCur)
		s := start(t, host, rows.Run{ProviderFail: true})
		eventually(t, "closed", func() bool { return status(t, s.parent) != enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING })
		requireNoText(t, s.histories(t))
		if strings.Contains(w.log.String(), model.ProviderCanary) {
			t.Error("the worker log holds the provider's text")
		}
		t.Logf("guard lines for one failed run: %d", len(w.errors()))
	})
}

// (b): the guards wrap nava.agent.
func TestGuards(t *testing.T) {
	w := startWorker(t, st.cur, hostADK, queueCur)
	t.Run("missing header fails the run", func(t *testing.T) {
		devServerOnly(t, "the server refuses a direct start, see TestServerPolicy")
		id := adkhost.ChildID(uuid.New(), uuid.New())
		run, err := st.bare.ExecuteWorkflow(t.Context(), client.StartWorkflowOptions{ID: id, TaskQueue: queueCur},
			claimcheck.WorkflowType, adkhost.Start{RunID: uuid.New()})
		if err != nil {
			t.Fatal(err)
		}
		if err := run.Get(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "nava.TenantGuard") {
			t.Errorf("run error %v, want a guard failure", err)
		}
		if !strings.Contains(w.log.String(), "workflow_start") && !strings.Contains(w.log.String(), "missing") {
			t.Errorf("no guard denial logged: %s", w.log.String())
		}
	})
	t.Run("cross-tenant signal is dropped", func(t *testing.T) {
		s := start(t, hostADK, rows.Run{})
		s.waitPending(t, model.Escalate)
		other := workerguard.ContextWithTenant(t.Context(), uuid.New())
		if err := st.relay.SignalWorkflow(other, s.target, "", adkhost.WakeSignal, adkhost.Wake{OutboxID: uuid.New()}); err != nil {
			t.Fatal(err)
		}
		n := scheduled(chain(t, s.target), "agent.Decisions")
		time.Sleep(3 * time.Second)
		if got := scheduled(chain(t, s.target), "agent.Decisions"); got != n {
			t.Error("a cross-tenant signal woke the run")
		}
		s.wake(t)
		eventually(t, "own signal wakes", func() bool { return scheduled(chain(t, s.target), "agent.Decisions") > n })
	})
	t.Run("cross-tenant child is denied", func(t *testing.T) {
		devServerOnly(t, "spike.probe is not allow-listed, see TestServerPolicy")
		// Start a nava.agent child of tenant B under a parent of tenant A.
		a, b := uuid.New(), uuid.New()
		id := "t:" + a.String() + ":nava.interpreter:" + uuid.NewString()
		ctx := workerguard.ContextWithTenant(t.Context(), a)
		run, err := st.relay.ExecuteWorkflow(ctx, client.StartWorkflowOptions{ID: id, TaskQueue: "nava-tq"},
			adkhost.ProbeType, adkhost.Probe{Tenant: b, RunID: uuid.New()})
		if err != nil {
			t.Fatal(err)
		}
		if err := run.Get(t.Context(), nil); err == nil {
			t.Error("the cross-tenant child started")
		}
		if n := len(chain(t, id)[0].Events); n > 8 {
			t.Errorf("%d events: something was started", n)
		}
	})
}

// (d): a history recorded on one ADK pin replayed on the other. A failed
// replay is allowed: the bump then drains. What may not happen is silence, so
// the verdict is printed and the drain is what TestPinBump proves.
func TestReplayAcrossPins(t *testing.T) {
	devServerOnly(t, "the allow-list has one pin")
	startWorker(t, st.prev, hostADK, queuePrev, "-parent=false")
	p := startWorker(t, st.cur, hostADK, queuePrev+"-unused")
	_ = p
	s := startOn(t, queuePrev)
	s.decide(t, model.Escalate, rows.Approved)
	s.decide(t, model.Comment, rows.Rejected)
	eventually(t, "done", func() bool { return s.row(t).Status == "done" })
	h := chain(t, s.target)[0]
	if r, _ := replay(t, st.prev, hostADK, h); r.Error != "" {
		t.Errorf("replay on its own pin %s: %s", r.ADK, r.Error)
	}
	r, _ := replay(t, st.cur, hostADK, h)
	t.Logf("PIN replay on %s: error=%q", r.ADK, r.Error)
}

// (f): a bump with a run in flight. The new pin's worker never touches the
// old queue; the old worker drains the run; an approval after the bump applies
// once. With no old worker left the run is failed by the operator, loudly.
func TestPinBump(t *testing.T) {
	devServerOnly(t, "the allow-list has one pin")
	t.Run("old worker drains", func(t *testing.T) {
		old := startWorker(t, st.prev, hostADK, queuePrev, "-parent=false")
		s := startOn(t, queuePrev)
		s.waitPending(t, model.Escalate)
		old.kill()
		startWorker(t, st.cur, hostADK, queueCur)
		if err := st.db.Decide(t.Context(), s.tenant, s.id, model.Escalate, rows.Approved); err != nil {
			t.Fatal(err)
		}
		s.wake(t)
		time.Sleep(5 * time.Second)
		if n := s.effects(t, model.Escalate); n != 0 {
			t.Fatalf("the new pin ran the old pin's run (%d effects)", n)
		}
		startWorker(t, st.prev, hostADK, queuePrev, "-parent=false")
		s.decide(t, model.Comment, rows.Rejected)
		eventually(t, "done", func() bool { return s.row(t).Status == "done" })
		if n := s.effects(t, model.Escalate); n != 1 {
			t.Errorf("escalate applied %d times", n)
		}
	})
	t.Run("past the bound the operator fails it", func(t *testing.T) {
		// This parent sends its child to a queue whose pin has no worker.
		p := startWorker(t, st.cur, hostADK, queueCur, "-child-queue", queuePrev)
		s := start(t, hostADK, rows.Run{})
		eventually(t, "child started", func() bool {
			return status(t, s.target) == enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING
		})
		if err := st.bare.TerminateWorkflow(t.Context(), s.target, "", "pin drained out"); err != nil {
			t.Fatal(err)
		}
		if r := s.waitStatus(t, "failed"); r.Outcome != "on_error" {
			t.Errorf("outcome %q", r.Outcome)
		}
		if !strings.Contains(p.log.String(), "ALERT agent run failed") {
			t.Error("no alert")
		}
	})
}

// lostBlob is the read_ticket result.
func lostBlob() []byte { return []byte(`{"ticket":"printer on fire ` + model.TicketCanary + `"}`) }

// (g), missing blob: the run must stop with an alert, never carry on.
func TestMissingBlobFailsClosed(t *testing.T) {
	run := func(t *testing.T, extra ...string) (s sample, w *proc) {
		w1 := startWorker(t, st.cur, hostADK, queueCur)
		s = start(t, hostADK, rows.Run{})
		s.waitPending(t, model.Escalate)
		w1.kill()
		// Lose the blob of the ticket the read_ticket tool returned.
		tag, err := st.super.Exec(t.Context(), `DELETE FROM agent_payload WHERE tenant_id = $1 AND data = $2`,
			s.tenant, lostBlob())
		if err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("deleted %d blobs, err %v", tag.RowsAffected(), err)
		}
		if err := st.db.Decide(t.Context(), s.tenant, s.id, model.Escalate, rows.Approved); err != nil {
			t.Fatal(err)
		}
		s.wake(t)
		w = startWorker(t, st.cur, hostADK, queueCur, extra...)
		eventually(t, "alert", func() bool { return strings.Contains(w.log.String(), "ALERT claim-check refused") })
		time.Sleep(5 * time.Second)
		return s, w
	}
	t.Run("with the latch", func(t *testing.T) {
		s, _ := run(t)
		if n := s.effects(t, model.Escalate); n != 0 {
			t.Errorf("the run carried on past a missing blob: %d effects", n)
		}
		hs := s.histories(t)
		failed := 0
		for _, h := range hs {
			for _, e := range h.Events {
				if e.GetEventType() == enumspb.EVENT_TYPE_WORKFLOW_TASK_FAILED {
					failed++
				}
			}
		}
		if failed == 0 {
			t.Error("no workflow task failed")
		}
		// The task is retried, so the run recovers with its store.
		if _, err := st.db.SavePayload(t.Context(), s.tenant, "json/plain", lostBlob()); err != nil {
			t.Fatal(err)
		}
		s.decide(t, model.Comment, rows.Rejected)
		s.waitStatus(t, "done")
		if n := s.effects(t, model.Escalate); n != 1 {
			t.Errorf("escalate applied %d times after the blob came back", n)
		}
		requireNoText(t, s.histories(t))

	})
	// Not a gate: it records why the latch exists.
	t.Run("without the latch", func(t *testing.T) {
		s, _ := run(t, "-no-latch")
		causes := map[string]int{}
		for _, h := range chain(t, s.target) {
			for _, e := range h.Events {
				if a := e.GetWorkflowTaskFailedEventAttributes(); a != nil {
					causes[a.GetCause().String()+": "+a.GetFailure().GetMessage()]++
				}
			}
		}
		t.Logf("NOLATCH effects=%d workflow=%s failed tasks=%v", s.effects(t, model.Escalate), status(t, s.target), causes)

	})
}
