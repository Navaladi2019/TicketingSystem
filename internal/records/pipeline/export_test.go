package pipeline

import (
	"context"

	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// SetBeforeReturn installs the test-only hook that runs after every statement
// of a successful write and before Write returns (the kill test).
func SetBeforeReturn(p *Pipeline, f func(context.Context)) { p.beforeReturn = f }

// MergePatch exposes mergePatch to the unit tests.
func MergePatch(target, patch map[string]any) map[string]any { return mergePatch(target, patch) }

// CanonicalValue exposes canonicalValue to the unit tests.
func CanonicalValue(v any, column bool) (string, any) { return canonicalValue(v, column) }

// SkipsAuthorizer exposes Source.system: whether a write from s skips the
// authorizer (A1's allowlist).
func SkipsAuthorizer(s Source) bool { return s.system() }

// ImmutableChanges exposes immutableChanges to the unit tests.
func ImmutableChanges(def *metadata.Compiled, before, after map[string]any) error {
	return immutableChanges(def, before, after)
}
