package pipeline_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/records/numbering"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// nopDefs is a DefinitionReader that finds nothing.
type nopDefs struct{}

func (nopDefs) Version(context.Context, pgx.Tx, string, int) (*metadata.Compiled, error) {
	return nil, entitytypes.ErrNotFound
}

func (nopDefs) Current(context.Context, pgx.Tx, string) (*metadata.Compiled, int, error) {
	return nil, 0, entitytypes.ErrNotFound
}

func (nopDefs) NumberFormat(context.Context, pgx.Tx, string, int) (numbering.Compiled, error) {
	return numbering.Compiled{}, entitytypes.ErrNotFound
}

// Every malformed command is refused before the first statement: the nil tx
// would panic if Write reached the database.
func TestWriteRefusesBadCommands(t *testing.T) {
	p := pipeline.New(fakeAuthz{}, nopDefs{}, pipeline.NoopSink{}, pipeline.PoolRunner{}, pipeline.SystemClock{})
	user := identity.Principal{TenantID: uuid.New(), PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser}
	system := identity.Principal{TenantID: user.TenantID, Kind: identity.PrincipalKindSystem}
	valid := pipeline.Command{Op: pipeline.OpCreate, EntityKey: "incident", Actor: user, Source: pipeline.SourceUser}
	cases := map[string]func(c *pipeline.Command){
		"unknown op":               func(c *pipeline.Command) { c.Op = 0 },
		"create naming a record":   func(c *pipeline.Command) { c.RecordID = uuid.New() },
		"create with a version":    func(c *pipeline.Command) { c.ExpectedVersion = 1 },
		"update without a record":  func(c *pipeline.Command) { c.Op = pipeline.OpUpdate; c.ExpectedVersion = 1 },
		"update without a version": func(c *pipeline.Command) { c.Op = pipeline.OpUpdate; c.RecordID = uuid.New() },
		"no entity key":            func(c *pipeline.Command) { c.EntityKey = "" },
		"unknown source":           func(c *pipeline.Command) { c.Source = "admin" },
		"user write, no principal": func(c *pipeline.Command) { c.Actor = system },
		"user write with a key":    func(c *pipeline.Command) { c.IdempotencyKey = "k" },
		"key too long": func(c *pipeline.Command) {
			c.Source, c.IdempotencyKey = pipeline.SourceWorkflow, strings.Repeat("k", 201)
		},
		"negative causation depth":   func(c *pipeline.Command) { c.Causation = outbox.Causation{Depth: -1} },
		"causation depth, no origin": func(c *pipeline.Command) { c.Causation = outbox.Causation{Depth: 1} },
		// A5-3: a depth-0 write's origin is minted, never given.
		"depth 0 naming an origin": func(c *pipeline.Command) { c.Causation = outbox.Causation{OriginID: uuid.New()} },
		// A5-7: a workflow write is one deeper than its delivery.
		"workflow write at depth 0": func(c *pipeline.Command) { c.Actor, c.Source = system, pipeline.SourceWorkflow },
		// ADR-004 R4: an AI write names its decision record, a lowercase
		// UUID; no other write names one.
		"ai write, no source_ref": func(c *pipeline.Command) { c.Actor, c.Source = system, pipeline.SourceAI },
		"ai write, source_ref not a uuid": func(c *pipeline.Command) {
			c.Actor, c.Source, c.SourceRef = system, pipeline.SourceAI, new("decision-1")
		},
		"ai write, uppercase source_ref": func(c *pipeline.Command) {
			c.Actor, c.Source, c.SourceRef = system, pipeline.SourceAI, new(strings.ToUpper(uuid.NewString()))
		},
		// ADR-007-A2: a transition is a user update of the state alone.
		"transition on a create": func(c *pipeline.Command) { c.Transition, c.Data = true, map[string]any{"state": "x"} },
		"transition by a system source": func(c *pipeline.Command) {
			c.Op, c.RecordID, c.ExpectedVersion, c.Transition = pipeline.OpUpdate, uuid.New(), 1, true
			c.Actor, c.Source, c.Data = system, pipeline.SourceSystem, map[string]any{"state": "x"}
		},
		"transition with no data": func(c *pipeline.Command) {
			c.Op, c.RecordID, c.ExpectedVersion, c.Transition = pipeline.OpUpdate, uuid.New(), 1, true
		},
		"transition with two members": func(c *pipeline.Command) {
			c.Op, c.RecordID, c.ExpectedVersion, c.Transition = pipeline.OpUpdate, uuid.New(), 1, true
			c.Data = map[string]any{"state": "x", "priority": 1}
		},
		// TICK-1676: only an update locks a stored record.
		"after-lock hook on a create": func(c *pipeline.Command) {
			c.AfterLock = func(context.Context, pgx.Tx) error { return nil }
		},
		"after-lock hook on a materialize": func(c *pipeline.Command) {
			c.Op, c.RecordID, c.Actor, c.Source = pipeline.OpMaterialize, uuid.New(), system, pipeline.SourceSystem
			c.ActorSystem = pipeline.ActorSchemaBackfill
			c.AfterLock = func(context.Context, pgx.Tx) error { return nil }
		},
		"user write naming a source_ref": func(c *pipeline.Command) { c.SourceRef = new(uuid.NewString()) },
	}
	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			c := valid
			mutate(&c)
			if _, err := p.Write(context.Background(), nil, c); !errors.Is(err, pipeline.ErrInvalidCommand) {
				t.Fatalf("err = %v, want ErrInvalidCommand", err)
			}
		})
	}
}

