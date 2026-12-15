package authz_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// SP-A1 (ADR-012-A1, TICK-1418 criterion 4): the classifier's false-positive
// rate, an equivalent rewrite called widening, over the documents of
// testdata and the onboarding defaults. Each pair says what it truly is; the
// test fails on any wrong answer that would let a widening through (a
// widening called narrowing) and on any equivalent or narrowing pair called
// widening, so a rise in the rate is a failing test, not a silent drift.
// `go test ./internal/authz -run TestSPA1 -v` prints the table.

type spa1Pair struct {
	name     string
	old, new string // publish bodies
	truth    authz.ChangeKind
	rewrite  bool // an equivalent rewrite (truth narrowing, no access change)
}

func spa1Body(t *testing.T, rules any) string {
	t.Helper()
	b, err := json.Marshal(map[string]any{"rules": rules, "masks": []any{}})
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// stripLegacyIDs removes legacy_id, which only the explainer shows and a
// format-2 body may not carry.
func stripLegacyIDs(t *testing.T, raw []byte) any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	for _, p := range d["policies"].([]any) {
		delete(p.(map[string]any), "legacy_id")
	}
	return d
}

func spa1Pairs(t *testing.T) []spa1Pair {
	t.Helper()
	var out []spa1Pair
	dir := filepath.Join("testdata", "format1")
	inputs, err := filepath.Glob(filepath.Join(dir, "*.golden.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, gold := range inputs {
		in := strings.TrimSuffix(gold, ".golden.json") + ".json"
		f1, err := os.ReadFile(in)
		if err != nil {
			continue // a golden with no format-1 input (read_branches)
		}
		g2, err := os.ReadFile(gold)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(in)
		var rules []any
		if err := json.Unmarshal(f1, &rules); err != nil {
			t.Fatal(err)
		}
		b1, b2 := spa1Body(t, json.RawMessage(f1)), spa1Body(t, stripLegacyIDs(t, g2))
		out = append(out,
			spa1Pair{"format1 → its format-2 conversion: " + name, b1, b2, authz.ChangeNarrowing, true},
			spa1Pair{"format-2 conversion → format1: " + name, b2, b1, authz.ChangeNarrowing, true})
		if len(rules) > 1 {
			rev := slices.Clone(rules)
			slices.Reverse(rev)
			out = append(out, spa1Pair{"format1 rules reversed: " + name, b1, spa1Body(t, rev), authz.ChangeNarrowing, true})
		}
	}

	// The format-2 fixtures, consecutive. They are unrelated documents, so
	// the truth is judged per pair below.
	var valid []struct {
		Name string          `json:"name"`
		Doc  json.RawMessage `json:"doc"`
	}
	raw, err := os.ReadFile(filepath.Join("testdata", "format2_valid.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &valid); err != nil {
		t.Fatal(err)
	}
	// The truth of valid[i] → valid[i+1], judged by hand. "empty" grants
	// nothing, so anything after it widens. "sixteen children" grants read on
	// shared alone, which "every kind" grants already (narrowing), and
	// "longest name" is the same grant under another name (a rewrite). The
	// rest name other grants, so each widens.
	truth := map[string]authz.ChangeKind{"sixteen children": authz.ChangeNarrowing, "longest name": authz.ChangeNarrowing}
	for i := 0; i+1 < len(valid); i++ {
		want, ok := truth[valid[i+1].Name]
		if !ok {
			want = authz.ChangeWidening
		}
		out = append(out, spa1Pair{"format2_valid: " + valid[i].Name + " → " + valid[i+1].Name,
			spa1Body(t, valid[i].Doc), spa1Body(t, valid[i+1].Doc), want, valid[i+1].Name == "longest name"})
	}
	for i := 1; i < len(valid); i++ {
		out = append(out, spa1Pair{"format2_valid: " + valid[i].Name + " → empty",
			spa1Body(t, valid[i].Doc), spa1Body(t, valid[0].Doc), authz.ChangeNarrowing, false})
	}

	// The onboarding default and the steps that change it.
	admins := uuid.MustParse("11111111-1111-4111-8111-111111111111")
	desk := []uuid.UUID{uuid.MustParse("22222222-2222-4222-8222-222222222222")}
	def := onboard.DefaultIncidentRules(admins, desk)
	conv := authz.ConvertFormat1(def)
	for i := range conv.Policies {
		conv.Policies[i].LegacyID = ""
	}
	enc, err := authz.Encode(conv)
	if err != nil {
		t.Fatal(err)
	}
	unlimited := slices.Clone(def)
	for i := range unlimited {
		if unlimited[i].ID == onboard.RuleRequesterNew {
			unlimited[i].Fields = nil
		}
	}
	states := []string{"new", "in_progress", "resolved", "closed"} // no cancelled
	old, err := os.ReadFile(filepath.Join(dir, "onboard_default_incident.json"))
	if err != nil {
		t.Fatal(err)
	}
	out = append(out,
		spa1Pair{"onboarding default: format1 → format2", spa1Body(t, def), spa1Body(t, json.RawMessage(enc)), authz.ChangeNarrowing, true},
		spa1Pair{"onboarding default: format2 → format1", spa1Body(t, json.RawMessage(enc)), spa1Body(t, def), authz.ChangeNarrowing, true},
		spa1Pair{"onboarding default: unchanged", spa1Body(t, def), spa1Body(t, def), authz.ChangeNarrowing, true},
		spa1Pair{"onboarding: LimitRequesterFields", spa1Body(t, unlimited), spa1Body(t, def), authz.ChangeNarrowing, false},
		spa1Pair{"onboarding: undo LimitRequesterFields", spa1Body(t, def), spa1Body(t, unlimited), authz.ChangeWidening, false},
		spa1Pair{"onboarding: WithoutUnreachableTransitions", spa1Body(t, def), spa1Body(t, onboard.WithoutUnreachableTransitions(def, states)), authz.ChangeNarrowing, false},
		spa1Pair{"onboarding: WithoutUnknownFields", spa1Body(t, def), spa1Body(t, onboard.WithoutUnknownFields(def, []string{"description"})), authz.ChangeNarrowing, false},
		spa1Pair{"onboarding: no service desk group", spa1Body(t, def), spa1Body(t, onboard.DefaultIncidentRules(admins, nil)), authz.ChangeNarrowing, false},
		spa1Pair{"onboarding: S10 fixture → today's default (adds fields-limited write, transitions)", spa1Body(t, json.RawMessage(old)), spa1Body(t, def), authz.ChangeWidening, false},
	)
	return out
}

func TestSPA1ClassifierFalsePositives(t *testing.T) {
	var rewrites, rewriteFP, narrow, narrowFP int
	for _, p := range spa1Pairs(t) {
		// A stored fixture the publish check refuses today (pipeline_shapes
		// has a rule with an empty who) can never be the new side of a
		// publish; it is skipped, and counted in the log.
		o, ps := authz.Prepare([]byte(p.old), authz.DefaultMaxDocumentBytes)
		n, ps2 := authz.Prepare([]byte(p.new), authz.DefaultMaxDocumentBytes)
		if len(ps) > 0 || len(ps2) > 0 {
			t.Logf("skipped     %s: does not prepare: %v %v", p.name, ps, ps2)
			continue
		}
		got := authz.ClassifyChange(o, n)
		t.Logf("%-10s truth %-10s %s %v", got.Kind, p.truth, p.name, got.Reasons)
		switch {
		case p.truth == authz.ChangeWidening && got.Kind != authz.ChangeWidening:
			t.Errorf("%s: a widening classified %s", p.name, got.Kind)
		case p.truth == authz.ChangeNarrowing:
			narrow++
			if p.rewrite {
				rewrites++
			}
			if got.Kind == authz.ChangeWidening {
				narrowFP++
				if p.rewrite {
					rewriteFP++
				}
				t.Errorf("%s: false positive (widening): %+v", p.name, got.Reasons)
			}
		}
	}
	t.Logf("SP-A1: equivalent rewrites called widening %d/%d; narrowing pairs called widening %d/%d", rewriteFP, rewrites, narrowFP, narrow)
}
