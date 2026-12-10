package server

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

func TestParseThemeProblems(t *testing.T) {
	cases := []struct {
		name, body string
		code       problem.Code
		check      func(t *testing.T, f problem.FieldError)
	}{
		{"unknown token", `{"light":{"color-danger":"#ff0000"}}`, problem.ThemeInvalid, func(t *testing.T, f problem.FieldError) {
			if f.Token != "color-danger" || f.Reason != "unknown_token" || f.Rule != "unknown_token" || f.Mode != "light" || f.Pointer != "/light/color-danger" {
				t.Errorf("%+v", f)
			}
		}},
		{"hostile token name is not echoed", `{"light":{"x;}@import":"#fff"}}`, problem.ThemeInvalid, func(t *testing.T, f problem.FieldError) {
			if f.Token != "" || f.Pointer != "/light" {
				t.Errorf("%+v", f)
			}
		}},
		{"hostile value is not echoed", `{"dark":{"color-accent":"url(http://evil.test/x)"}}`, problem.ThemeInvalid, func(t *testing.T, f problem.FieldError) {
			out, _ := json.Marshal(f)
			if f.Mode != "dark" || f.Reason != "forbidden_character" || strings.Contains(string(out), "evil") {
				t.Errorf("%s", out)
			}
		}},
		{"contrast", `{"light":{"color-accent":"#f0f0f0"}}`, problem.ThemeContrast, func(t *testing.T, f problem.FieldError) {
			if f.Mode != "light" || f.Pair != "on-accent/accent" || f.Required != 4.5 || f.Ratio <= 0 || f.Ratio >= 4.5 {
				t.Errorf("%+v", f)
			}
		}},
	}
	for _, c := range cases {
		_, perr := parseTheme(json.RawMessage(c.body))
		if perr == nil || perr.code != c.code || len(perr.fields) != 1 {
			t.Errorf("%s: %+v", c.name, perr)
			continue
		}
		c.check(t, perr.fields[0])
	}
	if th, perr := parseTheme(json.RawMessage(`{"light":{"color-accent":"#0B5CAD"}}`)); perr != nil || th.Light["color-accent"] != "#0b5cad" {
		t.Errorf("valid theme: %+v %+v", th, perr)
	}
}
