package server

import (
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// Accept-Language is read best first: by q, then by position; a malformed
// member, `*` and q=0 are skipped, and an absurd header is ignored.
func TestAcceptedLocales(t *testing.T) {
	t.Parallel()
	s := func(v string) *string { return &v }
	for name, tc := range map[string]struct {
		in   *string
		want []string
	}{
		"absent":              {nil, nil},
		"one":                 {s("fr"), []string{"fr"}},
		"by q":                {s("ja;q=0.3, fr;q=0.9, de"), []string{"de", "fr", "ja"}},
		"equal q keep order":  {s("de;q=0.5, fr;q=0.5"), []string{"de", "fr"}},
		"malformed q skipped": {s("fr;q=abc, de"), []string{"de"}},
		"star skipped":        {s("*, de"), []string{"de"}},
		"q zero skipped":      {s("fr;q=0, de"), []string{"de"}},
		"empty member":        {s(", de,"), []string{"de"}},
		"too long ignored":    {s(strings.Repeat("a", 1025)), nil},
	} {
		if got := acceptedLocales(tc.in); !slices.Equal(got, tc.want) {
			t.Errorf("%s: %v, want %v", name, got, tc.want)
		}
	}
}

func TestPickLabelFallsBackToTheStateName(t *testing.T) {
	t.Parallel()
	tr := metadata.Transition{From: "a", To: "b", Label: map[string]string{"fr": "Rouvrir"}}
	for loc, want := range map[string]string{"fr-CA": "Rouvrir", "de": "b", "": "b"} {
		var locales []string
		if loc != "" {
			locales = []string{loc}
		}
		if got := pickLabel(tr, locales); got != want {
			t.Errorf("%q: %q, want %q", loc, got, want)
		}
	}
}
