package identitystack

// The E14 invariant of ADR-007-A1 (TICK-852): no issued token's
// organization claim names an org the user is not a member of. The helper
// is pure, so this file has no build tag: its unit check runs in every
// `go test ./...` and needs no stack, and embedding_org_scope_test.go calls
// it on every token the stack issues in CI-E14a-d and CI-E15.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"
	"testing"
)

// orgRef is one organization: its alias and its id. A membership the admin
// API reports has both; a claim entry may carry only the alias.
type orgRef struct{ Alias, ID string }

// orgClaimEntries decodes a JWT's payload, without checking the signature,
// and returns the organization claim's entries. Keycloak writes the claim as
// an object keyed by alias ({"tenant-a": {"id": "..."}}) or, with another
// mapper setting, as a list of aliases; both are read. A token with no claim
// has no entries.
func orgClaimEntries(tok string) ([]orgRef, error) {
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		return nil, fmt.Errorf("not a JWT: %d parts", len(parts))
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return nil, fmt.Errorf("payload: %w", err)
	}
	var c map[string]any
	if err := json.Unmarshal(raw, &c); err != nil {
		return nil, fmt.Errorf("payload: %w", err)
	}
	var out []orgRef
	switch org := c["organization"].(type) {
	case nil:
	case map[string]any:
		for alias, v := range org {
			ref := orgRef{Alias: alias}
			if m, ok := v.(map[string]any); ok {
				ref.ID, _ = m["id"].(string)
			}
			out = append(out, ref)
		}
	case []any:
		for _, v := range org {
			s, ok := v.(string)
			if !ok {
				return nil, fmt.Errorf("organization claim entry %v is not a string", v)
			}
			out = append(out, orgRef{Alias: s})
		}
	default:
		return nil, fmt.Errorf("organization claim of type %T", org)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Alias < out[j].Alias })
	return out, nil
}

// nonMemberOrgs lists the claim entries of tok that name no organization in
// members. An entry matches a membership by id when it carries one (an id is
// what Resolve binds to), else by alias; an entry whose alias and id point at
// two different memberships, or at a member alias with a foreign id, is a
// non-member entry.
func nonMemberOrgs(tok string, members []orgRef) ([]string, error) {
	entries, err := orgClaimEntries(tok)
	if err != nil {
		return nil, err
	}
	var bad []string
	for _, e := range entries {
		ok := slices.ContainsFunc(members, func(m orgRef) bool {
			if e.ID != "" {
				return m.ID == e.ID && (e.Alias == "" || m.Alias == e.Alias)
			}
			return m.Alias == e.Alias
		})
		if !ok {
			bad = append(bad, fmt.Sprintf("%s (id %q)", e.Alias, e.ID))
		}
	}
	return bad, nil
}

// forgeToken builds an unsigned JWT with the given claims: enough for the
// helpers above, which never check a signature.
func forgeToken(t *testing.T, c map[string]any) string {
	t.Helper()
	p, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	enc := base64.RawURLEncoding.EncodeToString
	return enc([]byte(`{"alg":"none"}`)) + "." + enc(p) + "." + enc([]byte("x"))
}

// TestE14InvariantHelper is the acceptance criterion's unit check: the helper
// fails a hand-forged token whose claim names an org the user is not in, and
// passes a claimless token and a member-only claim.
func TestE14InvariantHelper(t *testing.T) {
	const idA, idB = "00000000-0000-4000-8000-0000000000a1", "00000000-0000-4000-8000-0000000000b1"
	memberOfB := []orgRef{{Alias: "tenant-b", ID: idB}}
	for _, c := range []struct {
		name    string
		claims  map[string]any
		wantBad []string
	}{
		{"claimless", map[string]any{"sub": "u"}, nil},
		{"member org, object form", map[string]any{"organization": map[string]any{"tenant-b": map[string]any{"id": idB}}}, nil},
		{"member org, list form", map[string]any{"organization": []any{"tenant-b"}}, nil},
		{"forged: non-member org, object form", map[string]any{"organization": map[string]any{"tenant-a": map[string]any{"id": idA}}},
			[]string{`tenant-a (id "` + idA + `")`}},
		{"forged: non-member org, list form", map[string]any{"organization": []any{"tenant-a"}}, []string{`tenant-a (id "")`}},
		{"forged: member and non-member", map[string]any{"organization": map[string]any{
			"tenant-a": map[string]any{"id": idA}, "tenant-b": map[string]any{"id": idB}}},
			[]string{`tenant-a (id "` + idA + `")`}},
		{"forged: member alias with tenant A's id", map[string]any{"organization": map[string]any{"tenant-b": map[string]any{"id": idA}}},
			[]string{`tenant-b (id "` + idA + `")`}},
	} {
		t.Run(c.name, func(t *testing.T) {
			bad, err := nonMemberOrgs(forgeToken(t, c.claims), memberOfB)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(bad, c.wantBad) {
				t.Errorf("nonMemberOrgs = %q, want %q", bad, c.wantBad)
			}
		})
	}
	if _, err := nonMemberOrgs(forgeToken(t, map[string]any{"organization": "tenant-a"}), memberOfB); err == nil {
		t.Error("a string organization claim was accepted; the invariant must not pass a shape it cannot read")
	}
	if _, err := nonMemberOrgs("not-a-jwt", memberOfB); err == nil {
		t.Error("a malformed token was accepted")
	}
}
