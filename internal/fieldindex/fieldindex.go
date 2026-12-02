// Package fieldindex names the field-index registry's value types and states
// (ADR-006 D2, P7-01). They are the values of record_index_fields'
// value_type and state CHECKs (db/migrations/20261127110000_field_index_tables.sql);
// TestP701RegistryChecksMatchFieldindex in internal/db/dbtest fails when the
// two drift apart.
package fieldindex

// ValueType is record_index_fields.value_type: which typed side table holds a
// field's values.
type ValueType string

// The four value types (ADR-006 D3, CTO ruling 1).
const (
	// TypeText is a JSON string, stored in rfv_text as text COLLATE "C".
	TypeText ValueType = "text"
	// TypeNum is a finite JSON number, stored in rfv_num as double precision.
	TypeNum ValueType = "num"
	// TypeTS is an RFC 3339 timestamp or a format: date day, stored in rfv_ts
	// as timestamptz.
	TypeTS ValueType = "ts"
	// TypeBool is a JSON boolean, stored in rfv_bool.
	TypeBool ValueType = "bool"
)

// ValueTypes returns every value type, in the order of the CHECK.
func ValueTypes() []ValueType { return []ValueType{TypeText, TypeNum, TypeTS, TypeBool} }

// SideTable returns the side table that holds values of type v, and false
// for a value that is not one of the four types. The name comes from this
// fixed set only, never from v itself, so a caller may splice it into SQL.
func (v ValueType) SideTable() (string, bool) {
	switch v {
	case TypeText:
		return "rfv_text", true
	case TypeNum:
		return "rfv_num", true
	case TypeTS:
		return "rfv_ts", true
	case TypeBool:
		return "rfv_bool", true
	}
	return "", false
}

// State is record_index_fields.state (ADR-006 D2, D6, D10, D11).
type State string

// The five states. Promoting and demoting are A3-5's transitions
// (TICK-1217, 20261202091000_field_index_slots.sql).
const (
	// StateBackfilling: the field is flagged and its existing values are
	// being copied (D10). The trigger keeps new writes; a filter answers 422
	// field_not_ready.
	StateBackfilling State = "backfilling"
	// StateReady: the side table holds every value; filters use it.
	StateReady State = "ready"
	// StateRemoving: the flag is gone and its side rows are being deleted
	// (D11). Filters answer 400 field_not_filterable; the trigger skips it.
	StateRemoving State = "removing"
	// StatePromoting: the field holds a slot and every write lands in both
	// the side table and px_<slot> while the sweep fills the slot (A3-5).
	// Filters read where storage says.
	StatePromoting State = "promoting"
	// StateDemoting: the field still holds its slot and every write lands in
	// both storages while the side rows are rebuilt (A3-5). Filters read
	// where storage says.
	StateDemoting State = "demoting"
)

// States returns every state, in the order of the CHECK.
func States() []State {
	return []State{StateBackfilling, StateReady, StateRemoving, StatePromoting, StateDemoting}
}

// Storage is record_index_fields.storage: where a filter on the field reads
// (ADR-006-A3 A3-2, A3-4).
type Storage string

// The two storages.
const (
	// StorageSide: the field's rfv_<type> side table (the default).
	StorageSide Storage = "side"
	// StorageSlot: the records.px_* column of the field's slot.
	StorageSlot Storage = "slot"
)

// Storages returns every storage, in the order of the CHECK.
func Storages() []Storage { return []Storage{StorageSide, StorageSlot} }

// slotColumns is record_index_fields.slot -> records column, slot n at n-1
// (A3-2; 20261202090000_records_px_slots.sql).
var slotColumns = [...]string{"px_num_1", "px_num_2", "px_text_1", "px_text_2", "px_ts_1"} //nolint:gochecknoglobals // fixed table

// SlotColumn returns the records column of slot n, and false for a number
// outside 1-5. The name comes from this fixed set only, never from n, so a
// caller may splice it into SQL.
func SlotColumn(n int16) (string, bool) {
	if n < 1 || int(n) > len(slotColumns) {
		return "", false
	}
	return slotColumns[n-1], true
}

// Slots returns the slot numbers a field of type v may hold, in order: the
// record_index_fields_slot_type_check CHECK. A bool field holds none.
func (v ValueType) Slots() []int16 {
	switch v {
	case TypeNum:
		return []int16{1, 2}
	case TypeText:
		return []int16{3, 4}
	case TypeTS:
		return []int16{5}
	case TypeBool:
	}
	return nil
}
