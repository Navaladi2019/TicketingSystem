package server

import (
	"time"

	"github.com/google/uuid"
)

// outsideCreatesPerHour is how many tickets one outside user may raise in any
// hour (ADR-017 D18, RFC-039 section 7), per replica.
const outsideCreatesPerHour = 10

// outsideCaller keys a limit on one outside user.
type outsideCaller struct{ tenant, principal uuid.UUID }

// tooManyTicketsError refuses an outside user's ticket over the hourly limit.
type tooManyTicketsError struct{ after time.Duration }

func (e *tooManyTicketsError) Error() string {
	return "server: outside user over the hourly ticket limit"
}
