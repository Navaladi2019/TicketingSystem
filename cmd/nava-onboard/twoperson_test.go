package main

import (
	"io"
	"testing"
)

func TestParseTwoPersonOff(t *testing.T) {
	tenant := "00000000-0000-4000-8000-0000000000a1"
	o, operator, err := parseTwoPersonOff([]string{"--tenant", tenant, "--reason", "one admin", "--operator", "op-1"})
	if err != nil || o.Tenant.String() != tenant || o.Reason != "one admin" || operator != "op-1" {
		t.Fatalf("parse = %+v, %q, %v", o, operator, err)
	}
	for name, args := range map[string][]string{
		"nothing":        nil,
		"no reason":      {"--tenant", tenant},
		"no tenant":      {"--reason", "r"},
		"bad tenant":     {"--tenant", "acme", "--reason", "r"},
		"nil tenant":     {"--tenant", "00000000-0000-0000-0000-000000000000", "--reason", "r"},
		"a stray word":   {"--tenant", tenant, "--reason", "r", "x"},
		"an unknown one": {"--tenant", tenant, "--reason", "r", "--force"},
	} {
		if _, _, err := parseTwoPersonOff(args); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestChooseOperator(t *testing.T) {
	for name, c := range map[string]struct {
		configured []string
		named      string
		want       string
	}{
		"the only one":       {[]string{"a"}, "", "a"},
		"named":              {[]string{"a", "b"}, "b", "b"},
		"two, none named":    {[]string{"a", "b"}, "", ""},
		"not configured":     {[]string{"a"}, "z", ""},
		"nobody configured":  {nil, "", ""},
		"named, none exists": {nil, "a", ""},
	} {
		op, err := chooseOperator(c.configured, c.named)
		if op.PrincipalID != c.want || (err != nil) != (c.want == "") {
			t.Errorf("%s: %q, %v; want %q", name, op.PrincipalID, err, c.want)
		}
	}
}

func TestTwoPersonOffRefusesBadInput(t *testing.T) {
	lookup := func(string) (string, bool) { return "", false }
	if err := twoPersonOff(t.Context(), lookup, io.Discard, nil); err == nil {
		t.Fatal("no arguments accepted")
	}
	if err := twoPersonOff(t.Context(), lookup, io.Discard, []string{"--tenant", "00000000-0000-4000-8000-0000000000a1", "--reason", "r"}); err == nil {
		t.Fatal("ran with no configuration")
	}
}
