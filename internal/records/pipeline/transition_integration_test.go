//go:build integration

package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// ADR-007-A2 test 6 (TA-C3): a move granted only by a transition rule starts
// a workflow as an update does. The sink runs once, in the write's
// transaction, with the update's event, and its outbox row commits.
func TestTransitionCallsTheSinkLikeAnUpdate(t *testing.T) {
	e := migrated(t)
	f := seedTenant(t, e)
	me := authz.Subject{Users: []uuid.UUID{f.principal.PrincipalID}}
	open := []authz.Cond{{Column: metadata.ColumnState, Op: authz.CondEq, Values: []string{"open"}}}
	inTx(t, e, f.id, func(tx pgx.Tx) error {
		_, err := acltest.Publish(context.Background(), tx, entityKey,
			authz.Rule{ID: "read", Ops: []string{authz.OpRead}, Who: me},
			authz.Rule{ID: "write-open", Ops: []string{authz.OpWrite}, Who: me, Where: open},
			authz.Rule{ID: "close", Ops: []string{authz.OpTransition}, To: []string{"closed"}, Who: me, Where: open})
		return err
	})
	res := mustCreate(t, e, newPipeline(e, nil), f, map[string]any{"title": "printer"})

	sink := &startSink{defs: []uuid.UUID{workflowDefinition(t, e, f)}}
	p := newPipeline(e, sink)
	cmd := updateCmd(f, res.RecordID, res.Version, map[string]any{"status": "closed"})
	// Without the flag it is an ordinary update, which the rule never grants.
	if _, err := write(context.Background(), e, p, f.id, cmd); !errors.Is(err, authz.ErrForbidden) {
		t.Fatalf("ordinary update: %v, want ErrForbidden", err)
	}
	if n := startRows(t, e, f.id); len(sink.events) != 0 || n != 0 {
		t.Fatalf("a refused update: %d sink calls, %d starts; want none", len(sink.events), n)
	}

	cmd.Transition = true
	if _, err := write(context.Background(), e, p, f.id, cmd); err != nil {
		t.Fatal(err)
	}
	if len(sink.events) != 1 {
		t.Fatalf("%d sink calls, want 1", len(sink.events))
	}
	ev := sink.last()
	if ev.Op != pipeline.OpUpdate || ev.RecordID != res.RecordID || ev.Version != res.Version+1 ||
		ev.Source != pipeline.SourceUser || ev.ActorID != f.principal.PrincipalID || ev.Causation.OriginID == uuid.Nil || ev.Causation.Depth != 0 {
		t.Errorf("event %+v, want the user update's to version %d", ev, res.Version+1)
	}
	if n := startRows(t, e, f.id); n != 1 {
		t.Errorf("%d workflow starts in the outbox, want 1", n)
	}
}
