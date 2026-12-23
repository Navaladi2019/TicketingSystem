// Package operatorbundle is the operator web app as nava-onboard serves it
// (ADR-016 D11). It is apart from consolebundle so that only the binary that
// imports it carries the files: nava-core never does.
package operatorbundle

import (
	"embed"
	"io/fs"
	"net/http"

	"github.com/Navaladi2019/TicketingSystem/internal/consolebundle"
)

const (
	configPath = "/operator-console/config.json"
	clientID   = "nava-operator-web"
)

//go:embed all:assets
var assets embed.FS

// Handler serves the app with consolebundle's headers, cache rules and
// fallback page. issuer is the operators' realm URL.
func Handler(issuer, buildID string) (http.Handler, error) {
	sub, _ := fs.Sub(assets, "assets") // only fails on an invalid name; this one is a constant
	return consolebundle.Handler(sub, consolebundle.Config{Issuer: issuer, BuildID: buildID, ConfigPath: configPath, ClientID: clientID})
}
