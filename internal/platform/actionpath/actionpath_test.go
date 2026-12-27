package actionpath_test

import (
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/actionpath"
)

func TestSplit(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		pattern, mux, name, verb string
		ok                       bool
	}{
		{"POST /things/{id}:rotate", "POST /things/{idAction}", "id", "rotate", true},
		{"POST /things/{id}/keys/{key}:rotate", "POST /things/{id}/keys/{keyAction}", "key", "rotate", true},
		{"POST /things/{idAction}", "POST /things/{idAction}", "", "", false},
		{"POST /things/{id}", "POST /things/{id}", "", "", false},
		{"POST /things/{id}:rotate/more", "POST /things/{id}:rotate/more", "", "", false},
		{"POST /things", "POST /things", "", "", false},
		{"", "", "", "", false},
	} {
		mux, name, verb, ok := actionpath.Split(c.pattern)
		if mux != c.mux || name != c.name || verb != c.verb || ok != c.ok {
			t.Errorf("Split(%q) = %q, %q, %q, %t, want %q, %q, %q, %t", c.pattern, mux, name, verb, ok, c.mux, c.name, c.verb, c.ok)
		}
	}
}
