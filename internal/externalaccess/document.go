package externalaccess

// DefaultNewCodesPerDay is the operator's NAVA_PORTAL_NEW_CODES_PER_DAY when
// it is not set (ADR-017 D18).
const DefaultNewCodesPerDay = 2000

// Defaults is the document of a tenant with no row: everything off,
// invite-only.
func Defaults() Settings { return Settings{Registration: RegistrationInviteOnly}.complete() }

// complete returns s with an empty list for every missing one, so an answer
// has [] and {} where a stored document has nothing.
func (s Settings) complete() Settings {
	if s.BlockedDomains == nil {
		s.BlockedDomains = []string{}
	}
	types := make(map[string]TypeSettings, len(s.Types))
	for key, t := range s.Types {
		if t.Read == nil {
			t.Read = []string{}
		}
		if t.Write == nil {
			t.Write = []string{}
		}
		types[key] = t
	}
	s.Types = types
	return s
}
