// Package theme is the tenant brand theme of ADR-007-A2 § Theme: the
// allow-list, the value grammar (the only control against CSS injection in the
// hosted portal, AR-TICK-1397-01) and the contrast check over the final values
// (tenant values over the @nava/tokens defaults, per mode).
//
// It is pure: no database, no HTTP. The store is tenantsettings.Store; the
// route is internal/server; cmd/nava-themecheck re-runs Contrast over stored
// themes when the defaults change (TA-C6).
package theme

//go:generate go run ./gen ../../../tokens/defaults.json defaults_gen.go

import (
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/strictjson"
)

// Modes in the order they are checked and reported.
const (
	ModeLight = "light"
	ModeDark  = "dark"
)

// Reasons of an InvalidError.
const (
	ReasonUnknownToken  = "unknown_token"
	ReasonUnknownMember = "unknown_member"
	ReasonType          = "type"
	ReasonNonASCII      = "non_ascii"
	ReasonForbidden     = "forbidden_character"
	ReasonGrammar       = "grammar"
	ReasonRange         = "range"
	ReasonFont          = "unknown_font"
)

// colourTokens, radiusTokens and fontTokens are the allow-list (brand layer).
// Status colours, spacing, font sizes and motion cannot be set.
func colourTokens() []string {
	return []string{
		"color-accent", "color-accent-hover", "color-accent-subtle", "color-accent-text", "color-on-accent",
		"color-focus", "color-bg", "color-surface", "color-text", "color-border",
	}
}

func radiusTokens() []string { return []string{"radius-sm", "radius-md", "radius-lg"} }

func fontTokens() []string { return []string{"font-family-sans"} }

// Fonts returns the entry names a tenant may pick for font-family-sans. Each is
// a self-hosted or system stack the portal maps by name; a tenant never sends a
// stack.
func Fonts() []string { return []string{"inter", "system-sans", "system-serif", "system-mono"} }

// AllowList returns the settable token names, sorted.
func AllowList() []string {
	out := append(append(colourTokens(), radiusTokens()...), fontTokens()...)
	sort.Strings(out)
	return out
}

func kind(token string) string {
	for _, t := range colourTokens() {
		if t == token {
			return "colour"
		}
	}
	for _, t := range radiusTokens() {
		if t == token {
			return "radius"
		}
	}
	if token == "font-family-sans" {
		return "font"
	}
	return ""
}

// Theme is a tenant's stored brand theme. Dark is nil when the tenant set no
// dark values: dark mode then stays on the defaults, and light values never
// fill dark.
type Theme struct {
	Light map[string]string `json:"light"`
	Dark  map[string]string `json:"dark,omitempty"`
}

// InvalidError is a refusal of the allow-list or the grammar. It names the
// token and the reason, never the value.
type InvalidError struct {
	Mode   string // "light", "dark" or "" for the body itself
	Token  string
	Reason string
}

func (e *InvalidError) Error() string {
	return fmt.Sprintf("theme: invalid %s %q: %s", e.Mode, e.Token, e.Reason)
}

