package metadata_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// tooMuchWork is the answer to a record that takes too much work to check.
func tooMuchWork() []metadata.FieldError { return []metadata.FieldError{{Path: "", Code: "schema"}} }

// numbersFrom are n different short numbers.
func numbersFrom(first, n int) []any {
	list := make([]any, n)
	for i := range list {
		list[i] = json.Number(strconv.Itoa(first + i))
	}
	return list
}

// A list of 400,000 wrong items in 25 branches made the library build 10
// million errors: 6.3 GB, 24 to 29 seconds (TICK-1954).
func TestVeryManyWrongItemsAreRefusedCheaply(t *testing.T) {
	const most = 128 << 20
	list := make([]any, 400_000)
	for i := range list {
		list[i] = json.Number("1")
	}
	branch := map[string]any{"items": map[string]any{"type": "string"}}
	got, n := validateAgainst(t, repeated("anyOf", 25, func(int) map[string]any { return branch }), list)
	if !slices.Equal(got, tooMuchWork()) {
		t.Errorf("Validate gives %d problems, the first %v; want only %v", len(got), got[:min(len(got), 1)], tooMuchWork())
	}
	if n > most {
		t.Errorf("allocates %d MB, want at most %d", n>>20, most>>20)
	}
}

// Work is limited where the number of problems is small too (TICK-1954).
func TestRecordOverTheWorkLimitIsRefused(t *testing.T) {
	long := make([]any, 60)
	for i := range long {
		long[i] = json.Number(strconv.Itoa(i+1) + strings.Repeat("3", 16_000))
	}
	for name, tc := range map[string]struct {
		schema map[string]any
		value  any
	}{
		"200 branches each read the whole list": {
			repeated("anyOf", 200, func(int) map[string]any { return map[string]any{"uniqueItems": true, "maxItems": 1} }),
			numbersFrom(0, 150_000),
		},
		"1,000 divisors of 40 digits each read every digit": {
			map[string]any{"items": repeated("anyOf", 1000, func(i int) map[string]any {
				return map[string]any{"multipleOf": json.Number("1" + strings.Repeat("0", 35) + strconv.Itoa(1001+2*i))}
			})},
			long,
		},
	} {
		t.Run(name, func(t *testing.T) {
			for range 2 { // the same answer every time
				if got, _ := validateAgainst(t, tc.schema, tc.value); !slices.Equal(got, tooMuchWork()) {
					t.Errorf("Validate gives %d problems, the first %v; want only %v", len(got), got[:min(len(got), 1)], tooMuchWork())
				}
			}
		})
	}
}

// A refused record lists the first 100 problems by path, then code, and does
// not say that there are more.
func TestValidateKeepsTheFirstProblems(t *testing.T) {
	const wrong = 1000
	schema := map[string]any{"items": map[string]any{"allOf": []any{map[string]any{"minimum": wrong}, map[string]any{"multipleOf": 5000}}}}
	var want []metadata.FieldError
	for i := range wrong {
		for _, code := range []string{"minimum", "multipleOf"} {
			if code == "minimum" || i > 0 { // 0 is a multiple of everything
				want = append(want, metadata.FieldError{Path: fmt.Sprintf("/l/%d", i), Code: code})
			}
		}
	}
	slices.SortFunc(want, func(a, b metadata.FieldError) int { return strings.Compare(a.Path+" "+a.Code, b.Path+" "+b.Code) })
	got, _ := validateAgainst(t, schema, numbersFrom(0, wrong))
	if !slices.Equal(got, want[:100]) {
		t.Errorf("Validate gives %d problems:\n%v\nwant the first 100:\n%v", len(got), got, want[:100])
	}
}
