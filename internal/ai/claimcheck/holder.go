package claimcheck

import (
	"sync"
	"time"

	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/secret"
)

// textsTTL is the longest that a holder keeps the texts of a replay: the
// workflow task timeout of nava.agent (docs/budgets.md). A sleeping agent in
// the worker's cache must not hold on to texts that the purge deletes.
const textsTTL = time.Minute

// Holder keeps, for one workflow execution in memory, the run's key, the texts
// read during a replay, and whether the converter has failed or found the run
// ended. The workflow's interceptor makes one when the workflow starts, puts it
// on the context with WithHolder and defers Clear.
//
// What it holds never changes what the workflow does: a text that isn't there
// is read again.
type Holder struct {
	quietEnd func()

	mu     sync.Mutex // the timer clears texts from its own goroutine
	key    secret.Value
	texts  map[mac]text
	expiry *time.Timer
	task   int  // the history length in the current task, outside a replay
	reads  int  // reads that went to the store in the current task
	ended  bool // workflow code only, like err
	err    error
}

type holderKey struct{}

// NewHolder returns an empty holder.
func (c *Converter) NewHolder() *Holder {
	return &Holder{quietEnd: func() { c.quietEnd("workflow") }}
}

// WithHolder returns ctx carrying h. The converter finds it there.
func WithHolder(ctx workflow.Context, h *Holder) workflow.Context {
	return workflow.WithValue(ctx, holderKey{}, h)
}

// EndRun notes that the run has ended. The interceptor calls it when an
// activity answers with RunClosed; the converter calls it itself. The first
// call per execution counts one quiet end.
func (h *Holder) EndRun() {
	if !h.ended {
		h.ended = true
		h.quietEnd()
	}
}

// RunEnded reports whether the run was found to have ended. It is plain
// memory, so it can be the condition of a workflow.Await.
func (h *Holder) RunEnded() bool { return h.ended }

// Check panics, which fails the workflow task, if the converter has refused a
// payload in this execution. The converter panics itself at the refusal, but a
// library in between can recover that.
func (h *Holder) Check() {
	if h.err != nil {
		panic(h.err)
	}
}

// Clear forgets the key and the texts.
func (h *Holder) Clear() {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.key = secret.Value{}
	h.dropTexts()
}

func (h *Holder) dropTexts() {
	h.texts = nil
	if h.expiry != nil {
		h.expiry.Stop()
		h.expiry = nil
	}
}

// enter drops the texts of a replay that is over: they serve its last task,
// which continues outside the replay, and no later one.
func (h *Holder) enter(ctx workflow.Context) {
	if workflow.IsReplaying(ctx) {
		return
	}
	task := workflow.GetInfo(ctx).GetCurrentHistoryLength()
	h.mu.Lock()
	defer h.mu.Unlock()
	if task == h.task {
		return
	}
	if h.task != 0 {
		h.dropTexts()
	}
	h.task, h.reads = task, 0
}

// find returns the texts of macs that h has, and its key.
func (h *Holder) find(macs []mac) (secret.Value, map[mac]text) {
	h.mu.Lock()
	defer h.mu.Unlock()
	found := make(map[mac]text, len(macs))
	for _, m := range macs {
		if t, ok := h.texts[m]; ok {
			found[m] = t
		}
	}
	return h.key, found
}

// readAll reports whether the next read should fetch all of the run's texts:
// the first of a replay, and the second in any other task. So the number of
// reads in a task doesn't grow with what the task has to read.
func (h *Holder) readAll(replaying bool) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.reads++
	return h.texts == nil && (replaying || h.reads > 1)
}

func (h *Holder) keepKey(key secret.Value) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.key = key
}

func (h *Holder) keepTexts(texts map[mac]text) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.dropTexts()
	h.texts = texts
	h.expiry = time.AfterFunc(textsTTL, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.dropTexts()
	})
}
