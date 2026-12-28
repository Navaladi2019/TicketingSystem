package server

// SPIKE (TICK-1919, RFC-059 section 7): ListRecords' own query building without
// its HTTP and definition reads, so the timed SQL is the route's. The lines
// are ListRecords' (records_list.go), less what this spike's requests never
// use: backfill windows, side-table filters and region shapes.

import (
	"encoding/json"
	"fmt"
	"net/url"
	"slices"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// SpikeListQuery is the list query of GET /records/{entity}?q&sort&limit for p,
// after the position after (SpikeAfter; nil for page 1). BudgetCount is always
// set: RFC-059 section 2 puts the count of a list with the company arm under
// CountBudget.
func SpikeListQuery(def *metadata.Compiled, pol *authz.Policy, p identity.Principal, defID uuid.UUID, q url.Values, sort string, limit int, after []byte) (pipeline.ListQuery, error) {
	pl, perr := planList(def, q, &sort, &limit)
	if perr != nil {
		return pipeline.ListQuery{}, perr
	}
	read := authz.ReadListShaped(pol, p, "r", 2, authz.ListShapes{})
	filt, filtArgs := pl.where(2 + len(read.Args))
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
	lq.CountArgs = read.BindCountDrivers(2 + len(lq.Args))
	for _, d := range read.Drivers {
		lq.CountDrivers = append(lq.CountDrivers, pipeline.CountDriver{From: d.From, Key: d.Key, Col: d.Col})
	}
	if after != nil {
		pos := new(listPos)
		if err := json.Unmarshal(after, pos); err != nil {
			return lq, err
		}
		if !pl.validPos(*pos) {
			return lq, fmt.Errorf("cursor %s does not fit the query", after)
		}
		lq.Keyset, lq.KeysetArgs = pl.keyset(*pos, 2+len(lq.Args))
	}
	lq.BudgetCount = true
	return lq, nil
}

// SpikeAfter is the position the next page starts after, nil on the last page.
func SpikeAfter(def *metadata.Compiled, q url.Values, sort string, limit int, page *pipeline.ListPage) ([]byte, error) {
	pl, perr := planList(def, q, &sort, &limit)
	if perr != nil {
		return nil, perr
	}
	if len(page.Records) <= pl.limit {
		return nil, nil
	}
	last := pl.limit - 1
	pos := listPos{Sort: pl.sortProp, Desc: pl.desc, Val: page.SortKeys[last], ID: page.Records[last].ID.String()}
	if pipeline.TieBreaksOnUpdatedAt(pl.sortCol) {
		pos.Upd = page.Records[last].UpdatedAt.UTC().Format(tsLayouts()[0])
	}
	return json.Marshal(pos)
}
