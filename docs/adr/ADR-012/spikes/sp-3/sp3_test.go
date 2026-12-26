package spike

// SP-3 (TICK-1340) on the SP-0 ADK host. Throwaway spike code: kept as evidence, not built in CI.

import (
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	enumspb "go.temporal.io/api/enums/v1"
	historypb "go.temporal.io/api/history/v1"
	"google.golang.org/protobuf/proto"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/spike/rows"
)

// retries counts, per activity type, the attempts after the first.
func retries(hs []*historypb.History) map[string]int {
	types := map[int64]string{}
	out := map[string]int{}
	for _, h := range hs {
		for _, e := range h.Events {
			if a := e.GetActivityTaskScheduledEventAttributes(); a != nil {
				types[e.GetEventId()] = a.GetActivityType().GetName()
			}
			if a := e.GetActivityTaskStartedEventAttributes(); a != nil && a.GetAttempt() > 1 {
				out[types[a.GetScheduledEventId()]] += int(a.GetAttempt()) - 1
			}
		}
		types = map[int64]string{}
	}
	return out
}

// Q1: a crash in every activity of the ADK child. One effect per key; the
// only repeated outbound call is a model call.
func TestSP3CrashEveryActivity(t *testing.T) {
	pre := []string{"LoadRun:after", "read_ticket:after", "model", "Stage:after:" + model.Escalate, "Decisions:after"}
	mid := []string{model.Escalate + ":before", model.Escalate + ":after", "Stage:after:" + model.Comment}
	post := []string{"Finish:after"}
	all := append(append(append([]string{}, pre...), mid...), post...)
	group := func(p string) int {
		for i, g := range [][]string{pre, mid, post} {
			for _, x := range g {
				if x == p {
					return i
				}
			}
		}
		return -1
	}
	for _, point := range all {
		t.Run(point, func(t *testing.T) {
			w1 := startWorker(t, st.cur, hostADK, queueCur, "-crash", point)
			s := start(t, hostADK, rows.Run{})
			g := group(point)
			if g >= 1 {
				s.decide(t, model.Escalate, rows.Approved)
			}
			if g == 2 {
				s.decide(t, model.Comment, rows.Rejected)
			}
			w1.waitCrash(t)
			w2 := startWorker(t, st.cur, hostADK, queueCur)
			if g == 0 {
				s.decide(t, model.Escalate, rows.Approved)
			}
			if g <= 1 {
				s.decide(t, model.Comment, rows.Rejected)
			}
			r := s.waitStatus(t, "done")
			hs := s.histories(t)
			a, c := s.effects(t, model.Escalate), s.effects(t, model.Comment)
			applyCalls := s.count(t, `SELECT coalesce(sum(attempts),0) FROM effect WHERE tenant_id = $1`)
			sugg := s.count(t, `SELECT count(*) FROM ai_suggestion WHERE tenant_id = $1`)
			calls, sched := s.modelCalls(t), scheduled(hs, "googleadk.InvokeModel")
			rt := retries(hs)
			keys := make([]string, 0, len(rt))
			for k, v := range rt {
				keys = append(keys, fmt.Sprintf("%s+%d", k, v))
			}
			sort.Strings(keys)
			t.Logf("SP3-Q1 point=%s outcome_ok=%v escalate=%d comment=%d apply_rows_attempts=%d suggestions=%d model_calls=%d model_scheduled=%d repeated_model_calls=%d retried=%s",
				point, strings.Contains(r.Outcome, "category=network"), a, c, applyCalls, sugg, calls, sched, calls-sched, strings.Join(keys, ","))
			if a != 1 || c != 0 {
				t.Errorf("effects: escalate %d, comment %d; want 1, 0", a, c)
			}
			if sugg != 2 {
				t.Errorf("%d suggestion rows, want 2", sugg)
			}
			if !strings.Contains(r.Outcome, "category=network") {
				t.Errorf("outcome %q", r.Outcome)
			}
			if point != "model" && calls != sched {
				t.Errorf("%d model calls for %d scheduled: a non-model crash repeated a model call", calls, sched)
			}
			requireClean(t, w1, w2)
			requireNoText(t, hs)
			for i, h := range chain(t, s.target) {
				if rr, _ := replay(t, st.cur, hostADK, h); rr.Error != "" {
					t.Errorf("replay %d: %s", i, rr.Error)
				}
			}
		})
	}
}

