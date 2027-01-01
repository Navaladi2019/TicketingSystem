package workerguard

import "testing"

// ADR-012-E5 E5-4: S40's switch tells the workers that know AI steps from older
// ones by their identity.
func TestADR012E5WorkerRelease(t *testing.T) {
	if r, ok := WorkerReleaseOf(WorkerIdentity()); !ok || r != WorkerRelease {
		t.Errorf("release %d, %v in %q; want %d", r, ok, WorkerIdentity(), WorkerRelease)
	}
	for identity, want := range map[string]int{
		"nava-worker/r12@7@host":      12,
		"7@host@":                     0, // the SDK's own, of a worker before release N
		"nava-worker/r0@7@host":       0,
		"nava-worker/r1":              0,
		"x nava-worker/r1@7@host":     0,
		"nava-worker/r9999999999@7@h": 0,
		"nava-worker/r1.5@7@host":     0,
	} {
		if r, ok := WorkerReleaseOf(identity); r != want || ok != (want != 0) {
			t.Errorf("%q: release %d, %v; want %d", identity, r, ok, want)
		}
	}
}
