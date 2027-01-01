package workflowruns

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/visibility"
)

// The board of one workflow (ADR-024 D8, ADR-024-E4 E4-6 and E4-7): how many
// runs are at each step, and which. Only runs that the reader could open are
// counted: internal/workflow/visibility judges each run by its own version, and
// the reader's read rule its record.
//
// workflow_ref.definition_id is set on the interpreter's runs only, so these
// queries don't test kind.

// countLimit is how many runs are read, oldest first, to count those of one
// step or the failed ones of one workflow. One more is read, to know whether
// there are more.
const countLimit = 1000

// cardBatch is how many runs a list of cards reads at a time after the first
// batch, which is as long as the page.
const cardBatch = 1000

// Count is a number of runs. NotAll says that there are more than were read, and
// N then means nothing.
type Count struct {
	N      int
	NotAll bool
}

// Workflow is a published workflow whose runs are counted.
type Workflow struct {
	ID          uuid.UUID
	Key, Entity string
	entityID    uuid.UUID
	current     uuid.UUID  // the current version
	only        *uuid.UUID // count the runs of this version alone
}

// BoardStep is a step that the reader may see. Label is that of version Version.
type BoardStep struct {
	ID        uuid.UUID
	Key       string
	Label     *string
	InCurrent bool
	Version   int
	Runs      Count
}

// Board is a workflow's runs by step.
type Board struct {
	Name    *string // of the current version
	Current int
	Failed  Count
	Steps   []BoardStep
	// Hidden counts the open runs at steps the reader may not see, nil when
	// there is nothing hidden.
	Hidden *Count
}

// Entry is an entry of the board: the failed runs, the hidden ones, or those at
// Step.
type Entry struct {
	Failed, Hidden bool
	Step           uuid.UUID
}

// Card is a run of an entry. Since is when it reached the step, nil if the entry
// isn't a step or the log doesn't say.
type Card struct {
	*Visible
	Since *time.Time
}

// NeedsAttention reports whether the workflow engine keeps failing to continue
// the run.
func (r *Run) NeedsAttention() bool { return r.Open() && r.needsAttention }

// CardState is State as if the run didn't need attention, which a card says
// beside it.
func (v *Visible) CardState() State {
	run := *v.Run
	run.needsAttention = false
	return (&Visible{Run: &run, Version: v.Version, seen: v.seen}).State(true)
}

// Workflow returns the published workflow, limited to the runs of one version if
// version is set, or ErrNotFound.
func (r *Reader) Workflow(ctx context.Context, key string, version *int64) (*Workflow, error) {
	found, err := r.workflows(ctx, []string{key}, version)
	if err != nil {
		return nil, err
	}
	if found[key] == nil || (version != nil && found[key].only == nil) {
		return nil, ErrNotFound
	}
	return found[key], nil
}

func (r *Reader) workflows(ctx context.Context, keys []string, version *int64) (map[string]*Workflow, error) {
	rows, err := r.Tx.Query(ctx, `
SELECT d.id, d.key, e.key, e.id, v.id, o.id
FROM workflow_definitions d
JOIN entity_definitions e ON e.tenant_id = d.tenant_id AND e.id = d.entity_definition_id
JOIN workflow_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
LEFT JOIN workflow_definition_versions o ON o.tenant_id = d.tenant_id AND o.definition_id = d.id AND o.version = $3::bigint
WHERE d.tenant_id = $1 AND d.key = ANY($2::text[])`, r.Tenant, keys, version)
	if err != nil {
		return nil, fmt.Errorf("workflowruns: read workflows: %w", err)
	}
	list, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*Workflow, error) {
		var w Workflow
		err := row.Scan(&w.ID, &w.Key, &w.Entity, &w.entityID, &w.current, &w.only)
		return &w, err
	})
	if err != nil {
		return nil, fmt.Errorf("workflowruns: read workflows: %w", err)
	}
	out := make(map[string]*Workflow, len(list))
	for _, w := range list {
		out[w.Key] = w
	}
	return out, nil
}

