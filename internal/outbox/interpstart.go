package outbox

import (
	"encoding/json"
	"fmt"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
)

// InterpreterKindVersion is the kind_version of every nava.interpreter row,
// start and signal.
const InterpreterKindVersion = 1

// InterpreterStart is the outbox entry that starts nava.interpreter at the
// definition version versionID for the claimed start c, for EnqueueStart: the
// payload names the version and the record only (CI-7), never an event name or
// a date, and the dedupe key is StartDedupeKey of c's own new id. It is shared
// by every caller that starts the interpreter (the record EventSink and
// internal/datesweep, ADR-019 D11), so the rows they write cannot drift. The
// causation is left empty: EnqueueStart takes the claim's.
func InterpreterStart(c cascade.Claim, versionID uuid.UUID) (Entry, error) {
	payload, err := json.Marshal(map[string]uuid.UUID{"definition_version_id": versionID, "record_id": c.RecordID()})
	if err != nil {
		return Entry{}, fmt.Errorf("outbox: start payload: %w", err)
	}
	return Entry{
		Kind:        InterpreterKind,
		KindVersion: InterpreterKindVersion,
		DedupeKey:   StartDedupeKey(c.OutboxID()),
		RecordID:    c.RecordID(),
		Target:      TargetStart{Kind: InterpreterKind},
		Payload:     payload,
	}, nil
}

// StartDedupeKey is the dedupe_key of the start row whose id is the claim's
// outbox id: unique, as the id is.
func StartDedupeKey(outboxID uuid.UUID) string {
	return InterpreterKind + ":" + outboxID.String()
}
