// Package preupgrade holds checks an operator runs on a database before
// upgrading to a release whose rules refuse something the old release
// accepted. A check reads stored data and changes nothing.
//
// StoredMarkers is TICK-893 (S21 follow-up, ADR-006 D8): since TICK-743
// metadata.Compile refuses a misplaced x-nava-filterable and any
// x-nava-searchable. A version published before that, which used either,
// no longer compiles, and every publish of its type then fails because
// Publish compiles the previous version first.
package preupgrade

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// codeInvalid is the Finding code of a refusal that is not a RefusalError.
const codeInvalid = "invalid_definition"

// Row is one stored version, as the check reads it.
type Row struct {
	TenantID     uuid.UUID
	DefinitionID uuid.UUID
	Version      int
	Definition   metadata.Definition
}

// Finding is one stored version that today's metadata.Compile refuses.
type Finding struct {
	TenantID     uuid.UUID
	DefinitionID uuid.UUID
	Key          string
	Version      int
	// Code is a metadata.Refusal* code, or "invalid_definition".
	Code  string
	Paths []string
	Err   string
}

func (f Finding) String() string {
	return fmt.Sprintf("tenant %s definition %s (%s) v%d: %s at %s",
		f.TenantID, f.DefinitionID, f.Key, f.Version, f.Code, strings.Join(f.Paths, ", "))
}

// Classify compiles each row and returns one Finding per row Compile refuses.
// A version that uses x-nava-filterable correctly compiles and is not
// reported.
func Classify(rows []Row) []Finding {
	var out []Finding
	for _, r := range rows {
		_, err := metadata.Compile(r.Definition)
		if err == nil {
			continue
		}
		f := Finding{TenantID: r.TenantID, DefinitionID: r.DefinitionID, Key: r.Definition.Key,
			Version: r.Version, Code: codeInvalid, Err: err.Error()}
		var ref *metadata.RefusalError
		var inv *metadata.ErrInvalidDefinition
		switch {
		case errors.As(err, &ref):
			f.Code, f.Paths = ref.Code, ref.Paths
		case errors.As(err, &inv):
			f.Paths = inv.Paths
		}
		out = append(out, f)
	}
	return out
}

// Querier is the part of pgx.Conn the check uses.
type Querier interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

const (
	tableExistsSQL = `SELECT to_regclass('public.entity_definition_versions') IS NOT NULL`
	columnSQL      = `SELECT EXISTS (SELECT 1 FROM information_schema.columns
 WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2)`

	// The text filter only narrows the read to versions that name a marker or
	// contain a \u escape (which can spell one: "x\u002dnava-searchable" is the
	// same key to Compile); Compile decides which of them are refused.
	selectSQL = `SELECT v.tenant_id, v.definition_id, v.version, d.key, d.number_prefix, %s,
       v.schema::text, v.fixed_columns, v.states, %s
  FROM entity_definition_versions v
  JOIN entity_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id
 WHERE (v.schema::text LIKE '%%x-nava-filterable%%' OR v.schema::text LIKE '%%x-nava-searchable%%' OR v.schema::text LIKE '%%\\u%%'%s)
 ORDER BY v.tenant_id, v.definition_id, v.version`
)

// StoredMarkers lists every stored version, of every tenant, that uses
// x-nava-filterable or x-nava-searchable and that metadata.Compile refuses.
// It reads across tenants, so q must be a connection row-level security does
// not filter: the bootstrap superuser, as nava-db roles uses. A database with
// no entity_definition_versions table (a fresh install) has nothing to list.
func StoredMarkers(ctx context.Context, q Querier) ([]Finding, error) {
	var exists bool
	if err := q.QueryRow(ctx, tableExistsSQL).Scan(&exists); err != nil {
		return nil, fmt.Errorf("preupgrade: look for entity_definition_versions: %w", err)
	}
	if !exists {
		return nil, nil
	}
	// Fail, rather than read nothing, when row-level security would filter the
	// read (every tenant table is FORCE RLS, so a non-superuser such as
	// nava_migrator sees no rows): "off" makes PostgreSQL raise an error.
	if _, err := q.Exec(ctx, "SET row_security = off"); err != nil {
		return nil, fmt.Errorf("preupgrade: SET row_security: %w", err)
	}
	has := func(table, col string) (bool, error) {
		var ok bool
		err := q.QueryRow(ctx, columnSQL, table, col).Scan(&ok)
		if err != nil {
			return false, fmt.Errorf("preupgrade: look for %s.%s: %w", table, col, err)
		}
		return ok, nil
	}
	cats, err := has("entity_definition_versions", "categories")
	if err != nil {
		return nil, err
	}
	modeCol := "'gaps'::text"
	if ok, err := has("entity_definitions", "numbering_mode"); err != nil {
		return nil, err
	} else if ok {
		modeCol = "d.numbering_mode"
	}
	catCol, catWhere := "NULL::text", ""
	if cats {
		catCol = "v.categories::text"
		catWhere = ` OR v.categories::text LIKE '%x-nava-filterable%' OR v.categories::text LIKE '%x-nava-searchable%' OR v.categories::text LIKE '%\\u%'`
	}
	rows, err := q.Query(ctx, fmt.Sprintf(selectSQL, modeCol, catCol, catWhere))
	if err != nil {
		return nil, fmt.Errorf("preupgrade: read stored versions: %w", err)
	}
	defer rows.Close()
	var all []Row
	for rows.Next() {
		var r Row
		var mode, schema string
		var cat *string
		var fixed, states []byte
		if err := rows.Scan(&r.TenantID, &r.DefinitionID, &r.Version, &r.Definition.Key, &r.Definition.NumberPrefix,
			&mode, &schema, &fixed, &states, &cat); err != nil {
			return nil, fmt.Errorf("preupgrade: scan stored version: %w", err)
		}
		r.Definition.NumberingMode = metadata.NumberingMode(mode)
		r.Definition.Schema = json.RawMessage(schema)
		if cat != nil {
			r.Definition.Categories = json.RawMessage(*cat)
		}
		if err := json.Unmarshal(fixed, &r.Definition.FixedColumns); err != nil {
			return nil, fmt.Errorf("preupgrade: fixed_columns of %s v%d: %w", r.DefinitionID, r.Version, err)
		}
		if err := json.Unmarshal(states, &r.Definition.States); err != nil {
			return nil, fmt.Errorf("preupgrade: states of %s v%d: %w", r.DefinitionID, r.Version, err)
		}
		all = append(all, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("preupgrade: read stored versions: %w", err)
	}
	return Classify(all), nil
}