// FailedRuns counts the failed runs of the published workflows among keys, each
// as its board does.
func (r *Reader) FailedRuns(ctx context.Context, keys []string) (map[string]Count, error) {
	found, err := r.workflows(ctx, keys, nil)
	if err != nil {
		return nil, err
	}
	wfs := make([]*Workflow, 0, len(found))
	for _, w := range found {
		wfs = append(wfs, w)
	}
	counts, err := r.failed(ctx, wfs)
	if err != nil {
		return nil, err
	}
	out := make(map[string]Count, len(found))
	for key, w := range found {
		out[key] = counts[w.ID]
	}
	return out, nil
}

// Board counts the workflow's runs.
func (r *Reader) Board(ctx context.Context, wf *Workflow) (*Board, error) {
	failed, err := r.failed(ctx, []*Workflow{wf})
	if err != nil {
		return nil, err
	}
	base := wf.current
	if wf.only != nil {
		base = *wf.only
	}
	if err := r.loadVersions(ctx, wf.current, base); err != nil {
		return nil, err
	}
	c := &counter{Reader: r, wf: wf, current: r.versions[wf.current], base: r.versions[base], steps: map[uuid.UUID]*stepCount{}}
	if err := c.count(ctx); err != nil {
		return nil, err
	}
	steps, err := c.list(ctx)
	if err != nil {
		return nil, err
	}
	out := &Board{Name: c.current.Name, Current: c.current.Number, Failed: failed[wf.ID], Steps: steps}
	switch {
	case c.choice && c.full:
		// A retried run that isn't counted would otherwise show that it is at a
		// step with many runs (E4-7).
		out.Hidden = &Count{NotAll: true}
	case c.baseSeen.AnyHiddenChoice || c.hidden > 0:
		out.Hidden = &Count{N: c.hidden}
	}
	return out, nil
}

// stepCount is what was counted at one step.
type stepCount struct {
	Count
	read   int
	newest *Version // the newest version of the runs counted
}

// counter counts the open runs of a workflow.
type counter struct {
	*Reader
	wf *Workflow
	// base is the version whose steps are listed first: the current one, or the
	// one that the board is limited to.
	current, base *Version
	baseSeen      visibility.Result

	steps  map[uuid.UUID]*stepCount
	hidden int
	// choice says that the base version has a choice hidden from the reader or, if
	// a step is full, that any version does. full says that a step has more runs
	// than were read.
	choice, full bool
}

func (c *counter) count(ctx context.Context) error {
	var err error
	if c.baseSeen, err = c.judgeVersion(ctx, c.base); err != nil {
		return err
	}
	c.choice = c.baseSeen.AnyHiddenChoice
	all, err := c.exact(ctx, c.wf)
	if err != nil {
		return err
	}
	ids, err := c.openSteps(ctx, c.wf)
	if err != nil {
		return err
	}
	var exact map[uuid.UUID]int
	if all[c.wf.ID] {
		if exact, err = c.exactOpen(ctx, c.wf, ids); err != nil {
			return err
		}
		ids = nil
		// The runs at steps of older versions are read all the same, to find the
		// version that names the step.
		for id, n := range exact {
			if _, ok := c.base.find(id); ok {
				c.steps[id] = &stepCount{Count: Count{N: n}, newest: c.base}
			} else {
				ids = append(ids, id)
			}
		}
	}
	targets := make([]target, len(ids))
	for i, id := range ids {
		targets[i] = target{id, c.wf}
	}
	groups, err := c.groups(ctx, "step_id = s.id AND closed_at IS NULL", targets)
	if err != nil {
		return err
	}
	for _, g := range groups {
		if err := c.add(ctx, g); err != nil {
			return err
		}
	}
	for id, s := range c.steps {
		if n, ok := exact[id]; ok && s.N == s.read {
			s.N = n
		} else if s.read > countLimit {
			s.Count, c.full = Count{NotAll: true}, true
		}
	}
	if !c.full || c.choice {
		return nil
	}
	// Every version counts, not only those of the runs that were read: which
	// those are would tell of runs the reader may not see (ADR-024-E4).
	versions, err := c.versionsOf(ctx, c.wf)
	if err != nil {
		return err
	}
	for _, v := range versions {
		seen, err := c.judgeVersion(ctx, v)
		if err != nil {
			return err
		}
		c.choice = c.choice || seen.AnyHiddenChoice
	}
	return nil
}

