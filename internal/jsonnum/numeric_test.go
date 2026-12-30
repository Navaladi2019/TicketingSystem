package jsonnum_test

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
)

// internal/server's TestWorkflowBodyValuesFitJSONB compares the file with
// PostgreSQL.
func TestFitsNumeric(t *testing.T) {
	raw, err := os.ReadFile("../workflow/def/testdata/jsonb-values.json")
	if err != nil {
		t.Fatal(err)
	}
	var values []struct {
		Value string `json:"value"`
		Holds bool   `json:"holds"`
	}
	if err := json.Unmarshal(raw, &values); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, v := range values {
		if strings.HasPrefix(v.Value, `"`) {
			continue
		}
		checked++
		if got := jsonnum.FitsNumeric(v.Value); got != v.Holds {
			t.Errorf("FitsNumeric(%s) = %v, want %v", v.Value, got, v.Holds)
		}
	}
	if checked == 0 {
		t.Error("the file has no numbers")
	}
}

// The answer costs no more than the text is long, whatever the exponent.
func TestFitsNumericWritesNoNumberOut(t *testing.T) {
	for _, s := range []string{"1e131071", "1e999999", "1e-999999", "1e1073741822", "7" + strings.Repeat("3", 99_999)} {
		if n := testing.AllocsPerRun(100, func() { jsonnum.FitsNumeric(s) }); n > 2 {
			t.Errorf("%.20s: %v allocations, want at most 2", s, n)
		}
	}
}
