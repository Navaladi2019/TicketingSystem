package store

import (
	"regexp"
	"slices"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// TICK-1216 (ADR-006-A3 D1, U4): the record payload, and so every audit
// entry's content and diff, reads only metadata.PayloadColumns. The audited
// manifest refuses a derived column (records.px_*) that is one of them, so
// this pins the other half: payloadExpr names no column outside the list.
func TestPayloadExprReadsOnlyPayloadColumns(t *testing.T) {
	fixed := map[string]string{
		"status": metadata.ColumnState, "requester": metadata.ColumnRequesterID,
		"assignee": metadata.ColumnAssigneeID, "group": metadata.ColumnAssignmentGroupID,
	}
	expr, _, err := payloadExpr(fixed, nil)
	if err != nil {
		t.Fatal(err)
	}
	// Drop string literals and parameter casts, then every identifier left
	// is a column or SQL vocabulary.
	stripped := regexp.MustCompile(`'[^']*'|\$\d+::text(\[\])?`).ReplaceAllString(expr, " ")
	sqlWords := []string{"case", "when", "is", "null", "then", "else", "end", "jsonb", "jsonb_build_object", "text"}
	for _, id := range regexp.MustCompile(`[a-z_][a-z0-9_]*`).FindAllString(stripped, -1) {
		if !slices.Contains(metadata.PayloadColumns(), id) && !slices.Contains(sqlWords, id) {
			t.Errorf("payloadExpr reads %q, which is not in metadata.PayloadColumns %v:\n%s", id, metadata.PayloadColumns(), expr)
		}
	}
	for _, c := range metadata.PayloadColumns() {
		if !regexp.MustCompile(`\b` + c + `\b`).MatchString(stripped) {
			t.Errorf("metadata.PayloadColumns lists %q, which payloadExpr does not read:\n%s", c, expr)
		}
	}
}