// add counts the runs of a group where they belong. The first rule that fits
// wins.
func (c *counter) add(ctx context.Context, g *group) error {
	s := c.steps[g.id]
	if s == nil {
		s = &stepCount{}
		c.steps[g.id] = s
	}
	s.read += g.read
	if g.run.version == nil || (c.wf.only != nil && *g.run.version != *c.wf.only) {
		return nil
	}
	v := c.versions[*g.run.version]
	seen, err := c.see(ctx, &g.run)
	if err != nil || seen == nil || g.readable == 0 {
		return err
	}
	if seen.underHidden() {
		c.hidden += g.readable
		return nil
	}
	s.N += g.readable
	if s.newest == nil || s.newest.Number < v.Number {
		s.newest = v
	}
	return nil
}

// list is the steps the reader may see: those of the base version, then those of
// other versions.
func (c *counter) list(ctx context.Context) ([]BoardStep, error) {
	out, listed := []BoardStep{}, map[uuid.UUID]bool{}
	if c.base != nil && c.base.Definition != nil {
		for i := range c.base.Definition.Steps {
			key := c.base.Definition.Steps[i].Key
			if c.baseSeen.StepHidden(key) || c.baseSeen.HiddenChoice(key) {
				continue
			}
			id, n := c.base.StepIDs[key], Count{}
			if s := c.steps[id]; s != nil {
				n = s.Count
			}
			listed[id] = true
			out = append(out, c.entry(id, c.base, n))
		}
	}
	type other struct {
		BoardStep
		at int // in its version's definition
	}
	var others []other
	for id, s := range c.steps {
		if listed[id] {
			continue
		}
		v := s.newest
		if v == nil && s.NotAll && c.wf.only == nil {
			// Nobody's run was counted, so the versions of the runs that were
			// read are no one's business: the workflow's own versions decide.
			var err error
			if v, err = c.newestShowing(ctx, id); err != nil {
				return nil, err
			}
		}
		if v == nil {
			continue
		}
		e := c.entry(id, v, s.Count)
		if e.InCurrent {
			v = c.current
		}
		at, _ := v.find(id)
		others = append(others, other{e, at})
	}
	slices.SortFunc(others, func(a, b other) int { return cmp.Or(b.Version-a.Version, a.at-b.at) })
	for _, o := range others {
		out = append(out, o.BoardStep)
	}
	return out, nil
}

// entry is the step as the current version names it, or v if that one doesn't
// have it.
func (c *counter) entry(id uuid.UUID, v *Version, n Count) BoardStep {
	_, in := c.current.find(id)
	if in {
		v = c.current
	}
	at, _ := v.find(id)
	key := v.Definition.Steps[at].Key
	return BoardStep{ID: id, Key: key, Label: labelOf(v.labels, key), InCurrent: in, Version: v.Number, Runs: n}
}

// newestShowing is the workflow's newest version with the step, nil if it is
// hidden from the reader in any version.
func (c *counter) newestShowing(ctx context.Context, id uuid.UUID) (*Version, error) {
	all, err := c.versionsOf(ctx, c.wf)
	if err != nil {
		return nil, err
	}
	var newest *Version
	for _, v := range all {
		at, ok := v.find(id)
		if !ok {
			continue
		}
		seen, err := c.judgeVersion(ctx, v)
		if err != nil {
			return nil, err
		}
		if key := v.Definition.Steps[at].Key; seen.StepHidden(key) || seen.HiddenChoice(key) {
			return nil, nil //nolint:nilnil // hidden, as said above
		}
		if newest == nil || newest.Number < v.Number {
			newest = v
		}
	}
	return newest, nil
}

