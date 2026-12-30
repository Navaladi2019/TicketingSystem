// Package actionrun runs a named action of a record type on one record
// (ADR-019-A3): every check, one save through the record write pipeline, the
// workflows the action starts and its action_run audit entry, all in the
// caller's transaction. It knows nothing of HTTP. What an action may say, and
// what its criteria mean, is package entityactions'.
//
// docs/architecture/entity-actions.md, "Running an action", has the order of
// the checks and why it is that one.
package actionrun

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/patchwalk"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/entityactions"
	"github.com/Navaladi2019/TicketingSystem/internal/entityactions/actionstore"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

var (
	// ErrNoVersion means the request names no version of the record.
	ErrNoVersion = errors.New("actionrun: no expected version")
	// ErrCriteria means the criteria do not hold, or read a field the caller
	// may not see. Which of the two is not told apart, on purpose (A3-8).
	ErrCriteria = errors.New("actionrun: the action's conditions aren't met")
)

// StaleError means the record is at none of the versions the caller named.
type StaleError struct{ Current int64 }

func (e *StaleError) Error() string { return "actionrun: stale version" }

// InputsError is refused inputs. Each problem points to "/inputs" or below.
type InputsError struct{ Problems []entityactions.Problem }

func (e *InputsError) Error() string { return "actionrun: invalid inputs" }

// ACL is what a Runner asks about the caller's rights; authz.ACL is one.
type ACL interface {
	CanRead(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, r authz.Row) error
	CanWrite(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, before, after *authz.Row, written []string) error
	Policy(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string) (*authz.Policy, error)
	UnreadableFields(ctx context.Context, tx pgx.Tx, p identity.Principal, entity string, fields []string) ([]string, error)
}

// Definitions reads the record type; entitytypes.Store is one.
type Definitions interface {
	entitytypes.DefinitionReader
	Current(ctx context.Context, tx pgx.Tx, entityKey string) (*metadata.Compiled, int, error)
}

// Runner runs actions. It is safe for concurrent use.
type Runner struct {
	pipe *pipeline.Pipeline
	acl  ACL
	defs Definitions
	docs *documents
}

// New returns a Runner that saves through pipe. acl must be the one pipe
// itself authorizes writes with.
func New(pipe *pipeline.Pipeline, acl ACL, defs Definitions) *Runner {
	return &Runner{pipe: pipe, acl: acl, defs: defs, docs: newDocuments(actionstore.Store{}, maxDocumentBytes)}
}

// Request is one run.
type Request struct {
	EntityKey string
	RecordID  uuid.UUID
	Action    string
	// Versions are the record versions the caller decided on; the record must
	// be at one of them. None is ErrNoVersion.
	Versions []int64
	// Inputs is the JSON value given as inputs. Empty means none given.
	Inputs json.RawMessage
	// Actor is who runs it: their rights, masks, id and teams count.
	Actor identity.Principal
	// Source must be pipeline.SourceUser: no other caller exists yet.
	Source pipeline.Source
	// Causation is empty, or the cascade the run belongs to.
	Causation outbox.Causation
}

// Result is an action that ran.
type Result struct {
	DocumentVersion int
	// Version is the record's new version.
	Version int64
	// Started and Refused are keys of the action's workflows.
	Started, Refused []string
}

// Run runs an action in tx, which must come from tenancy.InTenantTx. On any
// error the caller rolls tx back.
//
// The errors, in the order they are looked for: pipeline.ErrNotFound (no such
// record, type or action, or not the caller's to read), ErrNoVersion,
// *StaleError, authz.ErrForbidden, *InputsError, ErrCriteria, and then those
// of pipeline.Write.
func (r *Runner) Run(ctx context.Context, tx pgx.Tx, req Request) (Result, error) {
	res, err := r.run(ctx, tx, req)
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && !errors.Is(err, pipeline.ErrRetryable) && (pg.Code == "40P01" || pg.Code == "40001") {
		err = fmt.Errorf("%w: %w", pipeline.ErrRetryable, err)
	}
	if err != nil {
		return Result{}, err
	}
	return res, nil
}

