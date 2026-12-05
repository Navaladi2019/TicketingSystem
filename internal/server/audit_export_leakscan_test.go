package server_test

import (
	"encoding/json"
	"strings"
	"testing"
)

// diffLeaks returns the export lines whose entry diff holds needle. It looks
// only at the diff field: a bare substring search of the whole file also hits
// random hex (hashes, salts, ids) and timestamps, so a 5-digit needle such as
// a cost fails a clean export now and then (TICK-1285).
func diffLeaks(body, needle string) []string {
	var out []string
	for _, l := range strings.Split(strings.TrimSuffix(body, "\n"), "\n") {
		var e struct {
			Kind string  `json:"kind"`
			Diff *string `json:"diff"`
		}
		if json.Unmarshal([]byte(l), &e) != nil || e.Kind != "entry" || e.Diff == nil {
			continue
		}
		if strings.Contains(*e.Diff, needle) {
			out = append(out, l)
		}
	}
	return out
}

func TestDiffLeaksIgnoresHashesAndFindsDiffs(t *testing.T) {
	clean := `{"kind":"entry","entry_hash":"a48613f0","diff_salt":"148613","ts":"2026-12-05T11:01:57.48613Z","diff":"{\"redacted\":\"mask\"}"}` + "\n"
	if got := diffLeaks(clean, "48613"); len(got) != 0 {
		t.Errorf("a needle inside a hash, salt or timestamp is no leak: %v", got)
	}
	leak := clean + `{"kind":"entry","entry_hash":"ab","diff":"{\"cost\": 48613}"}` + "\n"
	if got := diffLeaks(leak, "48613"); len(got) != 1 {
		t.Errorf("a diff holding the needle must be reported once, got %v", got)
	}
}
