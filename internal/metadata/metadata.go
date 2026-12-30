// Package metadata compiles entity definitions (a JSON Schema 2020-12
// document, the fixed-column mapping, the number prefix and the state model),
// validates records against them, fills defaults, and classifies a new
// version of a definition against the previous one (PLAN-003 D-3-2, D-3-4,
// D-3-5, D-3-18).
//
// The package is pure: it imports no database, network or file-system code
// (import_test.go checks the graph). Every Compile builds its own
// jsonschema.Compiler with a loader that refuses every URL, so a schema can
// never read a file, call the network, or resolve a $ref against another
// tenant's $id.
//
// Paths in ErrInvalidDefinition and in Classify's result are JSON pointers
// into the definition as its JSON form (see Definition's tags), for example
// "/schema/properties/priority/default" or "/states/initial".
package metadata

import (
	"encoding/json"
	"errors"
	"strings"
)

// Caps on the schema document Compile accepts (TICK-360 (d)). A definition is
// tenant input: the caps bound the work one Compile and every later Validate
// can be made to do.
const (
	// MaxSchemaBytes is the largest Definition.Schema, in bytes.
	MaxSchemaBytes = 64 << 10
	// MaxSchemaDepth is the deepest nesting of JSON objects and arrays in
	// Definition.Schema; the root object is depth 1.
	MaxSchemaDepth = 32
)

// Fixed columns a schema property can map to (Definition.FixedColumns values).
const (
	ColumnState             = "state"
	ColumnRequesterID       = "requester_id"
	ColumnAssigneeID        = "assignee_id"
	ColumnAssignmentGroupID = "assignment_group_id"
)

// ColumnOrgUnitID is the record's org unit (records.org_unit_id, ADR-010 D7,
// D8; TICK-947). It is a fixed column but not a Definition.FixedColumns
// target: no schema property maps to it. The write pipeline sets it on create
// from the requester's primary unit (TICK-949); after that it is a stored
// field, field-masked on write and audited like the columns above, and never
// recomputed on read.
const ColumnOrgUnitID = "org_unit_id"

// ColumnData is the record's JSON document (records.data).
const ColumnData = "data"

// PayloadColumns are the records columns a record's payload is built from
// (records/store payloadExpr), and so the columns an audit entry's content
// and diff can carry. A derived column (db/audited-tables.yaml, TICK-1216)
// must never be one of them.
func PayloadColumns() []string {
	return []string{ColumnData, ColumnState, ColumnRequesterID, ColumnAssigneeID, ColumnAssignmentGroupID, ColumnOrgUnitID}
}

// UniqueKeyword marks a top-level property whose value must be unique within
// the entity type (P3-11). Its value is a boolean.
const UniqueKeyword = "x-nava-unique"

// ImmutableKeyword marks a top-level property whose value, once a record has
// a non-null one, no write may change or remove (ADR-005 §3.4 rule 2, P6-13).
// Its value is a boolean; false is the same as absent. The write pipeline
// enforces it on every update path (ErrFieldImmutable).
const ImmutableKeyword = "x-nava-immutable"

// Definition is an entity type as a tenant writes it.
type Definition struct {
	// Key names the entity type: ^[a-z][a-z0-9_]{1,40}$.
	Key string `json:"key"`
	// Schema is a JSON Schema 2020-12 document whose root is an object schema.
	Schema json.RawMessage `json:"schema"`
	// NumberPrefix prefixes record numbers: ^[A-Z]{2,6}$.
	NumberPrefix string `json:"number_prefix"`
	// FixedColumns maps a top-level schema property to the fixed column that
	// stores it: one of ColumnState, ColumnRequesterID, ColumnAssigneeID,
	// ColumnAssignmentGroupID. Exactly one property maps to ColumnState.
	FixedColumns map[string]string `json:"fixed_columns"`
	// States is the state model of the property mapped to ColumnState.
	States StateModel `json:"states"`
	// NumberingMode is how the type numbers its records (PLAN-003 D-3-9):
	// NumberingGaps or NumberingGapless. Empty compiles as NumberingGaps.
	// It lives on the type, not the version (entity_definitions.numbering_mode),
	// so changing it is not a schema change and Classify ignores it.
	NumberingMode NumberingMode `json:"numbering_mode,omitempty"`
	// Layout arranges the type's form (ADR-014); nil is the default rendering.
	// It changes nothing a record is validated against: Compile and Classify
	// ignore it, and CompileNew checks it.
	Layout *Layout `json:"layout,omitempty"`
	// Categories is the extra fields each category adds (ADR-015 D1), as the
	// exact bytes; nil is none.
	Categories json.RawMessage `json:"categories,omitempty"`
}