// target is the record and the action, once the caller may know of both.
type target struct {
	tenant     uuid.UUID
	def        *metadata.Compiled
	defVersion int
	rec        *pipeline.Record
	row        authz.Row
	action     *entityactions.Action
	docVersion int
}

func (r *Runner) run(ctx context.Context, tx pgx.Tx, req Request) (Result, error) {
	if req.Source != pipeline.SourceUser {
		return Result{}, fmt.Errorf("%w: an action's source %q", pipeline.ErrInvalidCommand, req.Source)
	}
	t, err := r.find(ctx, tx, req)
	if err != nil {
		return Result{}, err
	}
	if len(req.Versions) == 0 {
		return Result{}, ErrNoVersion
	}
	if !slices.Contains(req.Versions, t.rec.Version) {
		return Result{}, &StaleError{t.rec.Version}
	}
	if err := r.mayRun(ctx, tx, req, t); err != nil {
		return Result{}, err
	}
	in, given, err := inputs(ctx, tx, req, t)
	if err != nil {
		return Result{}, err
	}
	if err := r.criteria(ctx, tx, req, t, in); err != nil {
		return Result{}, err
	}

	// The version is the one the criteria were checked on: a save that
	// commits in between makes this one stale.
	_, err = r.pipe.Write(ctx, tx, pipeline.Command{
		Op: pipeline.OpUpdate, EntityKey: req.EntityKey, RecordID: req.RecordID, ExpectedVersion: t.rec.Version,
		Data: t.action.Patch(in), Actor: req.Actor, Source: req.Source, Causation: req.Causation,
	})
	if _, ok := errors.AsType[*authz.ErrFieldNotWritable](err); ok {
		// Every edited field was writable on the record as it was, so it is
		// the record as it would become that the caller may not write so.
		return Result{}, authz.ErrForbidden
	}
	if err != nil {
		return Result{}, err //nolint:wrapcheck // the pipeline's own errors, as documented
	}
	after, err := pipeline.Get(ctx, tx, t.tenant, req.RecordID)
	if err != nil {
		return Result{}, fmt.Errorf("actionrun: read the saved record: %w", err)
	}
	res := Result{DocumentVersion: t.docVersion, Version: after.Version}
	if res.Started, res.Refused, err = startWorkflows(ctx, tx, req, t, after); err != nil {
		return Result{}, err
	}
	if err := pipeline.AuditActionRun(ctx, tx, after, t.rec.Version, req.Actor.PrincipalID, req.Source, pipeline.ActionRun{
		Action: req.Action, DocumentVersion: t.docVersion, Started: res.Started, Refused: res.Refused, Inputs: given,
	}); err != nil {
		return Result{}, fmt.Errorf("actionrun: %w", err)
	}
	return res, nil
}

// find reads the record and the action. Whatever is missing or unreadable is
// the one pipeline.ErrNotFound.
func (r *Runner) find(ctx context.Context, tx pgx.Tx, req Request) (*target, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, fmt.Errorf("actionrun: %w", err)
	}
	t := &target{tenant: tenant}
	if t.def, t.defVersion, err = r.defs.Current(ctx, tx, req.EntityKey); errors.Is(err, entitytypes.ErrNotFound) {
		return nil, pipeline.ErrNotFound
	} else if err != nil {
		return nil, fmt.Errorf("actionrun: read the record type: %w", err)
	}
	if t.rec, err = pipeline.Get(ctx, tx, tenant, req.RecordID); err != nil {
		return nil, fmt.Errorf("actionrun: %w", err)
	}
	if t.rec.EntityKey != req.EntityKey {
		return nil, pipeline.ErrNotFound
	}
	if t.row, err = pipeline.RowOf(ctx, tx, req.Actor, t.rec); err != nil {
		return nil, fmt.Errorf("actionrun: %w", err)
	}
	if err := r.acl.CanRead(ctx, tx, req.Actor, req.EntityKey, t.row); errors.Is(err, authz.ErrNotVisible) {
		return nil, pipeline.ErrNotFound
	} else if err != nil {
		return nil, fmt.Errorf("actionrun: %w", err)
	}
	doc, version, err := r.docs.newest(ctx, tx, tenant, t.rec.EntityDefinitionID, req.EntityKey)
	if err != nil {
		return nil, err
	}
	if doc != nil {
		t.action, t.docVersion = doc.Actions[req.Action], version
	}
	if t.action == nil {
		return nil, pipeline.ErrNotFound
	}
	return t, nil
}