func TestNewNeedsEveryDependency(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("New with a nil sink did not panic")
		}
	}()
	pipeline.New(fakeAuthz{}, nopDefs{}, nil, pipeline.PoolRunner{}, pipeline.SystemClock{})
}

// A5-7 names the error a workflow write at depth 0 gets: ErrInvalidEntry,
// as well as the pipeline's own ErrInvalidCommand.
func TestWorkflowWriteAtDepthZeroIsInvalidEntry(t *testing.T) {
	p := pipeline.New(fakeAuthz{}, nopDefs{}, pipeline.NoopSink{}, pipeline.PoolRunner{}, pipeline.SystemClock{})
	c := pipeline.Command{Op: pipeline.OpCreate, EntityKey: "incident", Actor: identity.Principal{TenantID: uuid.New(), Kind: identity.PrincipalKindSystem},
		Source: pipeline.SourceWorkflow}
	if _, err := p.Write(context.Background(), nil, c); !errors.Is(err, outbox.ErrInvalidEntry) || !errors.Is(err, pipeline.ErrInvalidCommand) {
		t.Fatalf("err = %v, want ErrInvalidEntry and ErrInvalidCommand", err)
	}
}

// The message names paths and keywords, never values.
func TestValidationErrorMessage(t *testing.T) {
	err := &pipeline.ErrValidation{Fields: []metadata.FieldError{{Path: "/title", Code: "required"}}}
	if got, want := err.Error(), "pipeline: validation failed at /title (required)"; got != want {
		t.Fatalf("message %q, want %q", got, want)
	}
}

func TestOpString(t *testing.T) {
	if pipeline.OpCreate.String() != "create" || pipeline.OpUpdate.String() != "update" || pipeline.Op(9).String() != "unknown" {
		t.Fatal("audit actions changed")
	}
}

// AuditSuppressed audits only an unclaimed start that ClaimStart built; the
// zero Claim names no record and is refused before any statement runs.
func TestAuditSuppressedRefusesZeroClaim(t *testing.T) {
	err := pipeline.AuditSuppressed(context.Background(), nil, cascade.Claim{}, pipeline.Event{})
	if !errors.Is(err, cascade.ErrInvalidKey) {
		t.Fatalf("AuditSuppressed(zero claim) = %v, want cascade.ErrInvalidKey", err)
	}
}

// ErrAtVersion is transparent: its text is the cause's, and errors.Is and
// errors.As reach the cause and what the cause wraps.
func TestErrAtVersionIsTransparent(t *testing.T) {
	t.Parallel()
	cause := &pipeline.ErrUniqueViolation{Field: "code"}
	var err error = &pipeline.ErrAtVersion{SchemaVersion: 3, Err: cause}
	if err.Error() != cause.Error() {
		t.Errorf("text = %q, want the cause's %q", err.Error(), cause.Error())
	}
	var uv *pipeline.ErrUniqueViolation
	if !errors.As(err, &uv) || uv != cause {
		t.Errorf("errors.As does not reach the cause")
	}
	if err := (&pipeline.ErrAtVersion{Err: pipeline.ErrVersionConflict}); !errors.Is(err, pipeline.ErrVersionConflict) {
		t.Errorf("errors.Is does not reach the cause")
	}
}