// underHidden reports whether an open run with a saved step is the board's
// "hidden" rather than its step's: the step is hidden or a hidden choice, which
// it stays under when it goes on (D8-b), or the run is a retry (E4-7).
func (v *Visible) underHidden() bool {
	if v.hiddenRetry() || v.step == nil {
		return true
	}
	key, ok := v.Version.StepKey(*v.step)
	return !ok || v.hides(key)
}

// find is the step's place in the definition.
func (v *Version) find(id uuid.UUID) (at int, ok bool) {
	if v == nil || v.Definition == nil {
		return 0, false
	}
	at = slices.IndexFunc(v.Definition.Steps, func(s def.Step) bool { return v.StepIDs[s.Key] == id })
	return at, at >= 0
}

// judgeVersion is what the reader may see of a version, without a run.
func (r *Reader) judgeVersion(ctx context.Context, v *Version) (visibility.Result, error) {
	if v == nil {
		return visibility.OfDefinition(r.Types, nil, visibility.Mask{}), nil
	}
	mask, err := r.MaskOf(ctx, v.Entity)
	if err != nil {
		return visibility.Result{}, err
	}
	return visibility.OfDefinition(r.Types, v.Definition, mask), nil
}

// versionsOf reads the versions a run on the board can follow.
func (r *Reader) versionsOf(ctx context.Context, wf *Workflow) ([]*Version, error) {
	ids := []uuid.UUID{}
	if wf.only != nil {
		ids = append(ids, *wf.only)
	}
	if err := r.loadVersions(ctx, ids...); err != nil {
		return nil, err
	}
	if wf.only == nil {
		var err error
		if ids, err = r.readVersions(ctx, "v.definition_id = $2::uuid", wf.ID); err != nil {
			return nil, err
		}
	}
	out := make([]*Version, len(ids))
	for i, id := range ids {
		out[i] = r.versions[id]
	}
	return out, nil
}

// failed counts the failed runs of each workflow. Where one failed doesn't
// matter: it counts here and nowhere else (E4-6).
func (r *Reader) failed(ctx context.Context, wfs []*Workflow) (map[uuid.UUID]Count, error) {
	all, err := r.exact(ctx, wfs...)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Count, len(wfs))
	var fast []uuid.UUID
	var slow []target
	for _, w := range wfs {
		if all[w.ID] {
			fast = append(fast, w.ID)
		} else {
			slow = append(slow, target{w.ID, w})
		}
	}
	if len(fast) > 0 {
		// Workflow by workflow, for the reason that exactOpen goes step by step.
		counts, err := r.tally(ctx, `
SELECT s.id, x.n FROM unnest($2::uuid[]) s (id), LATERAL (
    SELECT count(*) AS n FROM workflow_ref WHERE tenant_id = $1 AND definition_id = s.id AND outcome = 'failed') x`, authz.UUIDTexts(fast))
		if err != nil {
			return nil, err
		}
		for id, n := range counts {
			out[id] = Count{N: n}
		}
	}
	groups, err := r.groups(ctx, "outcome = 'failed'", slow)
	if err != nil {
		return nil, err
	}
	read := map[uuid.UUID]int{}
	for _, g := range groups {
		c := out[g.id]
		if read[g.id] += g.read; read[g.id] > countLimit {
			c.NotAll = true
		}
		if g.run.version != nil && (g.wf.only == nil || *g.run.version == *g.wf.only) {
			seen, err := r.see(ctx, &g.run)
			if err != nil {
				return nil, err
			}
			if seen != nil {
				c.N += g.readable
			}
		}
		out[g.id] = c
	}
	return out, nil
}