// forbidden are the characters the grammar never admits. There is no "(" at
// all, so url(, var(, env(, attr(, image-set( and expression( are impossible.
const forbidden = "(" + `\` + ";{}@"

var (
	colourRE = regexp.MustCompile(`^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$`)
	radiusRE = regexp.MustCompile(`^([0-9]{1,2}(?:\.[0-9]{1,3})?)(px|rem)$`)
)

// CheckValue applies the grammar to one token's value and returns the value to
// store (colours are lower-cased). A refusal is an *InvalidError without the
// mode.
func CheckValue(token, value string) (string, *InvalidError) {
	k := kind(token)
	if k == "" {
		return "", &InvalidError{Token: token, Reason: ReasonUnknownToken}
	}
	for i := 0; i < len(value); i++ {
		if c := value[i]; c < 0x20 || c > 0x7e {
			return "", &InvalidError{Token: token, Reason: ReasonNonASCII}
		}
	}
	if strings.ContainsAny(value, forbidden) || strings.Contains(value, "/*") {
		return "", &InvalidError{Token: token, Reason: ReasonForbidden}
	}
	switch k {
	case "colour":
		if !colourRE.MatchString(value) {
			return "", &InvalidError{Token: token, Reason: ReasonGrammar}
		}
		return strings.ToLower(value), nil
	case "radius":
		m := radiusRE.FindStringSubmatch(value)
		if m == nil {
			return "", &InvalidError{Token: token, Reason: ReasonGrammar}
		}
		n, err := strconv.ParseFloat(m[1], 64)
		limit := 32.0
		if m[2] == "rem" {
			limit = 2
		}
		if err != nil || math.IsNaN(n) || n > limit {
			return "", &InvalidError{Token: token, Reason: ReasonRange}
		}
		return value, nil
	}
	for _, f := range Fonts() {
		if f == value {
			return value, nil
		}
	}
	return "", &InvalidError{Token: token, Reason: ReasonFont}
}

// Parse reads a PUT body: {"light": {...}, "dark": {...}}, both optional. A
// member other than light and dark, or a mode that is not an object of string
// values, is refused. Tokens are checked in sorted order so the first refusal
// is deterministic. An empty dark is the same as none.
func Parse(raw []byte) (Theme, *InvalidError) {
	var top map[string]json.RawMessage
	if err := strictjson.Unmarshal(raw, &top); err != nil || top == nil {
		return Theme{}, &InvalidError{Reason: ReasonType}
	}
	t := Theme{Light: map[string]string{}}
	for _, name := range sortedKeys(top) {
		if name != ModeLight && name != ModeDark {
			return Theme{}, &InvalidError{Token: "", Reason: ReasonUnknownMember}
		}
	}
	for _, mode := range []string{ModeLight, ModeDark} {
		rawMode, ok := top[mode]
		if !ok {
			continue
		}
		vals, ierr := parseMode(mode, rawMode)
		if ierr != nil {
			return Theme{}, ierr
		}
		if mode == ModeLight {
			t.Light = vals
		} else if len(vals) > 0 {
			t.Dark = vals
		}
	}
	return t, nil
}

func parseMode(mode string, raw json.RawMessage) (map[string]string, *InvalidError) {
	var m map[string]json.RawMessage
	if err := strictjson.Unmarshal(raw, &m); err != nil || m == nil {
		return nil, &InvalidError{Mode: mode, Reason: ReasonType}
	}
	out := make(map[string]string, len(m))
	for _, token := range sortedKeys(m) {
		var v string
		if kind(token) == "" {
			return nil, &InvalidError{Mode: mode, Token: token, Reason: ReasonUnknownToken}
		}
		if raw := strings.TrimSpace(string(m[token])); !strings.HasPrefix(raw, `"`) || strictjson.Unmarshal(m[token], &v) != nil {
			return nil, &InvalidError{Mode: mode, Token: token, Reason: ReasonType}
		}
		stored, ierr := CheckValue(token, v)
		if ierr != nil {
			ierr.Mode = mode
			return nil, ierr
		}
		out[token] = stored
	}
	return out, nil
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// Canonical is the JSON the theme is stored and served as: sorted keys, dark
// only when set. It is also what the ETag and the audit entry hash.
func (t Theme) Canonical() ([]byte, error) {
	if t.Light == nil {
		t.Light = map[string]string{}
	}
	return json.Marshal(t)
}

// ParseStored decodes a stored body back. It only decodes the JSON: the body
// passed Parse when it was saved, and re-checking it against the moving
// defaults is Contrast's job (cmd/nava-themecheck).
func ParseStored(raw []byte) (Theme, error) {
	var t Theme
	if err := json.Unmarshal(raw, &t); err != nil {
		return Theme{}, fmt.Errorf("theme: stored body: %w", err)
	}
	if t.Light == nil {
		t.Light = map[string]string{}
	}
	return t, nil
}
