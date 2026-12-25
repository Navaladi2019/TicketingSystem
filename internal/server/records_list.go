package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/fieldindex"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// List endpoint (TICK-619, P3-34). The page and `total` share one predicate:
// tenant (RLS), entity type, authz.CompileRead, then the filters. Every field
// the request names (a filter, the sort, the default sort, the sort key a
// cursor carries) goes through authz.CheckQueryFields before any SQL runs.

const (
	listRecordsRoute    = "listRecords"
	defaultRecordsLimit = 50
	maxInValues         = 100
	defaultSortField    = "updated_at"
)

type rawQueryKey struct{}

// withRawQuery makes the request's query string available to handlers that
// take dynamic parameters (filter[<property>]) the generated binder cannot.
func withRawQuery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), rawQueryKey{}, r.URL.Query())))
	})
}

var (
	filterKeyRE = regexp.MustCompile(`^filter\[([^\[\]]+)\](?:\[(in|eq|lt|lte|gt|gte|empty)\])?$`)
	numberRE    = regexp.MustCompile(`^-?[0-9]+(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
)

// listFilter is one parsed filter. col is the fixed column ("" for a top-level
// data property); values are SQL-ready: text, uuid strings or JSON documents.
type listFilter struct {
	prop   string
	col    string
	values []any
	// op is eq, in, lt, lte, gt, gte or empty. A fixed column takes eq and in
	// only, and empty (r.<col> IS NULL) on a foreign-key column only.
	op string
	// raws are the unparsed values of a data filter: how they parse depends on
	// the registry row of the field, so resolve parses them (ADR-006 D6).
	raws []string
	// idx is the ready registry row a data filter reads through its side
	// table; nil for a fixed column.
	idx *pipeline.IndexField
}

// listPlan is a request resolved against one entity type version.
type listPlan struct {
	filters  []listFilter
	sortProp string // the property or created_at / updated_at named
	sortCol  string
	desc     bool
	limit    int
	// indexTerm rewrites the side-table EXISTS of one data field; nil is the
	// real term. Only the I5 mutants set it (WithListIndexTerm, integration
	// builds only).
	indexTerm IndexTerm
	// win is the open backfill window of the type, when one touches a filter
	// of this request (ADR-009 D12); nil otherwise.
	win *filterWindow
}

// filterWindow is what D12 needs of the type's newest schema backfill job
// while its window is open and a data filter names a field that job defaults.
type filterWindow struct {
	// fields are the filtered fields in the job's default_keys, with the
	// default the current version gives each.
	fields map[string]any
	// union is true for the UNION ALL shape: the job is running or has failed
	// records, no more than 1,000 rows remain, and exactly one filtered field
	// is in the window. Otherwise every field in the window uses the OR shape.
	union bool
	// target is the newest job's target_version, the key of its queue.
	target int
}

// windowFor returns the default of prop's filter when the window covers it.
func (pl *listPlan) windowFor(prop string) (any, bool) {
	if pl.win == nil {
		return nil, false
	}
	d, ok := pl.win.fields[prop]
	return d, ok
}

// fields are the top-level names the plan reads, for CheckQueryFields.
func (pl *listPlan) fields() []string {
	out := make([]string, 0, len(pl.filters)+1)
	for _, f := range pl.filters {
		out = append(out, f.prop)
	}
	return append(out, pl.sortProp)
}

func listInvalid(pointer, rule string) *problemError {
	return &problemError{problem.ValidationFailed, []problem.FieldError{invalid(pointer, rule)}, errors.New("invalid list query")}
}

// outsideQuery answers an outside user's filter or sort on any property they
// may not read alike, whether or not the type has it (ADR-017 D9).
func outsideQuery(pol *authz.Policy, p identity.Principal, q url.Values, sort *string) *problemError {
	if p.Kind != identity.PrincipalKindExternal {
		return nil
	}
	for _, k := range slices.Sorted(maps.Keys(q)) {
		if m := filterKeyRE.FindStringSubmatch(k); m != nil && len(q[k]) == 1 && !authz.Readable(pol, p, m[1]) {
			return &problemError{problem.MaskedField, []problem.FieldError{invalid("/"+escapePointer(m[1]), "masked")}, errors.New("field not on the read list")}
		}
	}
	if sort != nil && *sort != "" {
		name := strings.TrimPrefix(*sort, "-")
		if name != "created_at" && name != "updated_at" && !authz.Readable(pol, p, name) {
			return &problemError{problem.MaskedField, []problem.FieldError{invalid("/"+escapePointer(name), "masked")}, errors.New("field not on the read list")}
		}
	}
	return nil
}

// planList parses the query against def. It touches no database.
func planList(def *metadata.Compiled, q url.Values, sort *string, limit *int) (*listPlan, *problemError) {
	types, fixed := def.PropertyTypes(), def.FixedColumns()
	secret := def.SecretProperties()
	pl := &listPlan{sortProp: defaultSortField, sortCol: defaultSortField, desc: true, limit: defaultRecordsLimit}
	if limit != nil {
		pl.limit = *limit
	}
	keys := make([]string, 0, len(q))
	for k := range q {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if !strings.HasPrefix(k, "filter") {
			continue
		}
		m := filterKeyRE.FindStringSubmatch(k)
		if m == nil {
			return nil, listInvalid("/filter", "form")
		}
		prop, op := m[1], m[2]
		if op == "" {
			op = "eq"
		}
		isIn := op == "in"
		ptr := "/filter/" + escapePointer(prop)
		if len(q[k]) != 1 {
			return nil, listInvalid(ptr, "repeated")
		}
		_, known := types[prop]
		if !known || slices.Contains(secret, prop) {
			return nil, listInvalid(ptr, "unknown")
		}
		if op == "empty" {
			// ADR-013-A2 A2-2: checked before the data-filter branch below, so a
			// data field never reaches it. The masked-field gate (checkPlan)
			// sees the property because the filter joins pl.filters.
			col := fixed[prop]
			if !emptyFilterColumn(col) {
				return nil, listInvalid(ptr, "operator")
			}
			if q[k][0] != "true" {
				return nil, listInvalid(ptr, "type")
			}
			pl.filters = append(pl.filters, listFilter{prop: prop, col: col, op: op})
			continue
		}
		raws := []string{q[k][0]}
		if isIn {
			raws = strings.Split(q[k][0], ",")
			if len(raws) > maxInValues {
				return nil, listInvalid(ptr, "too_many")
			}
		}
		f := listFilter{prop: prop, col: fixed[prop], op: op}
		if f.col == "" {
			// A data filter is parsed once the registry says how (resolve).
			f.raws = raws
			pl.filters = append(pl.filters, f)
			continue
		}
		if op != "eq" && op != "in" {
			return nil, listInvalid(ptr, "operator")
		}
		for _, raw := range raws {
			v, ok := filterValue(f.col, raw)
			if !ok {
				return nil, listInvalid(ptr, "type")
			}
			f.values = append(f.values, v)
		}
		pl.filters = append(pl.filters, f)
	}
	if sort != nil && *sort != "" {
		name, desc := strings.CutPrefix(*sort, "-")
		col, isFixed := fixed[name]
		switch {
		case name == "created_at" || name == "updated_at":
			pl.sortProp, pl.sortCol = name, name
		case isFixed:
			pl.sortProp, pl.sortCol = name, col
		default:
			return nil, listInvalid("/sort", "unsortable")
		}
		pl.desc = desc
	}
	return pl, nil
}

// emptyFilterColumn reports whether filter[<property>][empty]=true is
// supported on the column: the three nullable foreign keys, nothing else.
func emptyFilterColumn(col string) bool {
	switch col {
	case metadata.ColumnAssignmentGroupID, metadata.ColumnAssigneeID, metadata.ColumnRequesterID:
		return true
	}
	return false
}

// leadColumn is the column a walked page puts first in its ORDER BY because the
// list filters it empty (ADR-013-A2 A2-2), or "". With a data-field filter it
// is "". Sorted by updated_at it is the first of the assignment group, the
// assignee and the requester that has the filter; sorted by state, the
// assignment group only; any other sort, none.
func (pl *listPlan) leadColumn() string {
	empty := map[string]bool{}
	for _, f := range pl.filters {
		if f.col == "" {
			return ""
		}
		if f.op == "empty" {
			empty[f.col] = true
		}
	}
	switch pl.sortCol {
	case "updated_at":
		for _, c := range []string{metadata.ColumnAssignmentGroupID, metadata.ColumnAssigneeID, metadata.ColumnRequesterID} {
			if empty[c] {
				return c
			}
		}
	case metadata.ColumnState:
		if empty[metadata.ColumnAssignmentGroupID] {
			return metadata.ColumnAssignmentGroupID
		}
	}
	return ""
}

// filterValue converts one raw filter value for a fixed column.
func filterValue(col, raw string) (any, bool) {
	if col == metadata.ColumnState {
		return raw, raw != ""
	}
	id, err := uuid.Parse(raw)
	return id.String(), err == nil
}

// checkPlan is the masked-field gate for everything the request names.
func checkPlan(pol *authz.Policy, p identity.Principal, pl *listPlan) error {
	return maskedFieldError(authz.CheckQueryFields(pol, p, pl.fields()))
}

func maskedFieldError(err error) error {
	if mf, ok := errors.AsType[*authz.ErrMaskedField](err); ok {
		return &problemError{problem.MaskedField, []problem.FieldError{invalid("/"+escapePointer(mf.Field), "masked")}, err}
	}
	return err
}

// where renders the filters as one predicate with placeholders from base+1.
// While a backfill window is open, a filter on a field the job defaults is
// answered for records not yet rewritten too (ADR-009 D12): in the OR shape,
// (<stored>) OR (<true for the default> AND <field absent>); in the UNION ALL
// shape this is the first arm and the stored predicate alone.
func (pl *listPlan) where(base int) (string, []any) { return pl.render(base, false) }

// whereSecond renders the second arm of the UNION ALL shape: the records that
// lack the field in storage, whose default satisfies the filter, and that the
// stored predicate does not already return. It exists only when win.union.
func (pl *listPlan) whereSecond(base int) (string, []any) { return pl.render(base, true) }

func (pl *listPlan) render(base int, second bool) (string, []any) {
	var (
		terms []string
		args  []any
	)
	next := func(v any, cast string) string {
		args = append(args, v)
		return "$" + strconv.Itoa(base+len(args)) + "::" + cast
	}
	done := map[uuid.UUID]bool{}
	for _, f := range pl.filters {
		if f.op == "empty" {
			// Only a fixed column gets here (planList); the column name is ours.
			terms = append(terms, "r."+f.col+" IS NULL")
			continue
		}
		switch f.col {
		case "":
			if f.idx != nil {
				// One EXISTS per field: every comparison of the field is ANDed
				// inside it, so one element must satisfy them all (ADR-006 D7).
				if done[f.idx.ID] {
					continue
				}
				done[f.idx.ID] = true
				var group []listFilter
				for _, g := range pl.filters {
					if g.col == "" && g.idx != nil && g.idx.ID == f.idx.ID {
						group = append(group, g)
					}
				}
				var stored string
				if f.idx.Storage == fieldindex.StorageSlot {
					stored = slotTerm(group, next)
				} else {
					stored = existsTerm(group, next)
				}
				if pl.indexTerm != nil && f.idx.Storage != fieldindex.StorageSlot {
					table, _ := f.idx.ValueType.SideTable()
					stored = pl.indexTerm(stored, table, f.idx.ID.String())
				}
				def, inWindow := pl.windowFor(f.prop)
				switch {
				case !inWindow || (pl.win.union && !second):
					terms = append(terms, stored)
				case second:
					dt, _ := defaultTrue(group, def, next)
					terms = append(terms, "("+queued(pl.win.target, next)+" AND "+dt+" AND "+fieldAbsent(f, next)+" AND ("+stored+") IS NOT TRUE)")
				default:
					dt, _ := defaultTrue(group, def, next)
					terms = append(terms, "("+stored+" OR ("+dt+" AND "+fieldAbsent(f, next)+"))")
				}
				continue
			}
			// A data filter with no side table is never answered from the data
			// document (the JSONB scan is gone): fail closed, match nothing.
			terms = append(terms, "false")
		case metadata.ColumnState:
			terms = append(terms, "r.state = ANY("+next(textsOf(f.values), "text[]")+")")
		default:
			terms = append(terms, "r."+f.col+" = ANY("+next(textsOf(f.values), "uuid[]")+")")
		}
	}
	if len(terms) == 0 {
		return "true", nil
	}
	return strings.Join(terms, " AND "), args
}

// hasIndexFilter reports whether any filter reads a typed side table.
func (pl *listPlan) hasIndexFilter() bool {
	return slices.ContainsFunc(pl.filters, func(f listFilter) bool { return f.idx != nil })
}

func textsOf(vs []any) []string {
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i], _ = v.(string)
	}
	return out
}

// listPos is the position a cursor carries: the sort it was issued for, the
// last row's sort value (nil for NULL) and id.
type listPos struct {
	Sort string  `json:"s"`
	Desc bool    `json:"d"`
	Val  *string `json:"v"`
	ID   string  `json:"i"`
	// Upd is the last row's updated_at, carried by the sorts that tie-break on
	// it (state and the foreign keys); empty for created_at and updated_at.
	Upd string `json:"u,omitempty"`
}

// tsLayouts returns the layouts of a timestamptz rendered as text.
func tsLayouts() []string {
	return []string{"2006-01-02 15:04:05.999999Z07:00", "2006-01-02 15:04:05.999999Z07"}
}

func validTS(v string) bool {
	return slices.ContainsFunc(tsLayouts(), func(l string) bool { _, err := time.Parse(l, v); return err == nil })
}

func (pl *listPlan) validPos(pos listPos) bool {
	if pos.Sort != pl.sortProp || pos.Desc != pl.desc {
		return false
	}
	if _, err := uuid.Parse(pos.ID); err != nil {
		return false
	}
	if pipeline.TieBreaksOnUpdatedAt(pl.sortCol) != (pos.Upd != "") || (pos.Upd != "" && !validTS(pos.Upd)) {
		return false
	}
	if pos.Val == nil {
		return true
	}
	switch pl.sortCol {
	case "created_at", "updated_at":
		return validTS(*pos.Val)
	case metadata.ColumnState:
		return true
	}
	_, err := uuid.Parse(*pos.Val)
	return err == nil
}

// keyset renders the page predicate after pos, placeholders from base+1. It
// follows the store's ORDER BY: descending is NULLS FIRST, ascending NULLS
// LAST, and the tie-break is id (created_at, updated_at) or updated_at, id
// (state and the foreign keys). A row comparison keeps the predicate a range
// condition on the sort index, so a deep page costs what page 1 does; the
// NULL segment of a nullable column is handled apart.
func (pl *listPlan) keyset(pos listPos, base int) (string, []any) {
	col := "r." + pl.sortCol
	if oc := pl.orderColumn(); oc != "" {
		col = "r." + oc
	}
	n := base
	arg := func(cast string) string { n++; return "$" + strconv.Itoa(n) + "::" + cast }
	op := ">"
	if pl.desc {
		op = "<"
	}
	// tail is the row comparison of the columns after col.
	tailCols, tailArgs, args := "r.id", "", []any{}
	if pipeline.TieBreaksOnUpdatedAt(pl.sortCol) {
		tailCols = "r.updated_at, r.id"
	}
	valArg := ""
	if pos.Val != nil {
		cast := "uuid"
		switch pl.sortCol {
		case "created_at", "updated_at":
			cast = "timestamptz"
		case metadata.ColumnState:
			cast = "text"
		}
		valArg = arg(cast)
		args = append(args, *pos.Val)
	}
	if pos.Upd != "" {
		tailArgs = arg("timestamptz") + ", "
		args = append(args, pos.Upd)
	}
	tailArgs += arg("uuid")
	args = append(args, pos.ID)
	tail := "(" + tailCols + ") " + op + " (" + tailArgs + ")"
	if pos.Val == nil {
		if pl.desc {
			// NULLs come first: the rest of the segment, then every non-NULL.
			return "(" + col + " IS NOT NULL OR " + tail + ")", args
		}
		return "(" + col + " IS NULL AND " + tail + ")", args
	}
	pred := "((" + col + ", " + tailCols + ") " + op + " (" + valArg + ", " + tailArgs + "))"
	if !pl.desc && nullableSort(pl.sortCol) {
		pred = "(" + pred + " OR " + col + " IS NULL)" // NULLS LAST follow every value
	}
	return pred, args
}

// nullableSort reports whether col may hold NULL.
func nullableSort(col string) bool {
	switch col {
	case "assignee_id", "assignment_group_id", "requester_id":
		return true
	}
	return false
}

// listSerialSQL turns parallel workers off for the list's transaction.
const listSerialSQL = "SET LOCAL max_parallel_workers_per_gather = 0"

// ListRecords serves GET /api/v1/records/{entity}.
func (h *handlers) ListRecords(ctx context.Context, req api.ListRecordsRequestObject) (api.ListRecordsResponseObject, error) {
	// A data-filter list is timed from here to the response (ADR-006-A1
	// A1-4); watched is set only once its query has run, so a request refused
	// before any SQL is never observed.
	begun := time.Now()
	var watched *dataFilterList
	p, ok := identity.FromContext(ctx)
	if !ok || p.PrincipalID == uuid.Nil {
		return nil, errNoPrincipal
	}
	if h.pool == nil || h.acl == nil || h.cursors == nil {
		return nil, notImplemented()
	}
	if impossibleKey(req.Entity) {
		return h.notFound(ctx), nil
	}
	q, _ := ctx.Value(rawQueryKey{}).(url.Values)
	cq := url.Values{}
	maps.Copy(cq, q)
	cq.Set("_entity", req.Entity)
	claims, err := cursor.ClaimsFor(ctx, listRecordsRoute, cq)
	if err != nil {
		return nil, err
	}
	var out api.RecordList
	err = tenancy.InTenantTx(ctx, h.pool, p.TenantID, func(tx pgx.Tx) error {
		// The whole list runs serial (TICK-1099, ADR-006-E2-2 erratum): worker
		// start and Gather cost more than they save at these sizes, and each
		// worker is one more busy backend under load. Transaction-scoped; the
		// (3e) arm B seam keeps the server's settings.
		if !h.countParallel {
			if _, err := tx.Exec(ctx, listSerialSQL); err != nil {
				return fmt.Errorf("list records: serial plans: %w", err)
			}
		}
		def, curVersion, err := h.currentType(ctx, tx, p, req.Entity)
		if err != nil {
			return err
		}
		defID, err := pipeline.DefinitionID(ctx, tx, p.TenantID, req.Entity)
		if err != nil {
			return err
		}
		pol, err := h.policy(ctx, tx, p, req.Entity)
		if err != nil {
			return err
		}
		if perr := outsideQuery(pol, p, q, req.Params.Sort); perr != nil {
			return perr
		}
		pl, perr := planList(def, q, req.Params.Sort, req.Params.Limit)
		if perr != nil {
			return perr
		}
		pl.indexTerm = h.listIndexTerm
		// Before any SQL: filters, sort and the default sort.
		if err := checkPlan(pol, p, pl); err != nil {
			return err
		}
		// ADR-006 D6 after masked: flagged, ready, then the values.
		if err := h.resolveFilters(ctx, tx, p.TenantID, defID, req.Entity, def, pl); err != nil {
			return err
		}
		var pos *listPos
		if req.Params.Cursor != nil {
			raw, err := h.cursors.Decode(claims, *req.Params.Cursor)
			if err != nil {
				return &problemError{problem.InvalidCursor, nil, err}
			}
			pos = new(listPos)
			if err := json.Unmarshal(raw, pos); err != nil {
				return &problemError{problem.InvalidCursor, nil, err}
			}
			// The sort key the cursor carries is a named field too.
			if err := maskedFieldError(authz.CheckQueryFields(pol, p, []string{pos.Sort})); err != nil {
				return err
			}
			if !pl.validPos(*pos) {
				return &problemError{problem.InvalidCursor, nil, errors.New("cursor does not fit the query")}
			}
		}
		// A rule that ORs subjects (requester, assignee, share) is read as one
		// index-ordered branch per subject (TICK-644); CompileRead is the single
		// statement when there is nothing to split. One plan for both, so a
		// voided policy is counted once per request (ADR-010 D5b).
		// The caller's units for an under leaf, before rendering; the leaf
		// reads the closure in SQL (ADR-010 D7 as amended, TICK-1034).
		if pol, err = authz.ResolveUnder(ctx, tx, pol, p); err != nil {
			return err
		}
		// ADR-009 D12: the newest backfill job, read once, decides the shape of
		// a filter on a field it defaults. It runs before the shapes are
		// chosen: a filter in its window cannot drive a count (ADR-010-A5 A5-1).
		if err := h.resolveWindow(ctx, tx, p.TenantID, defID, def, pl); err != nil {
			return err
		}
		// The page shape of each region term, from a capped probe in this
		// transaction (ADR-010-A2 A2-5, A2-5a). It selects SQL text only:
		// the rows are the same in every shape. A probe error is a 500,
		// never another shape. Nothing about the choice reaches the
		// response or a log line (A2-6 requirement 2).
		shapes, err := authz.ChooseListShapes(ctx, tx, pol, p, defID, pl.limit+1, pl.matchFilters()...)
		if err != nil {
			return err
		}
		read := authz.ReadListShaped(pol, p, "r", 2, shapes)
		filt, filtArgs := pl.where(2 + len(read.Args))
		var filt2 string
		if pl.win != nil && pl.win.union {
			var args2 []any
			filt2, args2 = pl.whereSecond(2 + len(read.Args) + len(filtArgs))
			filtArgs = append(slices.Clone(filtArgs), args2...)
		}
		lq := pipeline.ListQuery{
			TenantID: p.TenantID, DefinitionID: defID,
			Where: filt, Args: append(slices.Clone(read.Args), filtArgs...), Branches: read.Branches,
			CountBranches: read.CountBranches, Materialize: read.Materialize,
			SortColumn: pl.sortCol, OrderColumn: pl.orderColumn(), LeadColumn: pl.leadColumn(), Desc: pl.desc, Limit: pl.limit + 1,
		}
		if read.Branches == nil {
			lq.Where = read.Where + " AND " + filt
			lq.CountWhere = read.CountWhere + " AND " + filt
		}
		if filt2 != "" {
			lq.UnionWhere = filt2
			if read.Branches == nil {
				lq.UnionWhere = read.Where + " AND " + filt2
				lq.UnionCountWhere = read.CountWhere + " AND " + filt2
			}
		}
		// Driver F's field and value follow every placeholder of the terms.
		lq.CountArgs = read.BindCountDrivers(2 + len(lq.Args))
		for _, d := range read.Drivers {
			lq.CountDrivers = append(lq.CountDrivers, pipeline.CountDriver{From: d.From, Key: d.Key, Col: d.Col})
		}
		if pos != nil {
			lq.Keyset, lq.KeysetArgs = pl.keyset(*pos, 2+len(lq.Args))
		}
		lq.BudgetCount = pl.hasIndexFilter()
		lq.CountDriven = pl.drivenCount(lq, read.AllRows, 2+len(read.Args))
		lq.CountDelay, lq.SkipCount = h.countDelay, h.skipCount
		if h.listQuery != nil {
			h.listQuery(lq, filt)
		}
		if h.listStatement != nil {
			if stmt, stmtArgs, err := pipeline.PageStatement(lq); err == nil {
				h.listStatement(stmt, stmtArgs)
			}
		}
		lq.CountBudgetOverride, lq.CountParallel = h.countBudgetOverride, h.countParallel
		// TICK-1099: the budgeted count runs beside the page, in a transaction
		// of its own on the count pool, scoped to the principal's tenant.
		if h.countPool != nil {
			lq.CountIn = func(ctx, actx context.Context, fn func(pgx.Tx) error) error {
				return tenancy.InTenantTx(ctx, h.countPool, p.TenantID, fn, tenancy.AcquireContext(actx))
			}
		}
		// The ACL narrows the list unless one read policy admits every row for
		// this caller (an admin under the seeded ACL), whatever the others
		// render (TICK-1231).
		narrowing := !read.AllRows
		started := time.Now()
		page, err := pipeline.List(ctx, tx, lq)
		h.observeCountPath(ctx, page)
		if pl.isDataFilterList() || pl.isNoFilterList() {
			// The query ran: the list is watched, a timeout included (A1-4).
			// A list with no filter is timed into its own histogram (TICK-1310).
			watched = newDataFilterList(p.TenantID, defID, pl, narrowing, page)
			watched.noFilter = pl.isNoFilterList()
			if page != nil {
				watched.page, watched.countDur, watched.counted = page.PageDuration, page.CountDuration, page.CountRan
				watched.countAcquire, watched.countSerial = page.CountAcquire, page.CountSerial
			}
		}
		if err == nil && pl.hasIndexFilter() {
			h.observeIndexedList(ctx, time.Since(started), page, narrowing)
		}
		if err != nil {
			return err
		}
		out = api.RecordList{Items: make([]api.Record, 0, min(len(page.Records), pl.limit)), TotalState: api.RecordListTotalState(page.TotalState)}
		if page.TotalState != pipeline.TotalUnknown {
			out.Total = &page.Total
		}
		if page.TotalCapped {
			out.TotalCapped = &page.TotalCapped
		}
		fixedBy := map[int]map[string]string{}
		for _, rec := range page.Records[:min(len(page.Records), pl.limit)] {
			fixed, seen := fixedBy[rec.SchemaVersion]
			if !seen {
				if fixed, err = h.fixedColumnsOf(ctx, tx, req.Entity, rec.SchemaVersion, curVersion, def); err != nil {
					return err
				}
				fixedBy[rec.SchemaVersion] = fixed
			}
			// ADR-009 D11: the effective value, then the field masks.
			out.Items = append(out.Items, shapeRecord(pol, p, rec, pipeline.Effective(def, rec, fixed), fixed))
		}
		if len(page.Records) > pl.limit {
			last := pl.limit - 1
			pos := listPos{Sort: pl.sortProp, Desc: pl.desc, Val: page.SortKeys[last], ID: page.Records[last].ID.String()}
			if pipeline.TieBreaksOnUpdatedAt(pl.sortCol) {
				pos.Upd = page.Records[last].UpdatedAt.UTC().Format(tsLayouts()[0])
			}
			raw, err := json.Marshal(pos)
			if err != nil {
				return err
			}
			next, err := h.cursors.Encode(claims, raw)
			if err != nil {
				return fmt.Errorf("list records: %w", err)
			}
			out.NextCursor = &next
		}
		return nil
	})
	if watched != nil {
		h.observeDataFilterList(ctx, time.Since(begun), watched)
		// The edge records what lies outside this span (TICK-1306).
		if e := listEdgeOf(ctx); e != nil {
			e.handled(watched.rowACL, watched.noFilter)
		}
	}
	if errors.Is(err, entitytypes.ErrNotFound) || errors.Is(err, pipeline.ErrNotFound) {
		return h.notFound(ctx), nil
	}
	if err != nil {
		return nil, err
	}
	return api.ListRecords200JSONResponse(out), nil
}

func (r *notFoundResponse) VisitListRecordsResponse(w http.ResponseWriter) error { return r.write(w) }

var _ api.ListRecordsResponseObject = (*notFoundResponse)(nil)

// orderColumn is the column a walked page of pl orders by and its keyset
// compares, when that is not the sort column: px_list_at for the updated_at sort
// of a list with a promoted-field filter, so the slot indexes' (px_list_at, id)
// serve the page (ADR-006-A3 P-1). Empty otherwise.
func (pl *listPlan) orderColumn() string {
	if pl.sortCol != "updated_at" {
		return ""
	}
	slot := false
	for _, f := range pl.filters {
		if f.idx == nil || f.idx.Storage != fieldindex.StorageSlot {
			continue
		}
		// Inside a backfill window the filter also matches records that lack the
		// field (px_<s> and px_list_at NULL): order by updated_at then, which every
		// row has, at the price of not using the slot index meanwhile.
		if _, inWindow := pl.windowFor(f.prop); inWindow {
			return ""
		}
		slot = true
	}
	if slot {
		return pipeline.OrderPxListAt
	}
	return ""
}

// drivenCount is the driver of ADR-006-A4's count, or nil. All of these must
// hold (A4-1): the caller reads every row of the type (allRows); the filters
// are one side-table field and nothing else, fixed columns included; no
// Branches, CountDrivers or UnionWhere; no backfill window on the field; the
// count is budgeted. base is the number of placeholders before the filters', so
// the driver reuses the very arguments of the D7 EXISTS (S3, S5): the field id
// and the values come from the compiled plan entry, never from the request.
// hasCountDriver reports whether any term is counted from a driver. An unsplit
// read has one term with an empty driver (authz.ReadListShaped); it counts
// from records, as countArm does, so it does not stop the driven count
// (TICK-1099). The slice stays positional, one entry per branch.
func hasCountDriver(ds []pipeline.CountDriver) bool {
	for _, d := range ds {
		if d.From != "" {
			return true
		}
	}
	return false
}

func (pl *listPlan) drivenCount(lq pipeline.ListQuery, allRows bool, base int) *pipeline.DrivenCount {
	if !allRows || !lq.BudgetCount || len(lq.Branches) > 0 || hasCountDriver(lq.CountDrivers) || lq.UnionWhere != "" ||
		pl.win != nil || pl.indexTerm != nil || len(pl.filters) == 0 {
		return nil
	}
	first := pl.filters[0]
	if first.col != "" || first.idx == nil || first.idx.Storage == fieldindex.StorageSlot {
		return nil
	}
	for _, f := range pl.filters {
		if f.col != "" || f.idx == nil || f.idx.ID != first.idx.ID {
			return nil
		}
	}
	table, ok := first.idx.ValueType.SideTable()
	if !ok {
		return nil
	}
	// The placeholders existsTerm bound: the field id is $base+1, the values
	// follow. Rendering fieldCmps again with them binds nothing new.
	at := base + 1
	reuse := func(_ any, cast string) string { at++; return "$" + strconv.Itoa(at) + "::" + cast }
	cmp := fieldCmps(pl.filters, "v.value", reuse)
	at = base + 1
	return &pipeline.DrivenCount{
		Table: table, FieldArg: "$" + strconv.Itoa(base+1) + "::uuid",
		Cmp: cmp, DedupeCmp: fieldCmps(pl.filters, "w.value", reuse),
		Shape: drivenShape(pl.filters),
	}
}

// drivenShape is the kind of comparison fieldCmps renders for one field's
// filters: an equality (eq, or in of one value) pins the value whatever else is
// ANDed to it, then a longer in, then a range.
func drivenShape(fs []listFilter) pipeline.DrivenShape {
	shape := pipeline.DrivenRange
	for _, f := range fs {
		switch {
		case f.op == "in" && len(f.values) > 1:
			shape = pipeline.DrivenIn
		case sqlOp(f.op) == "=":
			return pipeline.DrivenEq
		}
	}
	return shape
}
