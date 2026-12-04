package platform

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// operatorPrefix starts the actor of an entry an operator caused (A3-13).
const operatorPrefix = "operator:"

// onboardingActor is the system constant actor of the onboarding flows
// (A3-13, A3-15).
const onboardingActor = "onboarding"

// maxSubjectBytes bounds an operator's sub. Keycloak's are 36-byte UUIDs; an
// IdP subject is at most 255 characters (OIDC Core 2).
const maxSubjectBytes = 255

// Actor is who caused a platform entry: platform_audit_log.actor_system. It is
// sealed: its one field is unexported, so a value comes only from
// OperatorActor (a validated identity.Operator) or Onboarding (the system
// constant), never from a string the request carries (ADR-004-A3 A3-13). The
// zero Actor is refused by AppendPlatform.
type Actor struct {
	system string
}

// OperatorActor is the actor of an operator's change: "operator:" +
// op.PrincipalID, the validated sub ResolveOperator returned. Pass only an
// Operator from identity.OperatorResolver.ResolveOperator (the operator
// route's context); nothing in the request body may reach it. It refuses an
// empty sub, one over 255 bytes, one that is not valid UTF-8 and one holding
// a control or space character, with an error wrapping ErrInvalidEntry.
func OperatorActor(op identity.Operator) (Actor, error) {
	sub := op.PrincipalID
	switch {
	case sub == "":
		return Actor{}, invalid("actor", "the operator has no principal id")
	case len(sub) > maxSubjectBytes:
		return Actor{}, invalid("actor", "the operator's principal id is over 255 bytes")
	case !utf8.ValidString(sub):
		return Actor{}, invalid("actor", "the operator's principal id is not valid UTF-8")
	case strings.IndexFunc(sub, func(r rune) bool { return unicode.IsControl(r) || unicode.IsSpace(r) }) >= 0:
		return Actor{}, invalid("actor", "the operator's principal id holds a control or space character")
	}
	return Actor{system: operatorPrefix + sub}, nil
}

// Onboarding is the system actor of the onboarding flows (A3-15): Begin,
// Bind, recordGroup, Activate, ReleaseDomains.
func Onboarding() Actor { return Actor{system: onboardingActor} }

// String is the stored actor_system, or "" for the zero Actor.
func (a Actor) String() string { return a.system }

// IsZero reports whether a is the zero Actor, which AppendPlatform refuses.
func (a Actor) IsZero() bool { return a.system == "" }
