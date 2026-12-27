//go:build integration

package portal_test

import (
	"github.com/Navaladi2019/TicketingSystem/internal/portal"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/oidc"
)

// The tests of package portal run against the real adapter, which imports
// package portal and so cannot be imported there. This file can import both.
func init() {
	portal.NewTestCompanies = func(client portal.TestDoer, secretsDir string) (portal.Companies, error) {
		secrets, err := oidc.OpenSecrets(secretsDir)
		if err != nil {
			return nil, err
		}
		return oidc.New(oidc.Options{Client: client, Secrets: secrets})
	}
}