// exact says of which workflows the reader's runs may be counted from an index
// alone, without a limit: their rule admits every record of the type, and
// nothing is masked from them in any record type. That is about the reader's
// rights and masks and never about their being an administrator.
//
// Such a count can take in a run that its own page hides, because only the
// run's row could tell: one whose chain of starters wasn't recorded. Only runs
// from before S89 are such, and no customer has any. The same goes for a run
// that follows, or was started by, a version that is hidden without a mask
// because it can't be read. Of that the current version alone is checked here:
// if something in it is hidden, the runs are counted the slow way.
func (r *Reader) exact(ctx context.Context, wfs ...*Workflow) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	nothing, err := r.NothingMasked(ctx)
	if err != nil || !nothing {
		return out, err
	}
	ids, every := make([]uuid.UUID, len(wfs)), map[string]bool{}
	for i, w := range wfs {
		ids[i] = w.current
	}
	if err := r.loadVersions(ctx, ids...); err != nil {
		return nil, err
	}
	for _, w := range wfs {
		if w.only != nil {
			continue
		}
		if _, ok := every[w.Entity]; !ok {
			rule, err := r.Read(ctx, w.Entity, 0)
			if err != nil {
				return nil, err
			}
			every[w.Entity] = rule.AllRows
		}
		seen, err := r.judgeVersion(ctx, r.versions[w.current])
		if err != nil {
			return nil, err
		}
		out[w.ID] = every[w.Entity] && !seen.AnyHiddenChoice
	}
	return out, nil
}

