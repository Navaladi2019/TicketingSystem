package theme

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"
)

type corpusItem struct {
	Value  string `json:"value"`
	Token  string `json:"token"`
	Accept bool   `json:"accept"`
}

func loadCorpus(t *testing.T) []corpusItem {
	t.Helper()
	raw, err := os.ReadFile("../../../tokens/test/theme-corpus.json")
	if err != nil {
		t.Fatal(err)
	}
	var items []corpusItem
	if err := json.Unmarshal(raw, &items); err != nil {
		t.Fatal(err)
	}
	if len(items) < 100 {
		t.Fatalf("corpus has %d items, expected the full S3 corpus", len(items))
	}
	return items
}

// Spike S3: the grammar against the fixed corpus. Pass: 0 injection items accepted.
func TestSpikeS3Corpus(t *testing.T) {
	var accepted, rejected int
	for _, it := range loadCorpus(t) {
		_, ierr := CheckValue(it.Token, it.Value)
		if it.Accept != (ierr == nil) {
			t.Errorf("token %q value %q: accept=%v, want %v (%v)", it.Token, it.Value, ierr == nil, it.Accept, ierr)
		}
		if ierr == nil {
			accepted++
		} else {
			rejected++
		}
	}
	t.Logf("S3: %d accepted (all expected), %d rejected", accepted, rejected)
}

// The same corpus through the body parser: no bad item survives Parse, in either mode.
func TestParseRefusesCorpus(t *testing.T) {
	for _, it := range loadCorpus(t) {
		for _, mode := range []string{ModeLight, ModeDark} {
			body, _ := json.Marshal(map[string]map[string]string{mode: {it.Token: it.Value}})
			th, ierr := Parse(body)
			if it.Accept != (ierr == nil) {
				t.Errorf("%s %q=%q: parse accept=%v, want %v", mode, it.Token, it.Value, ierr == nil, it.Accept)
			}
			if ierr != nil && (ierr.Mode != mode || ierr.Token != it.Token) {
				t.Errorf("%s %q: error names mode %q token %q", mode, it.Token, ierr.Mode, ierr.Token)
			}
			if ierr != nil && strings.Contains(ierr.Error(), it.Value) && len(it.Value) >= 8 {
				t.Errorf("error echoes the value %q", it.Value)
			}
			_ = th
		}
	}
}

func TestParseShapes(t *testing.T) {
	cases := []struct {
		name, body, token, reason string
		ok                        bool
	}{
		{"empty object", `{}`, "", "", true},
		{"light only", `{"light":{"color-accent":"#ABC"}}`, "", "", true},
		{"unknown member", `{"light":{},"theme":{}}`, "", ReasonUnknownMember, false},
		{"not an object", `[]`, "", ReasonType, false},
		{"null", `null`, "", ReasonType, false},
		{"mode not object", `{"light":"x"}`, "", ReasonType, false},
		{"value not string", `{"light":{"color-accent":1}}`, "color-accent", ReasonType, false},
		{"value null", `{"light":{"color-accent":null}}`, "color-accent", ReasonType, false},
		{"unknown token", `{"dark":{"color-danger":"#fff"}}`, "color-danger", ReasonUnknownToken, false},
		{"duplicate member", `{"light":{"color-accent":"#fff","color-accent":"#000"}}`, "", ReasonType, false},
		{"invalid utf-8", "{\"light\":{\"color-accent\":\"#f\xfff\"}}", "", ReasonType, false},
	}
	for _, c := range cases {
		_, ierr := Parse([]byte(c.body))
		if (ierr == nil) != c.ok {
			t.Errorf("%s: err=%v, want ok=%v", c.name, ierr, c.ok)
			continue
		}
		if ierr != nil && (ierr.Reason != c.reason || ierr.Token != c.token) {
			t.Errorf("%s: got token %q reason %q, want %q %q", c.name, ierr.Token, ierr.Reason, c.token, c.reason)
		}
	}
}

func TestParseNormalises(t *testing.T) {
	th, ierr := Parse([]byte(`{"light":{"color-accent":"#ABCDEF"},"dark":{}}`))
	if ierr != nil {
		t.Fatal(ierr)
	}
	if th.Light["color-accent"] != "#abcdef" || th.Dark != nil {
		t.Fatalf("got %+v", th)
	}
	b, _ := th.Canonical()
	if string(b) != `{"light":{"color-accent":"#abcdef"}}` {
		t.Fatalf("canonical %s", b)
	}
	b, _ = Theme{}.Canonical()
	if string(b) != `{"light":{}}` {
		t.Fatalf("unset canonical %s", b)
	}
}

func TestDefaultsPassContrast(t *testing.T) {
	if f := Contrast(Theme{}); len(f) != 0 {
		t.Fatalf("the defaults fail: %v", f)
	}
}

