package secrets_test

import (
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/secrets"
)

// Attack (TICK-1645 security review): a tenant admin publishes an action
// document of a few KB whose one edit value has long member names, 54 deep,
// around many small values. Check scans the whole pointer again for each of
// them, so one request keeps a core busy for as long as the sender likes, and
// slows every other tenant on the replica. Both documents are within the
// limits of entityactions.Parse.
func TestCheckCostDoesNotGrowWithPointerLengthTimesValues(t *testing.T) {
	const depth, values, budget = 54, 500, 2 * time.Second
	members := make([]string, values)
	for i := range members {
		members[i] = `"@` + strconv.Itoa(i) + `":1`
	}
	for name, leaves := range map[string]string{
		"list items":             `[1` + strings.Repeat(",1", values-1) + `]`,
		"member names with an @": `{` + strings.Join(members, ",") + `}`,
	} {
		t.Run(name, func(t *testing.T) {
			value := strings.Repeat(`{"`+strings.Repeat("n", 128)+`":`, depth) + leaves + strings.Repeat("}", depth)
			diff := []byte(`[{"op":"add","path":"/actions/a/edits/0/set/value","value":` + value + `}]`)
			start := time.Now()
			if err := secrets.Check(diff, nil, secrets.DomainConfig); err != nil {
				t.Fatal(err)
			}
			if took := time.Since(start); took > budget {
				t.Errorf("Check of a %d-byte diff took %v, want at most %v", len(diff), took, budget)
			}
		})
	}
}

// Attack (security review of PR #1571): the same document, published a second
// time with every small value changed. jsondiff writes one op per value, each
// with all the long names in its path, so 11 KB becomes a diff of 3.5 MB, and
// Check scans every name of every op path again.
func TestCheckCostOfAnUpdateBelowLongNames(t *testing.T) {
	const depth, values, budget = 54, 500, 2 * time.Second
	doc := func(leaf string) json.RawMessage {
		value := strings.Repeat(`{"`+strings.Repeat("n", 128)+`":`, depth) +
			`[` + leaf + strings.Repeat(","+leaf, values-1) + `]` + strings.Repeat("}", depth)
		return json.RawMessage(`{"actions":{"a":{"edits":[{"set":{"value":` + value + `}}]}}}`)
	}
	start := time.Now()
	diff, err := jsondiff.Diff(doc("1"), doc("2"))
	if err != nil {
		t.Fatal(err)
	}
	// Refusing the diff is as good as accepting it: only the cost matters.
	err = secrets.Check(diff, nil, secrets.DomainConfig)
	took := time.Since(start)
	t.Logf("a %d-byte document gives a %d-byte diff, checked in %v: %v", len(doc("2")), len(diff), took, err)
	if took > budget {
		t.Errorf("diff and Check of an update took %v, want at most %v", took, budget)
	}
}
