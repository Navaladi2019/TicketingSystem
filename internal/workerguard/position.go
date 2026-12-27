package workerguard

import (
	"time"

	"github.com/google/uuid"
)

// Position is what one NextStep call saves on its run's workflow_ref row
// (ADR-021 "Saving workflow positions", ADR-021-E1).
type Position struct {
	// Directive is what the call returns: its Step is the run's position.
	Directive Directive
	// RecordChanged is the record_changed signal id the run now waits on, nil
	// for none. It is saved only if the record is still at RecordVersion.
	RecordChanged *uuid.UUID
	RecordVersion int64
	// Cause and Version are StepRef.Cause and StepRef.DefinitionVersionID.
	Cause, Version uuid.UUID
	// Taken is StepRef.Taken: the outbox id of the last signal delivery the
	// run received, used or dropped. An id that is no row of this run changes
	// nothing.
	Taken *uuid.UUID
	// From is StepRef.From: the step the run just left, nil on the first call
	// of a run and of a run that continued as new.
	From *uuid.UUID
	// Walk names the call itself.
	Walk Walk
}

// Walk is one NextStep activity: the step it began at (the start step's real
// id, never uuid.Nil), and the scheduled time and attempt of the activity.
type Walk struct {
	Step        uuid.UUID
	ScheduledAt time.Time
	Attempt     int32
}

// Exit is a way out of a step.
type Exit string

// The ways out of a step a run can take.
const (
	ExitNext      Exit = "next"
	ExitOnTimeout Exit = "on_timeout"
)

// exits is the one table of ways out, each with the UUID that stands for it in
// a history: an activity argument may hold nothing else. A word is never
// changed or removed, only added.
//
//nolint:gochecknoglobals // the fixed table
var exits = []struct {
	exit Exit
	id   uuid.UUID
}{
	{ExitNext, newExitID(ExitNext)},
	{ExitOnTimeout, newExitID(ExitOnTimeout)},
}

func newExitID(e Exit) uuid.UUID { return uuid.NewSHA1(closeCodeSpace, []byte("exit:"+string(e))) }

// ExitID is the UUID of e, or uuid.Nil for a word the table does not have.
// Workflow code calls it, so it reads only the fixed table.
func ExitID(e Exit) uuid.UUID {
	for _, x := range exits {
		if x.exit == e {
			return x.id
		}
	}
	return uuid.Nil
}
