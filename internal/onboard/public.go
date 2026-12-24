package onboard

import "github.com/Navaladi2019/TicketingSystem/internal/externalaccess"

// publicEmailDomain reports whether d is a listed public email provider. No
// tenant may claim one: the first claim would win it for good (domain ownership
// is first-claim-wins), and the real owners of those addresses are not the
// tenant.
func publicEmailDomain(d string) bool { return externalaccess.PublicMailDomain(d) }
