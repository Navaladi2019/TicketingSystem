package def

import "github.com/Navaladi2019/TicketingSystem/internal/condition"

// Holds evaluates the condition against a decoded record, the comparison
// contract of the NextStep activity (P3-22a). It is condition.Field.Holds,
// which documents the contract, so a `when` leaf and a condition step compare
// the same way (ADR-019 D7).
func (c Condition) Holds(record map[string]any) bool {
	return condition.Field{Path: c.Field, Op: string(c.Op), Value: c.Value}.Holds(record)
}
