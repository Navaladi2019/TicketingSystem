package theme

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// Pair is one foreground/background contrast requirement of ADR-007-A2
// § Theme, after ADR-007-E1 (`border` is decorative and has no pair). It is
// the same list as tokens/src/contrast.ts; TestPairsMatchTokens keeps them
// equal.
type Pair struct {
	FG, BG   string // token names without the color- prefix
	Required float64
}

const (
	aa = 4.5
	ui = 3.0
)

// Pairs returns every contrast pair, in report order.
func Pairs() []Pair {
	return []Pair{
		{"on-accent", "accent", aa},
		{"on-accent", "accent-hover", aa},
		{"accent-text", "surface", aa},
		{"accent-text", "bg", aa},
		{"accent-text", "accent-subtle", aa},
		{"text", "surface", aa},
		{"text", "bg", aa},
		{"text", "accent-subtle", aa},
		{"text-2", "surface", aa},
		{"text-2", "bg", aa},
		{"danger", "surface", aa},
		{"focus", "surface", ui},
		{"focus", "bg", ui},
		{"border-strong", "surface", ui},
		{"border-strong", "bg", ui},
	}
}

// Name is the pair as the API names it: "text/surface".
func (p Pair) Name() string { return p.FG + "/" + p.BG }

// Failure is a pair below its required ratio in one mode.
type Failure struct {
	Mode     string
	Pair     string
	Ratio    float64 // rounded to two decimals
	Required float64
}

func (f Failure) String() string {
	return fmt.Sprintf("%s %s %.2f (needs %.1f)", f.Mode, f.Pair, f.Ratio, f.Required)
}

func channel(hex string, at int) float64 {
	v, _ := strconv.ParseUint(hex[at:at+2], 16, 8) // the caller checked the digits
	c := float64(v) / 255
	if c <= 0.03928 {
		return c / 12.92
	}
	return math.Pow((c+0.055)/1.055, 2.4)
}

func luminance(colour string) (float64, bool) {
	hex := strings.ToLower(strings.TrimPrefix(colour, "#"))
	if len(hex) == 3 {
		hex = string([]byte{hex[0], hex[0], hex[1], hex[1], hex[2], hex[2]})
	}
	if len(hex) != 6 || !colourRE.MatchString("#"+hex) {
		return 0, false
	}
	return 0.2126*channel(hex, 0) + 0.7152*channel(hex, 2) + 0.0722*channel(hex, 4), true
}

// Ratio is the WCAG 2.x contrast ratio of two hex colours, rounded to two
// decimals as tokens/src/contrast.ts does. ok is false for a value that is not
// #rgb or #rrggbb.
func Ratio(a, b string) (ratio float64, ok bool) {
	la, ok1 := luminance(a)
	lb, ok2 := luminance(b)
	if !ok1 || !ok2 {
		return 0, false
	}
	if la < lb {
		la, lb = lb, la
	}
	return math.Round(((la+0.05)/(lb+0.05))*100) / 100, true
}

// Resolve is the final values of one mode: the tenant's over the defaults.
func Resolve(mode string, tenant map[string]string) map[string]string {
	base := defaultsLight
	if mode == ModeDark {
		base = defaultsDark
	}
	out := make(map[string]string, len(base))
	for k, v := range base {
		out[k] = v
	}
	for k, v := range tenant {
		out[k] = v
	}
	return out
}

// Contrast checks every pair of both modes of t over the final values and
// returns the failures, light first, in Pairs order. A pair whose colour is
// missing or not a hex colour is a failure with ratio 0, never a pass.
func Contrast(t Theme) []Failure {
	var out []Failure
	for _, mode := range []string{ModeLight, ModeDark} {
		tenant := t.Light
		if mode == ModeDark {
			tenant = t.Dark
		}
		vals := Resolve(mode, tenant)
		for _, p := range Pairs() {
			r, ok := Ratio(vals["color-"+p.FG], vals["color-"+p.BG])
			if !ok || r < p.Required {
				out = append(out, Failure{mode, p.Name(), r, p.Required})
			}
		}
	}
	return out
}