// tally runs a query of ids and numbers on the tenant and args.
func (r *Reader) tally(ctx context.Context, sql string, args ...any) (map[uuid.UUID]int, error) {
	rows, err := r.Tx.Query(ctx, sql, append([]any{r.Tenant}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("workflowruns: count runs: %w", err)
	}
	out := map[uuid.UUID]int{}
	var (
		id uuid.UUID
		n  int
	)
	if _, err := pgx.ForEachRow(rows, []any{&id, &n}, func() error { out[id] = n; return nil }); err != nil {
		return nil, fmt.Errorf("workflowruns: count runs: %w", err)
	}
	return out, nil
}

// exactOpen counts every open run at the steps, from workflow_ref_open alone. It
// counts step by step: grouped in one go, the runs of a large workflow would be
// planned as a scan of the whole table.
func (r *Reader) exactOpen(ctx context.Context, wf *Workflow, steps []uuid.UUID) (map[uuid.UUID]int, error) {
	return r.tally(ctx, `
SELECT s.id, x.n FROM unnest($3::uuid[]) s (id), LATERAL (
    SELECT count(*) AS n FROM workflow_ref WHERE tenant_id = $1 AND definition_id = $2::uuid AND step_id = s.id AND closed_at IS NULL) x`,
		wf.ID, authz.UUIDTexts(steps))
}

// openSteps lists the steps with an open run. It jumps from one step to the next
// in workflow_ref_open, so it reads one entry for each step and not each run.
func (r *Reader) openSteps(ctx context.Context, wf *Workflow) ([]uuid.UUID, error) {
	rows, err := r.Tx.Query(ctx, `
WITH RECURSIVE s (id) AS (
    (SELECT step_id FROM workflow_ref
     WHERE tenant_id = $1 AND definition_id = $2::uuid AND closed_at IS NULL AND step_id IS NOT NULL ORDER BY step_id LIMIT 1)
    UNION ALL
    SELECT (SELECT w.step_id FROM workflow_ref w
            WHERE w.tenant_id = $1 AND w.definition_id = $2::uuid AND w.closed_at IS NULL AND w.step_id > s.id ORDER BY w.step_id LIMIT 1)
    FROM s WHERE s.id IS NOT NULL
)
SELECT id FROM s WHERE id IS NOT NULL`, r.Tenant, wf.ID)
	if err != nil {
		return nil, fmt.Errorf("workflowruns: read steps with runs: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("workflowruns: read steps with runs: %w", err)
	}
	return out, nil
}

// target is what one count is of: a step of a workflow, or its failed runs, then
// with the workflow's own id.
type target struct {
	id uuid.UUID
	wf *Workflow
}

// group is runs of one target that visibility can't tell apart. read is how many
// there are among those read, readable how many of them are on a record that the
// reader can read.
type group struct {
	target
	run            Run
	read, readable int
}

// groups reads at most countLimit+1 runs of each target, oldest first, and loads
// the versions they need. cond selects a target's runs.
func (r *Reader) groups(ctx context.Context, cond string, targets []target) ([]*group, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	var ids, defs, entities []uuid.UUID
	var wfs []*Workflow
	byKey := map[[2]uuid.UUID]*Workflow{}
	for _, t := range targets {
		ids, defs, entities, wfs = append(ids, t.id), append(defs, t.wf.ID), append(entities, t.wf.entityID), append(wfs, t.wf)
		byKey[[2]uuid.UUID{t.id, t.wf.ID}] = t.wf
	}
	args := []any{r.Tenant, authz.UUIDTexts(ids), authz.UUIDTexts(defs), authz.UUIDTexts(entities)}
	rule, ruleArgs, err := r.readable(ctx, wfs, len(args))
	if err != nil {
		return nil, err
	}
	readable, join := "count(*)", ""
	if rule != "" {
		readable = "count(r.id)"
		join = "LEFT JOIN records r ON r.tenant_id = w.tenant_id AND r.id = w.record_id AND " + rule
	}
	rows, err := r.Tx.Query(ctx, `
SELECT s.id, s.definition, x.* FROM unnest($2::uuid[], $3::uuid[], $4::uuid[]) s (id, definition, entity), LATERAL (
    SELECT w.version, w.retried, w.starter_version_ids IS NOT NULL AND w.starter_step_ids IS NOT NULL, w.starter_version_ids, w.starter_step_ids,
           count(*), `+readable+`
    FROM (SELECT tenant_id, record_id, definition_version_id AS version, retry_of IS NOT NULL AS retried, starter_version_ids, starter_step_ids
          FROM workflow_ref WHERE tenant_id = $1 AND definition_id = s.definition AND `+cond+`
          ORDER BY outbox_id LIMIT `+strconv.Itoa(countLimit+1)+`) w
    `+join+`
    GROUP BY w.version, w.retried, w.starter_version_ids, w.starter_step_ids) x`, append(args, ruleArgs...)...)
	if err != nil {
		return nil, fmt.Errorf("workflowruns: count runs: %w", err)
	}
	var runs []*Run
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (*group, error) {
		var (
			g       group
			wf      uuid.UUID
			retried bool
		)
		err := row.Scan(&g.id, &wf, &g.run.version, &retried, &g.run.chain, &g.run.starterVersions, &g.run.starterSteps, &g.read, &g.readable)
		if retried {
			g.run.retryOf = &uuid.Nil // which one doesn't matter here
		}
		g.wf, runs = byKey[[2]uuid.UUID{g.id, wf}], append(runs, &g.run)
		if g.wf != nil && g.id != g.wf.ID {
			g.run.step = &g.id
		}
		return &g, err
	})
	if err != nil {
		return nil, fmt.Errorf("workflowruns: count runs: %w", err)
	}
	return out, r.load(ctx, runs)
}

// readable is the test of whether the record r of a run is of the type that its
// workflow is for (s.entity) and the reader can read it, "" if they can read
// every record. Its placeholders come after argBase.
func (r *Reader) readable(ctx context.Context, wfs []*Workflow, argBase int) (string, []any, error) {
	var (
		terms []string
		args  []any
		every = true
		seen  = map[uuid.UUID]bool{}
	)
	for _, w := range wfs {
		if seen[w.entityID] {
			continue
		}
		seen[w.entityID] = true
		args = append(args, w.entityID)
		term := "r.entity_definition_id = $" + strconv.Itoa(argBase+len(args)) + "::uuid"
		rule, err := r.Read(ctx, w.Entity, argBase+len(args))
		if err != nil {
			return "", nil, err
		}
		if !rule.AllRows {
			every = false
			term += " AND (" + ruleOf(rule) + ")"
			args = append(args, rule.Args...)
		}
		terms = append(terms, term)
	}
	switch {
	case every:
		return "", nil, nil
	case len(terms) == 1:
		// Without s: the records are then read once and not for every step.
		return terms[0], args, nil
	}
	return "r.entity_definition_id = s.entity AND ((" + strings.Join(terms, ") OR (") + "))", args, nil
}

// ruleOf is the read rule as one predicate.
func ruleOf(l authz.ListRead) string {
	if len(l.CountBranches) == 0 {
		return l.CountWhere
	}
	return "(" + strings.Join(l.CountBranches, ") OR (") + ")"
}

// Cards returns up to limit runs of the entry, oldest first, after the run
// after, and whether another run follows that the reader may see. It reads on
// until the page is full or there are no more runs, so that a short page never
// shows that some are hidden.
func (r *Reader) Cards(ctx context.Context, wf *Workflow, entry Entry, after uuid.UUID, limit int) (cards []Card, more bool, err error) {
	q, err := r.cardQuery(ctx, wf, entry)
	if err != nil || q == nil {
		return nil, false, err
	}
	for size := limit + 1; ; size = cardBatch {
		runs, err := q.read(ctx, r.Tx, after, size)
		if err != nil {
			return nil, false, err
		}
		if err := r.load(ctx, runs); err != nil {
			return nil, false, err
		}
		for _, run := range runs {
			v, err := r.see(ctx, run)
			if err != nil {
				return nil, false, err
			}
			if v == nil || (!entry.Failed && v.underHidden() != entry.Hidden) {
				continue
			}
			if len(cards) == limit {
				return cards, true, r.since(ctx, entry, cards)
			}
			cards = append(cards, Card{Visible: v})
		}
		if len(runs) < size {
			return cards, false, r.since(ctx, entry, cards)
		}
		after = runs[len(runs)-1].ID
	}
}

// cardQuery reads an entry's runs in the order of their ids.
type cardQuery struct {
	// parts are the queries of which each gives the next runs of a part of the
	// entry, in order; together they give the next runs of the entry.
	parts []string
	args  []any // $1 is the tenant; read adds the id to start after
}

func (q *cardQuery) read(ctx context.Context, tx pgx.Tx, after uuid.UUID, size int) ([]*Run, error) {
	limit := " ORDER BY outbox_id LIMIT " + strconv.Itoa(size)
	start := " AND w.outbox_id > $" + strconv.Itoa(len(q.args)+1) + "::uuid"
	parts := make([]string, len(q.parts))
	for i, p := range q.parts {
		parts[i] = "(" + strings.ReplaceAll(p, "{next}", start+limit) + ")"
	}
	// The limit over all of them matters even for one part, which can read several
	// steps: the next batch starts after the last run of this one, so none may be
	// missing before it.
	next := "SELECT outbox_id FROM (" + strings.Join(parts, " UNION ") + ") p" + limit
	// Each run is looked up by its key: as one join, a batch of 1,000 would be
	// planned as a scan of the whole table.
	rows, err := tx.Query(ctx, "WITH next AS ("+next+") SELECT x.* FROM next n, LATERAL ("+runSelect+
		" AND outbox_id = n.outbox_id LIMIT 1) x ORDER BY x.outbox_id", append(slices.Clone(q.args), after)...)
	if err != nil {
		return nil, fmt.Errorf("workflowruns: list the runs of a step: %w", err)
	}
	runs, err := pgx.CollectRows(rows, scanRun)
	if err != nil {
		return nil, fmt.Errorf("workflowruns: list the runs of a step: %w", err)
	}
	return runs, nil
}

// cardQuery is nil if the entry has no run.
func (r *Reader) cardQuery(ctx context.Context, wf *Workflow, entry Entry) (*cardQuery, error) {
	steps, retried := []uuid.UUID{entry.Step}, false
	if entry.Hidden {
		var err error
		if steps, retried, err = r.hiddenSteps(ctx, wf); err != nil || (len(steps) == 0 && !retried) {
			return nil, err
		}
	}
	q := &cardQuery{args: []any{r.Tenant, wf.ID}}
	rule, err := r.Read(ctx, wf.Entity, len(q.args)+1)
	if err != nil {
		return nil, err
	}
	from, version := "FROM workflow_ref w ", ""
	if !rule.AllRows {
		q.args = append(append(q.args, wf.entityID), rule.Args...)
		from += "JOIN records r ON r.tenant_id = w.tenant_id AND r.id = w.record_id AND r.entity_definition_id = $3::uuid AND (" + ruleOf(rule) + ") "
	}
	bind := func(v any) string {
		q.args = append(q.args, v)
		return "$" + strconv.Itoa(len(q.args))
	}
	if wf.only != nil {
		version = " AND w.definition_version_id = " + bind(*wf.only) + "::uuid"
	}
	part := func(cond string) string {
		return "SELECT w.outbox_id " + from + "WHERE w.tenant_id = $1 AND w.definition_id = $2::uuid AND " + cond + version + "{next}"
	}
	switch {
	case entry.Failed:
		q.parts = append(q.parts, part("w.outcome = 'failed'"))
	default:
		if len(steps) > 0 {
			q.parts = append(q.parts, "SELECT x.outbox_id FROM unnest("+bind(authz.UUIDTexts(steps))+"::uuid[]) s (id), LATERAL ("+
				part("w.step_id = s.id AND w.closed_at IS NULL")+") x")
		}
		if retried {
			q.parts = append(q.parts, part("w.closed_at IS NULL AND w.retry_of IS NOT NULL AND w.step_id IS NOT NULL"))
		}
	}
	return q, nil
}

// hiddenSteps lists the steps with an open run that are hidden, or a hidden
// choice, in any version, and says whether retried runs are hidden in any.
func (r *Reader) hiddenSteps(ctx context.Context, wf *Workflow) (steps []uuid.UUID, retried bool, err error) {
	versions, err := r.versionsOf(ctx, wf)
	if err != nil {
		return nil, false, err
	}
	open, err := r.openSteps(ctx, wf)
	if err != nil {
		return nil, false, err
	}
	shown, hidden := map[uuid.UUID]bool{}, map[uuid.UUID]bool{}
	for _, v := range versions {
		seen, err := r.judgeVersion(ctx, v)
		if err != nil {
			return nil, false, err
		}
		if seen.RunHidden {
			continue // so are all its runs
		}
		retried = retried || seen.AnyHiddenChoice
		for key, id := range v.StepIDs {
			if seen.StepHidden(key) || seen.HiddenChoice(key) {
				hidden[id] = true
			} else {
				shown[id] = true
			}
		}
	}
	for _, id := range open {
		// A step that no version read has is hidden. With one version alone, it is
		// a step of the others, whose runs aren't asked for.
		if hidden[id] || (!shown[id] && wf.only == nil) {
			steps = append(steps, id)
		}
	}
	return steps, retried, nil
}

// since fills in when each run reached the step, from the last row of its log.
func (r *Reader) since(ctx context.Context, entry Entry, cards []Card) error {
	if entry.Failed || entry.Hidden || len(cards) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, len(cards))
	for i, c := range cards {
		ids[i] = c.ID
	}
	rows, err := r.Tx.Query(ctx, `
SELECT DISTINCT ON (run_id) run_id, at, steps[cardinality(steps)] FROM workflow_walk_log
WHERE tenant_id = $1 AND run_id = ANY($2::uuid[])
ORDER BY run_id, at DESC, from_step_id IS NOT NULL DESC, walk_step_id DESC`, r.Tenant, authz.UUIDTexts(ids))
	if err != nil {
		return fmt.Errorf("workflowruns: read step log: %w", err)
	}
	reached := map[uuid.UUID]time.Time{}
	var (
		run, step uuid.UUID
		at        time.Time
	)
	if _, err := pgx.ForEachRow(rows, []any{&run, &at, &step}, func() error {
		if step == entry.Step {
			reached[run] = at
		}
		return nil
	}); err != nil {
		return fmt.Errorf("workflowruns: read step log: %w", err)
	}
	for i, c := range cards {
		if at, ok := reached[c.ID]; ok {
			cards[i].Since = &at
		}
	}
	return nil
}
