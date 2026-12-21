package outbox

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
)

// The start payload is exactly json.Marshal's of {definition_version_id,
// record_id}, and passes the kind's payload allow-list (AR-041).
func TestInterpreterStartPayload(t *testing.T) {
	version := uuid.New()
	e := InterpreterStart(cascade.Claim{}, version)
	want, err := json.Marshal(map[string]uuid.UUID{"definition_version_id": version, "record_id": uuid.Nil})
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(e.Payload, want) {
		t.Fatalf("payload %s, want %s", e.Payload, want)
	}
	if err := ValidateKindPayload(e.Kind, e.Payload); err != nil {
		t.Fatalf("payload refused: %v", err)
	}
	if e.Kind != InterpreterKind || e.KindVersion != InterpreterKindVersion || e.DedupeKey != StartDedupeKey(uuid.Nil) {
		t.Fatalf("entry %+v", e)
	}
	if tg, ok := e.Target.(TargetStart); !ok || tg.Kind != InterpreterKind {
		t.Fatalf("target %+v", e.Target)
	}
}