// Q2 (ADK part): continue-as-new in the middle of an approval wait. The
// relative timer of the SP-0 sample restarts in the new run; a deadline
// carried as an instant does not.
func TestSP3ApprovalDeadlineAcrossCAN(t *testing.T) {
	const timeout = 8 * time.Second
	for _, abs := range []bool{false, true} {
		t.Run(map[bool]string{false: "relative_timer", true: "absolute_deadline"}[abs], func(t *testing.T) {
			w := startWorker(t, st.cur, hostADK, queueCur)
			s := start(t, hostADK, rows.Run{TimeoutMS: int(timeout / time.Millisecond), CANOnWake: true, AbsDeadline: abs})
			s.waitPending(t, model.Escalate)
			t0 := time.Now()
			time.Sleep(4 * time.Second)
			s.wake(t) // no decision: the run continues as new mid-wait
			eventually(t, "continued as new", func() bool { return len(chain(t, s.target)) > 1 })
			r := s.waitStatus(t, "done")
			late := time.Since(t0) - timeout
			t.Logf("SP3-Q2a variant=%s outcome=%q runs=%d elapsed_after_stage=%s late_by=%s",
				map[bool]string{false: "relative", true: "absolute"}[abs], r.Outcome, len(chain(t, s.target)), time.Since(t0).Round(100*time.Millisecond), late.Round(100*time.Millisecond))
			if r.Outcome != "on_timeout" || s.effects(t, model.Escalate) != 0 {
				t.Fatalf("outcome %q effects %d", r.Outcome, s.effects(t, model.Escalate))
			}
			if abs && late > 1500*time.Millisecond {
				t.Errorf("absolute deadline late by %s", late)
			}
			if !abs && late < 3*time.Second {
				t.Errorf("relative timer was not extended (late by %s): the defect did not reproduce", late)
			}
			requireClean(t, w)
			for i, h := range chain(t, s.target) {
				if rr, _ := replay(t, st.cur, hostADK, h); rr.Error != "" {
					t.Errorf("replay %d: %s", i, rr.Error)
				}
			}
		})
	}
}

// Q5: history of the largest step D34 allows: 50 turns, 100 tool calls.
func TestSP3HistoryLimits(t *testing.T) {
	for _, turns := range []int{10, 50} {
		t.Run(fmt.Sprint(turns), func(t *testing.T) {
			w := startWorker(t, st.cur, hostADK, queueCur)
			s := start(t, hostADK, rows.Run{LongTurns: turns})
			r := s.waitStatus(t, "done")
			hs := chain(t, s.target)
			events, bytes := 0, 0
			var lastSize int64
			suggested := false
			for _, h := range hs {
				events += len(h.Events)
				b, _ := proto.Marshal(h)
				bytes += len(b)
				for _, e := range h.Events {
					if a := e.GetWorkflowTaskStartedEventAttributes(); a != nil {
						lastSize = a.GetHistorySizeBytes()
						suggested = suggested || a.GetSuggestContinueAsNew()
					}
				}
			}
			parent := chain(t, s.parent)[0]
			blobs := s.count(t, `SELECT count(*) FROM agent_payload WHERE tenant_id = $1`)
			blobBytes := s.count(t, `SELECT coalesce(sum(octet_length(data)),0)::int FROM agent_payload WHERE tenant_id = $1`)
			maxBlob := s.count(t, `SELECT coalesce(max(octet_length(data)),0)::int FROM agent_payload WHERE tenant_id = $1`)
			wft := 0
			for _, e := range hs[0].Events {
				if e.GetEventType() == enumspb.EVENT_TYPE_WORKFLOW_TASK_COMPLETED {
					wft++
				}
			}
			start := time.Now()
			rr, _ := replay(t, st.cur, hostADK, hs[0])
			t.Logf("SP3-Q5 turns=%d tool_calls=%d outcome_ok=%v runs=%d events=%d history_bytes=%d server_history_size=%d suggest_can=%v wft=%d parent_events=%d model_calls=%d blobs=%d blob_bytes=%d max_blob=%d replay_loads=%d replay_saves=%d replay_wall=%s replay_err=%q",
				turns, scheduled(hs, model.ReadTicket), strings.Contains(r.Outcome, "category=network"), len(hs), events, bytes, lastSize, suggested, wft,
				len(parent.Events), s.modelCalls(t), blobs, blobBytes, maxBlob, rr.Loads, rr.Saves, time.Since(start).Round(100*time.Millisecond), rr.Error)
			requireClean(t, w)
			requireNoText(t, s.histories(t))
		})
	}
}
