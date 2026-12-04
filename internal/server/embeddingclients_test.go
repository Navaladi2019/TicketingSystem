package server

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/embeddingclients"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

func TestParseEmbeddingClient(t *testing.T) {
	type want struct {
		code    problem.Code // "" for success
		pointer string
	}
	for name, tc := range map[string]struct {
		body string
		dev  bool
		want want
	}{
		"minimal":            {`{"state":"enabled","allowed_origins":[]}`, false, want{}},
		"full":               {`{"state":"disabled","allowed_origins":["https://a.example"],"rate_limit_share":0.35}`, false, want{}},
		"share one":          {`{"state":"enabled","allowed_origins":[],"rate_limit_share":1}`, false, want{}},
		"dev localhost":      {`{"state":"enabled","allowed_origins":["http://localhost:3000"]}`, true, want{}},
		"localhost not dev":  {`{"state":"enabled","allowed_origins":["http://localhost:3000"]}`, false, want{problem.ValidationFailed, "/allowed_origins/0"}},
		"second bad":         {`{"state":"enabled","allowed_origins":["https://a.example","*"]}`, false, want{problem.ValidationFailed, "/allowed_origins/1"}},
		"duplicate":          {`{"state":"enabled","allowed_origins":["https://a.example","https://a.example"]}`, false, want{problem.ValidationFailed, "/allowed_origins/1"}},
		"too many":           {`{"state":"enabled","allowed_origins":[` + strings.TrimSuffix(strings.Repeat(`"https://a.example",`, 21), ",") + `]}`, false, want{problem.ValidationFailed, "/allowed_origins"}},
		"origin not string":  {`{"state":"enabled","allowed_origins":[1]}`, false, want{problem.ValidationFailed, "/allowed_origins/0"}},
		"origins not array":  {`{"state":"enabled","allowed_origins":"https://a.example"}`, false, want{problem.ValidationFailed, "/allowed_origins"}},
		"origins null":       {`{"state":"enabled","allowed_origins":null}`, false, want{problem.ValidationFailed, "/allowed_origins"}},
		"no origins":         {`{"state":"enabled"}`, false, want{problem.ValidationFailed, "/allowed_origins"}},
		"no state":           {`{"allowed_origins":[]}`, false, want{problem.ValidationFailed, "/state"}},
		"state number":       {`{"state":1,"allowed_origins":[]}`, false, want{problem.ValidationFailed, "/state"}},
		"state unknown":      {`{"state":"paused","allowed_origins":[]}`, false, want{problem.ValidationFailed, "/state"}},
		"share zero":         {`{"state":"enabled","allowed_origins":[],"rate_limit_share":0}`, false, want{problem.ValidationFailed, "/rate_limit_share"}},
		"share negative":     {`{"state":"enabled","allowed_origins":[],"rate_limit_share":-0.5}`, false, want{problem.ValidationFailed, "/rate_limit_share"}},
		"share above one":    {`{"state":"enabled","allowed_origins":[],"rate_limit_share":1.01}`, false, want{problem.ValidationFailed, "/rate_limit_share"}},
		"share three digits": {`{"state":"enabled","allowed_origins":[],"rate_limit_share":0.333}`, false, want{problem.ValidationFailed, "/rate_limit_share"}},
		"share string":       {`{"state":"enabled","allowed_origins":[],"rate_limit_share":"0.5"}`, false, want{problem.ValidationFailed, "/rate_limit_share"}},
		"not an object":      {`[]`, false, want{problem.ValidationFailed, ""}},
		"empty body":         {``, false, want{problem.ValidationFailed, ""}},
		"organization_alias": {`{"state":"enabled","allowed_origins":[],"organization_alias":"t-x"}`, false, want{problem.UnknownField, ""}},
		"idp_hint":           {`{"state":"enabled","allowed_origins":[],"idp_hint":"idp-x"}`, false, want{problem.UnknownField, ""}},
		"created_by":         {`{"state":"enabled","allowed_origins":[],"created_by":"` + uuid.NewString() + `"}`, false, want{problem.UnknownField, ""}},
		"tenant_id":          {`{"state":"enabled","allowed_origins":[],"tenant_id":"` + uuid.NewString() + `"}`, false, want{problem.UnknownField, ""}},
		"unknown wins":       {`{"organization_alias":"x"}`, false, want{problem.UnknownField, ""}},
	} {
		t.Run(name, func(t *testing.T) {
			in, perr := parseEmbeddingClient(json.RawMessage(tc.body), tc.dev)
			if tc.want.code == "" {
				if perr != nil {
					t.Fatalf("refused: %v %+v", perr.code, perr.fields)
				}
				if in.state == "" || in.origins == nil {
					t.Errorf("input = %+v", in)
				}
				return
			}
			if perr == nil || perr.code != tc.want.code {
				t.Fatalf("got %v, want %s", perr, tc.want.code)
			}
			switch {
			case tc.want.code == problem.UnknownField:
				if len(perr.fields) != 0 {
					t.Errorf("unknown_field carries errors %+v: it must name no member", perr.fields)
				}
			case len(perr.fields) != 1 || perr.fields[0].Pointer != tc.want.pointer:
				t.Errorf("fields = %+v, want one at %q", perr.fields, tc.want.pointer)
			}
		})
	}
}

func TestParseEmbeddingClientShareIsRoundedToTwoDecimals(t *testing.T) {
	in, perr := parseEmbeddingClient(json.RawMessage(`{"state":"enabled","allowed_origins":[],"rate_limit_share":0.07}`), false)
	if perr != nil || in.share == nil || *in.share != 0.07 {
		t.Fatalf("share = %v, err = %v", in.share, perr)
	}
}

func TestEmbeddingClientErrorMapping(t *testing.T) {
	h := &handlers{}
	for err, code := range map[error]problem.Code{
		embeddingclients.ErrNotRegistered:   problem.EmbeddingClientNotRegistered,
		embeddingclients.ErrIfMatchRequired: problem.IfMatchRequired,
	} {
		var pe *problemError
		if got := h.embeddingClientError(err); !errors.As(got, &pe) || pe.code != code {
			t.Errorf("%v maps to %v, want %s", err, got, code)
		}
	}
	other := errors.New("db down")
	if got := h.embeddingClientError(other); !errors.Is(got, other) {
		t.Errorf("an unknown error maps to %v, want it unchanged", got)
	}
}

func TestImpossibleClientID(t *testing.T) {
	for id, want := range map[string]bool{"kit-host": false, "": true, strings.Repeat("a", 256): true, "a\x00b": true, "a\xffb": true, strings.Repeat("a", 255): false} {
		if got := impossibleClientID(id); got != want {
			t.Errorf("impossibleClientID(%q) = %v, want %v", id, got, want)
		}
	}
}
