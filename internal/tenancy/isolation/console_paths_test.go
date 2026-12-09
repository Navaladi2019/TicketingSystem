package isolation

import (
	"slices"
	"testing"
)

// The console reads stay registered (CI-C9, CI-C13).
func TestConsolePathsRegistered(t *testing.T) {
	paths := Paths()
	for _, name := range []string{PathPrincipals, PathCapabilities} {
		if !slices.ContainsFunc(paths, func(p Path) bool { return p.Name == name }) {
			t.Errorf("isolation registry has no path %q", name)
		}
	}
}