// mayRun refuses a caller who may not write the record as it is now, or any
// field the action's edits name. An edit whose input isn't given counts too,
// so a refusal never depends on the inputs.
func (r *Runner) mayRun(ctx context.Context, tx pgx.Tx, req Request, t *target) error {
	fields := t.action.EditedFields()
	err := r.acl.CanWrite(ctx, tx, req.Actor, req.EntityKey, &t.row, &t.row, fields)
	if _, ok := errors.AsType[*authz.ErrFieldNotWritable](err); ok || errors.Is(err, authz.ErrForbidden) {
		return authz.ErrForbidden
	}
	if err != nil {
		return fmt.Errorf("actionrun: %w", err)
	}
	pol, err := r.acl.Policy(ctx, tx, req.Actor, req.EntityKey)
	if err != nil {
		return fmt.Errorf("actionrun: read the access rules: %w", err)
	}
	if slices.ContainsFunc(fields, func(f string) bool { return !authz.Writable(pol, req.Actor, f) }) {
		return authz.ErrForbidden
	}
	return nil
}

// inputs checks what was given: against the action's schema, and then that
// every id names a team or a person of the tenant who isn't removed, and that
// the audit log takes every value. It returns them for the edits and for the
// audit entry.
func inputs(ctx context.Context, tx pgx.Tx, req Request, t *target) (entityactions.Inputs, []pipeline.ActionInput, error) {
	refuse := func(p ...entityactions.Problem) (entityactions.Inputs, []pipeline.ActionInput, error) {
		return entityactions.Inputs{}, nil, &InputsError{p}
	}
	values := map[string]any{}
	if len(req.Inputs) > 0 {
		var err error
		if values, err = pipeline.DecodeObject(req.Inputs); err != nil || !bytes.HasPrefix(bytes.TrimSpace(req.Inputs), []byte("{")) {
			return refuse(entityactions.Problem{Pointer: "/inputs", Rule: entityactions.RuleType})
		}
	}
	in, problems := t.action.ValidateInputs(values)
	if len(problems) > 0 {
		return refuse(problems...)
	}

	var refs []authz.TenantRef
	for _, ref := range t.action.InputReferences(in) {
		kind := authz.KindGroup
		if ref.Kind == entityactions.RefPrincipal {
			kind = authz.KindUser
		}
		refs = append(refs, authz.TenantRef{Pointer: pointer(ref.Input), Kind: kind, ID: ref.ID})
		values[ref.Input] = ref.ID.String() // audited in the case the record holds it in
	}
	unknown, err := authz.NotInTenant(ctx, tx, refs)
	if err != nil {
		return entityactions.Inputs{}, nil, fmt.Errorf("actionrun: look up the inputs' ids: %w", err)
	}
	for _, u := range unknown {
		problems = append(problems, entityactions.Problem{Pointer: u.Pointer, Rule: entityactions.RuleUnknownReference})
	}

	given := audited(t.action, values)
	for _, g := range given {
		// A field that became secret after the document was published: its
		// value may not reach the log under the input's name either.
		secret := slices.ContainsFunc(g.Fields, func(f string) bool { return slices.Contains(t.def.SecretProperties(), f) })
		if !secret {
			if secret, err = g.Secret(); err != nil {
				return entityactions.Inputs{}, nil, fmt.Errorf("actionrun: %w", err)
			}
		}
		if secret {
			problems = append(problems, entityactions.Problem{Pointer: pointer(g.Name), Rule: secrets.Code})
		}
	}
	if len(problems) > 0 {
		slices.SortFunc(problems, func(a, b entityactions.Problem) int {
			return cmp.Or(strings.Compare(a.Pointer, b.Pointer), strings.Compare(a.Rule, b.Rule))
		})
		return refuse(problems...)
	}
	return in, given, nil
}

