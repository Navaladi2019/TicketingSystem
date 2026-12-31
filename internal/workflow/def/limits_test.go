package def

import (
	"fmt"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
)

// A small body can have very many problems, and each can be deep under a very
// long name. The check keeps at most 100, with pointers of at most 1 KB, while
// it looks for them: it runs in the API process of every tenant.
func TestProblemsOfALargeBodyStayWithinTheLimits(t *testing.T) {
	const (
		maxProblems, maxPointer = 100, 1024

		head  = `{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"ticket"},"start":"a","steps":[`
		tail  = `,"next":"z"},{"key":"z","type":"end"}]}`
		set   = head + `{"key":"a","type":"update_record","set":`
		cases = head + `{"key":"a","type":"branch","default":"z","cases":[`
	)
	list := func(item string, n int) string { return strings.TrimSuffix(strings.Repeat(item+",", n), ",") }
	members := func(name string, n int) string {
		var b strings.Builder
		for i := range n {
			fmt.Fprintf(&b, `,"%s%d":0`, name, i)
		}
		return b.String()
	}
	long := strings.Repeat("n", 100_000)
	type p = condition.Problem
	for _, tc := range []struct {
		name, body string
		megabytes  uint64 // that Check may allocate in all
		want       []p    // the first problems
	}{
		{"values jsonb cannot hold, under a long name", set + `{"f":{"` + long + `":[` + list(`"\u0000"`, 4000) + `]}}` + tail, 32,
			[]p{{Pointer: "/steps/0/set/f", Rule: "invalid"}}},
		{"values jsonb cannot hold", set + `{"f":[` + list(`"\u0000"`, 50_000) + `]}` + tail, 64,
			[]p{{Pointer: "/steps/0/set/f/0", Rule: "invalid"}, {Pointer: "/steps/0/set/f/1", Rule: "invalid"}, {Pointer: "/steps/0/set/f/10", Rule: "invalid"}}},
		{"values jsonb cannot hold, very deep", set + `{"f":` + strings.Repeat(`{"abcdefg":`, 5000) + `[` + list(`"\u0000"`, 1000) + `]` + strings.Repeat("}", 5000) + `}` + tail, 64,
			[]p{{Pointer: "/steps/0/set/f" + strings.Repeat("/abcdefg", 126), Rule: "invalid"}}},
		{"unknown members with long names", head + `{"key":"a","type":"end"` + members(strings.Repeat("x", 2000), 400) + `}]}`, 64,
			[]p{{Pointer: "/steps/0", Rule: "invalid"}}},
		{"unknown members", head + `{"key":"a","type":"end"` + members("x", 50_000) + `}]}`, 128,
			[]p{{Pointer: "/steps/0/x0", Rule: "invalid"}, {Pointer: "/steps/0/x1", Rule: "invalid"}, {Pointer: "/steps/0/x10", Rule: "invalid"}}},
		{"unknown members of when", `{"trigger":{"when":{"field":{"path":"/a","op":"eq","value":1` + members("x", 50_000) + `}}}}`, 128,
			[]p{{Pointer: "/format", Rule: "required"}, {Pointer: "/start", Rule: "required"}, {Pointer: "/steps", Rule: "required"},
				{Pointer: "/trigger/entity", Rule: "required"}, {Pointer: "/trigger/on", Rule: "required"}, {Pointer: "/trigger/when/field/x0", Rule: "invalid"}}},
		{"malformed steps", head + list("{}", 300_000) + `]}`, 256,
			[]p{{Pointer: "/steps", Rule: "invalid"}, {Pointer: "/steps/0/key", Rule: "required"}, {Pointer: "/steps/0/type", Rule: "required"}}},
		{"malformed cases", cases + list("{}", 300_000) + `]},{"key":"z","type":"end"}]}`, 256,
			[]p{{Pointer: "/steps/0/cases", Rule: "invalid"}, {Pointer: "/steps/0/cases/0/field", Rule: "required"}, {Pointer: "/steps/0/cases/0/next", Rule: "required"}}},
		{"malformed actions", head + `{"key":"a","type":"agent","agent":{"key":"k","version":1},"on_rejected":"z","on_timeout":"z","on_error":"z","apply":{"actions":[` + list("{}", 300_000) + `]}` + tail, 256,
			[]p{{Pointer: "/steps/0/apply/actions", Rule: "invalid"}, {Pointer: "/steps/0/apply/actions/0", Rule: "invalid"}, {Pointer: "/steps/0/apply/actions/1", Rule: "invalid"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var first []condition.Problem
			for i := range 3 {
				var before, after runtime.MemStats
				runtime.ReadMemStats(&before)
				_, got, err := Check([]byte(tc.body))
				runtime.ReadMemStats(&after)
				if err != nil {
					t.Fatal(err)
				}
				if mb := (after.TotalAlloc - before.TotalAlloc) >> 20; mb > tc.megabytes {
					t.Errorf("a body of %d KB took %d MB, want at most %d", len(tc.body)>>10, mb, tc.megabytes)
				}
				if len(got) > maxProblems {
					t.Errorf("%d problems, want at most %d", len(got), maxProblems)
				}
				longest := 0
				for _, p := range got {
					longest = max(longest, len(p.Pointer))
				}
				if longest > maxPointer {
					t.Errorf("a pointer has %d bytes, want at most %d", longest, maxPointer)
				}
				if t.Failed() {
					return // the pointers may be too long to print
				}
				if i == 0 {
					first = got
					if len(got) < len(tc.want) || !slices.Equal(got[:len(tc.want)], tc.want) {
						t.Errorf("problems start with %v, want %v", got[:min(len(got), len(tc.want))], tc.want)
					}
				} else if !slices.Equal(first, got) {
					t.Fatal("a repeat gave another list")
				}
			}
		})
	}
}
