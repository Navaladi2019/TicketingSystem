package secrets

import (
	"encoding/json"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/patchwalk"
)

// The two tests below compare Check with the scans it no longer makes, timed on
// the same machine just before. A fixed limit in seconds would depend on the
// machine and on the race detector, which slows Check tenfold.

// fastest is the shortest of three runs of check, so that one pause of a busy
// machine doesn't count.
func fastest(t *testing.T, check func() error) time.Duration {
	t.Helper()
	best := time.Duration(1<<63 - 1)
	for range 3 {
		start := time.Now()
		if err := check(); err != nil {
			t.Fatal(err)
		}
		best = min(best, time.Since(start))
	}
	return best
}

// longNames are 54 names of 128 bytes, the names above every value below.
func longNames() []string {
	names := make([]string, 54)
	for i := range names {
		names[i] = strings.Repeat("n", 128)
	}
	return names
}

// below is leaves below longNames.
func below(leaves string) string {
	names := longNames()
	return `{"` + strings.Join(names, `":{"`) + `":` + leaves + strings.Repeat("}", len(names))
}

// Attack (TICK-1645 security review): a tenant admin publishes an action
// document of a few KB whose one edit value has long member names, 54 deep,
// around many small values. Check scanned the whole pointer again for each of
// them, so one request kept a core busy for as long as the sender liked, and
// slowed every other tenant on the replica. Both documents are within the
// limits of entityactions.Parse.
func TestCheckCostDoesNotGrowWithPointerLengthTimesValues(t *testing.T) {
	const values = 500
	members := make([]string, values)
	for i := range members {
		members[i] = `"@` + strconv.Itoa(i) + `":1`
	}
	for name, leaves := range map[string]string{
		"list items":             `[1` + strings.Repeat(",1", values-1) + `]`,
		"member names with an @": `{` + strings.Join(members, ",") + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			// Whole pointers of 1 in 5 values: all of Check takes less.
			segs := append(longNames(), "@1")
			start := time.Now()
			for range values / 5 {
				if userinfoURL.MatchString(string(patchwalk.FromSegments(segs))) || userinfoURL.MatchString("/"+strings.Join(segs, "/")) {
					t.Fatal("the names hold a URL")
				}
			}
			limit := time.Since(start)

			diff := []byte(`[{"op":"add","path":"/actions/a/edits/0/set/value","value":` + below(leaves) + `}]`)
			took := fastest(t, func() error { return Check(diff, nil, DomainConfig) })
			t.Logf("%d bytes in %v, limit %v", len(diff), took, limit)
			if took > limit {
				t.Errorf("Check of %d values took %v, longer than scanning %d whole pointers: %v", values, took, values/5, limit)
			}
		})
	}
}

// Attack (security review of PR #1571): the same document, published a second
// time with every small value changed. jsondiff writes one op per value, each
// with all the long names in its path, so 8 KB becomes a diff of 3.5 MB, and
// Check scanned every name of every op path again.
func TestCheckCostOfAnUpdateBelowLongNames(t *testing.T) {
	const values = 500
	doc := func(leaf string) json.RawMessage {
		return json.RawMessage(`{"actions":{"a":{"edits":[{"set":{"value":` + below(`[`+leaf+strings.Repeat(","+leaf, values-1)+`]`) + `}}]}}}`)
	}
	diff, err := jsondiff.Diff(doc("1"), doc("2"))
	if err != nil {
		t.Fatal(err)
	}
	// The names of 1 in 3 paths: all of Check takes less.
	names := longNames()
	start := time.Now()
	for range values / 3 {
		for _, n := range names {
			if _, bad := scan(n, true); bad {
				t.Fatal("the names hold a secret")
			}
		}
	}
	limit := time.Since(start)

	took := fastest(t, func() error { return Check(diff, nil, DomainConfig) })
	t.Logf("a %d-byte document gives a %d-byte diff, checked in %v, limit %v", len(doc("2")), len(diff), took, limit)
	if took > limit {
		t.Errorf("Check of %d paths took %v, longer than scanning the names of %d: %v", values, took, values/3, limit)
	}
}

// The same without a clock. Names scanned again count against maxRescanText,
// and one scan of these uses a quarter of it, so Check passes 100 ops below
// them only if it scans the names they share once.
func TestCheckScansSharedNamesOnce(t *testing.T) {
	scheme := strings.Repeat("n", maxRescanText/4) + ":"
	ops := func(shared string) []byte {
		var list []string
		for i := range 100 {
			list = append(list, `{"op":"remove","path":"/`+scheme+`/`+strings.ReplaceAll(shared, "#", strconv.Itoa(i))+`/x"}`)
		}
		return []byte("[" + strings.Join(list, ",") + "]")
	}
	if err := Check(ops("u@"), nil, DomainConfig); err != nil {
		t.Errorf("Check of names that all paths share = %.200v, want nil", err)
	}
	// Names that differ are scanned each time, or the test above proves nothing.
	if err := Check(ops("u#@"), nil, DomainConfig); !errors.Is(err, jsondiff.ErrTooLarge) {
		t.Errorf("Check of names that differ = %.200v, want ErrTooLarge", err)
	}
}