// audited is the given inputs as the action_run entry holds them, by name.
func audited(a *entityactions.Action, values map[string]any) []pipeline.ActionInput {
	fields := a.InputFields()
	var out []pipeline.ActionInput
	for _, declared := range a.Inputs { // sorted by name
		if v, ok := values[declared.Name]; ok {
			out = append(out, pipeline.ActionInput{Name: declared.Name, Value: v, Fields: fields[declared.Name]})
		}
	}
	return out
}

func pointer(input string) string {
	return string(patchwalk.FromSegments([]string{"inputs", input}))
}

// criteria refuses with ErrCriteria unless the action's criteria hold on the
// record as it is stored, unmasked, and read no field that is hidden from the
// caller. Evaluate compares the names first (A3-8).
func (r *Runner) criteria(ctx context.Context, tx pgx.Tx, req Request, t *target, in entityactions.Inputs) error {
	if t.action.Criteria == nil {
		return nil
	}
	hidden, err := r.acl.UnreadableFields(ctx, tx, req.Actor, req.EntityKey, t.action.CriteriaFields())
	if err != nil {
		return fmt.Errorf("actionrun: read the caller's masks: %w", err)
	}
	record, _, err := pipeline.EffectiveUnder(ctx, tx, r.defs, req.EntityKey, t.rec, t.defVersion, t.def)
	if err != nil {
		return fmt.Errorf("actionrun: %w", err)
	}
	members, err := members(ctx, tx, t.tenant, t.action.Pairs(in))
	if err != nil {
		return err
	}
	if !t.action.Evaluate(in, entityactions.Facts{
		Record: record, Hidden: hidden, Caller: req.Actor.PrincipalID, Groups: req.Actor.Groups, Members: members,
	}) {
		return ErrCriteria
	}
	return nil
}

// membersSQL finds which (person, team) pairs hold now: the person is in the
// team, the team isn't removed, and the person is neither removed nor
// disabled (A3-9).
const membersSQL = `SELECT m.principal_id, m.group_id
FROM unnest($2::uuid[], $3::uuid[]) AS asked (principal_id, group_id)
JOIN group_members m ON m.tenant_id = $1 AND m.group_id = asked.group_id AND m.principal_id = asked.principal_id
JOIN groups g ON g.tenant_id = m.tenant_id AND g.id = m.group_id AND g.deleted_at IS NULL
JOIN principals p ON p.tenant_id = m.tenant_id AND p.id = m.principal_id AND p.enabled AND p.deleted_at IS NULL`

func members(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, pairs []condition.Pair) (map[condition.Pair]bool, error) {
	if len(pairs) == 0 {
		return nil, nil //nolint:nilnil // no pair holds
	}
	people, teams := make([]uuid.UUID, len(pairs)), make([]uuid.UUID, len(pairs))
	for i, p := range pairs {
		people[i], teams[i] = p.Principal, p.Group
	}
	rows, err := tx.Query(ctx, membersSQL, tenant, authz.UUIDTexts(people), authz.UUIDTexts(teams))
	if err != nil {
		return nil, fmt.Errorf("actionrun: read team members: %w", err)
	}
	out := map[condition.Pair]bool{}
	var p condition.Pair
	if _, err := pgx.ForEachRow(rows, []any{&p.Principal, &p.Group}, func() error {
		out[p] = true
		return nil
	}); err != nil {
		return nil, fmt.Errorf("actionrun: read team members: %w", err)
	}
	return out, nil
}
