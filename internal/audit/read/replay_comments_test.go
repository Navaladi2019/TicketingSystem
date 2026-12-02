package read

import (
	"testing"
)

// A comment or link entry is not a step of the record's payload: it neither
// restarts the replay (its action is create) nor breaks it, and its after is
// the object it created (S12, TICK-905).
func TestReplayLeavesTheRecordPayloadAloneAcrossCommentEntries(t *testing.T) {
	t.Parallel()
	entries := []Entry{
		{Action: "create", SubjectType: "record", Diff: []byte(`[{"op":"add","path":"","value":{"title":"a"}}]`)},
		{Action: "create", SubjectType: "comment", Diff: []byte(`[{"op":"add","path":"","value":{"body":"hi","visibility":"public"}}]`)},
		{Action: "update", SubjectType: "record", Diff: []byte(`[{"op":"replace","path":"/title","value":"b"}]`)},
		{Action: "create", SubjectType: "record_link", Diff: []byte(`[{"op":"add","path":"","value":{"link_type":"relates_to"}}]`)},
	}
	got := Replay(entries)
	if !got[1].Known || got[1].After["body"] != "hi" || got[1].Before != nil {
		t.Errorf("comment change = %+v, want known with after.body hi", got[1])
	}
	if !got[2].Known || got[2].Before["title"] != "a" || got[2].After["title"] != "b" {
		t.Errorf("update after a comment = %+v, want title a -> b: the comment must not restart the replay", got[2])
	}
	if !got[3].Known || got[3].After["link_type"] != "relates_to" {
		t.Errorf("link change = %+v", got[3])
	}
}

func TestReplayOfAnUnreadableCommentEntryIsUnknownAndKeepsTheRecordReplay(t *testing.T) {
	t.Parallel()
	got := Replay([]Entry{
		{Action: "create", SubjectType: "record", Diff: []byte(`[{"op":"add","path":"","value":{"title":"a"}}]`)},
		{Action: "create", SubjectType: "comment"}, // erased: no diff
		{Action: "update", SubjectType: "record", Diff: []byte(`[{"op":"replace","path":"/title","value":"b"}]`)},
	})
	if got[1].Known || !got[2].Known {
		t.Errorf("Known = %v %v, want false for the erased comment and true for the update", got[1].Known, got[2].Known)
	}
}

// A diff that is not a patch, or whose value is not JSON, makes the entry
// unknown; the comment entry never breaks the record's own replay.
func TestReplayOfAMalformedCommentDiffIsUnknown(t *testing.T) {
	t.Parallel()
	for name, diff := range map[string]string{
		"not a patch": `{"op":"add"}`,
		"bad value":   `[{"op":"add","path":"","value":nul}]`,
	} {
		got := Replay([]Entry{{Action: "create", SubjectType: "comment", Diff: []byte(diff)}})
		if got[0].Known {
			t.Errorf("%s: Known = true, want false", name)
		}
	}
}
