package api

import "embed"

// SpecFile is the bundled contract in Files: openapi.yaml and paths/*.yaml
// are the source, `go generate ./api` bundles them.
const SpecFile = "openapi.bundled.yaml"

// PortalSpecFile is the contract of nava-portal in Files, one file.
const PortalSpecFile = "portal.openapi.yaml"

// Files holds the contracts (SpecFile, PortalSpecFile) and the error-code
// registry (errors.yaml), so the binaries serve exactly what CI checked.
//
//go:embed openapi.bundled.yaml portal.openapi.yaml errors.yaml
var Files embed.FS