func TestContrastFailures(t *testing.T) {
	cases := []struct {
		name  string
		th    Theme
		mode  string
		pair  string
		ratio float64
	}{
		{"on-accent on white accent", Theme{Light: map[string]string{"color-accent": "#ffffff"}}, ModeLight, "on-accent/accent", 1},
		{"text-ish on surface", Theme{Light: map[string]string{"color-text": "#cccccc"}}, ModeLight, "text/surface", 1.61},
		{"dark accent-text too dark", Theme{Light: map[string]string{}, Dark: map[string]string{"color-accent-text": "#222222"}}, ModeDark, "accent-text/surface", 0},
		{"focus too faint", Theme{Light: map[string]string{"color-focus": "#eeeeee"}}, ModeLight, "focus/surface", 0},
	}
	for _, c := range cases {
		fs := Contrast(c.th)
		var hit *Failure
		for i := range fs {
			if fs[i].Mode == c.mode && fs[i].Pair == c.pair {
				hit = &fs[i]
			}
		}
		if hit == nil {
			t.Errorf("%s: no failure for %s %s in %v", c.name, c.mode, c.pair, fs)
			continue
		}
		if c.ratio != 0 && hit.Ratio != c.ratio {
			t.Errorf("%s: ratio %v, want %v", c.name, hit.Ratio, c.ratio)
		}
	}
}

// ADR-007-E2: button text must stay readable while the button is hovered.
func TestContrastHoverPair(t *testing.T) {
	light := map[string]string{"color-accent": "#ffd400", "color-on-accent": "#000000"}
	fs := Contrast(Theme{Light: light})
	want := Failure{ModeLight, "on-accent/accent-hover", 2.38, 4.5}
	if len(fs) != 1 || fs[0] != want {
		t.Fatalf("failures %v, want only %v", fs, want)
	}
	light["color-accent-hover"] = "#e6bf00"
	if fs := Contrast(Theme{Light: light}); len(fs) != 0 {
		t.Fatalf("with a readable hover colour: %v", fs)
	}
}

func TestLightNeverFillsDark(t *testing.T) {
	// A light-only theme that is fine in light cannot fail dark, and dark values stay the defaults.
	th := Theme{Light: map[string]string{"color-bg": "#ffffff", "color-text": "#000000"}}
	if f := Contrast(th); len(f) != 0 {
		t.Fatal(f)
	}
	if Resolve(ModeDark, th.Dark)["color-bg"] != defaultsDark["color-bg"] {
		t.Fatal("dark is not the defaults")
	}
}

func TestShortHexRatio(t *testing.T) {
	a, ok1 := Ratio("#fff", "#ffffff")
	b, ok2 := Ratio("#000", "#ffffff")
	if !ok1 || !ok2 || a != 1 || b != 21 {
		t.Fatalf("%v %v", a, b)
	}
	if _, ok := Ratio("red", "#fff"); ok {
		t.Fatal("non-hex accepted")
	}
}

// TestPairsMatchTokens keeps Pairs equal to tokens/src/contrast.ts.
func TestPairsMatchTokens(t *testing.T) {
	src, err := os.ReadFile("../../../tokens/src/contrast.ts")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(aa|ui)\("([a-z0-9-]+)", "([a-z0-9-]+)"\),`)
	m := re.FindAllStringSubmatch(string(src), -1)
	if len(m) != len(Pairs()) {
		t.Fatalf("ts has %d pairs, go has %d", len(m), len(Pairs()))
	}
	for i, p := range Pairs() {
		req := 4.5
		if m[i][1] == "ui" {
			req = 3
		}
		if m[i][2] != p.FG || m[i][3] != p.BG || req != p.Required {
			t.Errorf("pair %d: ts %v, go %+v", i, m[i][1:], p)
		}
	}
}

func TestAllowListAndFonts(t *testing.T) {
	if got := len(AllowList()); got != 14 {
		t.Fatalf("allow-list has %d tokens, want 14", got)
	}
}

func TestFailureStringAndParseStored(t *testing.T) {
	if got := (Failure{ModeDark, "text/bg", 1.5, 4.5}).String(); got != "dark text/bg 1.50 (needs 4.5)" {
		t.Errorf("String = %q", got)
	}
	th, err := ParseStored([]byte(`{"dark":{"color-accent":"#fff"}}`))
	if err != nil || th.Light == nil || th.Dark["color-accent"] != "#fff" {
		t.Errorf("ParseStored = %+v, %v", th, err)
	}
	if _, err := ParseStored([]byte(`[`)); err == nil {
		t.Error("a bad body parsed")
	}
}

// Scenario 4: every pair fails, in both modes, when its two colours are equal.
func TestEveryPairFailsInBothModes(t *testing.T) {
	for _, p := range Pairs() {
		for _, mode := range []string{ModeLight, ModeDark} {
			vals := map[string]string{"color-" + p.FG: "#808080", "color-" + p.BG: "#808080"}
			th := Theme{Light: map[string]string{}}
			if mode == ModeLight {
				th.Light = vals
			} else {
				th.Dark = vals
			}
			var hit *Failure
			fs := Contrast(th)
			for i := range fs {
				if fs[i].Mode == mode && fs[i].Pair == p.Name() {
					hit = &fs[i]
				}
			}
			if hit == nil || hit.Ratio != 1 || hit.Required != p.Required {
				t.Errorf("%s %s: failure %+v in %v", mode, p.Name(), hit, fs)
			}
		}
	}
	if len(Pairs()) != 15 {
		t.Errorf("%d pairs, want 15", len(Pairs()))
	}
}
