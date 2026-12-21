package main

import (
	"io"
	"strings"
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

// With a configuration and no database to reach, the command gets as far as
// counting the admins. The override itself is tested in internal/server.
func TestTwoPersonOffFailsWithoutADatabase(t *testing.T) {
	env := map[string]string{
		"NAVA_DATABASE_URL":             "postgres://nava_app:p@127.0.0.1:1/nava",
		"NAVA_ONBOARD_DATABASE_URL":     "postgres://nava_onboard:p@127.0.0.1:1/nava",
		"NAVA_TENANT_LIST_DATABASE_URL": "postgres://nava_tenant_list:p@127.0.0.1:1/nava",
		"NAVA_OIDC_ISSUERS":             "http://kc/realms/nava,http://kc/realms/nava-operators",
		"NAVA_ONBOARD_ISSUER":           "http://kc/realms/nava",
		"NAVA_OPERATORS":                "http://kc/realms/nava-operators|op-1",
		"NAVA_KEYCLOAK_URL":             "http://kc",
		"NAVA_DIRECTORY_CLIENT_ID":      "dir",
		"NAVA_DIRECTORY_CLIENT_SECRET":  "dir-secret",
		"NAVA_ONBOARD_CLIENT_ID":        "onb",
		"NAVA_ONBOARD_CLIENT_SECRET":    "onb-secret",
		"NAVA_FIRST_PARTY_CLIENTS":      "nava-web",
	}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	args := []string{"--tenant", "00000000-0000-4000-8000-0000000000a1", "--reason", "one admin"}
	if err := twoPersonOff(t.Context(), lookup, io.Discard, args); err == nil {
		t.Fatal("ran without a database")
	}
	if err := twoPersonOff(t.Context(), lookup, io.Discard, append(args, "--operator", "someone-else")); err == nil {
		t.Fatal("accepted an operator that is not configured")
	}
	// A pool setting that is not a number: each of the two pools refuses it.
	for _, name := range []string{"NAVA_ONBOARD_DATABASE_URL", "NAVA_DATABASE_URL"} {
		env[name] += "?pool_min_conns=many"
		if err := twoPersonOff(t.Context(), lookup, io.Discard, args); err == nil || !strings.Contains(err.Error(), name) {
			t.Errorf("%s with a bad pool setting: %v", name, err)
		}
	}
}
