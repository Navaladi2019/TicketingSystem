package workerguard

import "testing"

// The ids of the ways out are in histories and in workflow_walk_log, so none
// may ever change. on_error came with ADR-012-A3.
func TestExitIDsNeverChange(t *testing.T) {
	want := map[Exit]string{
		ExitNext:       "bb43c096-063e-5878-bea4-a756a52dbbe6",
		ExitOnTimeout:  "d644ab6c-ec73-5ce0-9ce0-77ac31d0381e",
		ExitOnRejected: "a6ce610a-0cf1-5c8b-9021-226d59abef47",
		ExitOnError:    "57add936-01e5-5ac9-8a49-131a26e2f6e4",
	}
	for exit, id := range want {
		if got := ExitID(exit).String(); got != id {
			t.Errorf("ExitID(%s) = %s, want %s", exit, got, id)
		}
	}
	if len(exits) != len(want) {
		t.Errorf("%d ways out, want %d: add the new one here", len(exits), len(want))
	}
}