// NumberingMode is an entity type's record numbering mode (PLAN-003 D-3-9,
// entity_definitions_numbering_mode_check).
type NumberingMode string

const (
	// NumberingGaps takes the number in its own short transaction before the
	// create: a create that fails afterwards leaves its number unused. The
	// default.
	NumberingGaps NumberingMode = "gaps"
	// NumberingGapless takes the number last inside the create transaction:
	// a rolled-back create gives it back, and the type's creates queue on its
	// counter row.
	NumberingGapless NumberingMode = "gapless"
)

// Valid reports whether m is one of NumberingGaps or NumberingGapless.
func (m NumberingMode) Valid() bool { return m == NumberingGaps || m == NumberingGapless }

// StateModel is the set of states and the allowed transitions between them.
type StateModel struct {
	Initial     string       `json:"initial"`
	States      []string     `json:"states"`
	Transitions []Transition `json:"transitions"`
}

// Transition allows a record to move from one state to another. Label is
// presentation only (ADR-007-A2): a map from BCP-47 locale to a verb phrase
// for the move. It never authorises anything, and the compatibility class and
// the edge check ignore it.
type Transition struct {
	From  string            `json:"from"`
	To    string            `json:"to"`
	Label map[string]string `json:"label,omitempty"`
}

// edge is a Transition without its label: the comparable identity of an edge.
type edge struct{ from, to string }

func (t Transition) edge() edge { return edge{t.From, t.To} }

// Compat is the compatibility class of a new definition version against the
// previous one (D-3-5). The classes are ordered: a change takes the highest
// class of its parts.
type Compat int

const (
	// Compatible versions read every existing row unchanged.
	Compatible Compat = iota
	// NeedsBackfill versions change how existing rows read, and need a
	// backfill before they become current.
	NeedsBackfill
	// Breaking versions cannot be applied to existing rows. Anything the
	// classifier cannot prove compatible is Breaking.
	Breaking
)

// String returns the class name used in logs and API responses.
func (c Compat) String() string {
	switch c {
	case Compatible:
		return "compatible"
	case NeedsBackfill:
		return "needs_backfill"
	case Breaking:
		return "breaking"
	default:
		return "unknown"
	}
}

// ErrInvalidDefinition is returned by Compile when a definition is refused.
// Paths holds a JSON pointer to every offending location, sorted. It never
// carries library or OS error text.
type ErrInvalidDefinition struct {
	Paths []string
}

func (e *ErrInvalidDefinition) Error() string {
	return "metadata: invalid entity definition at " + strings.Join(e.Paths, ", ")
}

// ErrNilCompiled is returned by Classify when either argument is nil.
var ErrNilCompiled = errors.New("metadata: nil compiled definition")

// ErrKeyMismatch is returned by Classify when prev and next are versions of
// different entity types.
var ErrKeyMismatch = errors.New("metadata: definitions have different keys")

// FieldError is one validation failure: Path is a JSON pointer into the
// record and Code is the JSON Schema keyword that failed ("required",
// "type", "format", ...). For "required" and "additionalProperties" the
// path names the missing or extra property.
type FieldError struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

// Compiled is a definition that passed Compile. It is immutable and safe for
// concurrent use.
type Compiled struct {
	key           string
	numberPrefix  string
	numberingMode NumberingMode
	fixedColumns  map[string]string
	states        StateModel
	schema        *checker
	// doc is the decoded schema (numbers as json.Number); read only.
	doc map[string]any
	// defaults holds each top-level property's default as JSON, decoded
	// afresh on every ApplyDefaults so callers never share a value.
	defaults map[string]json.RawMessage
	// heavyDefault is the pointer of the default that takes too much work to
	// check, "" when there is none. See checkDefaults.
	heavyDefault string
	unique       []string
	// immutable holds the x-nava-immutable properties, sorted.
	immutable []string
	// filterable holds the x-nava-filterable properties, sorted by Key.
	filterable []FilterableField
	// categories is nil when the type has none.
	categories *categorySet
}

// pointer builds a JSON pointer (RFC 6901) from unescaped tokens.
func pointer(tokens ...string) string {
	var sb strings.Builder
	for _, t := range tokens {
		sb.WriteByte('/')
		t = strings.ReplaceAll(t, "~", "~0")
		sb.WriteString(strings.ReplaceAll(t, "/", "~1"))
	}
	return sb.String()
}
