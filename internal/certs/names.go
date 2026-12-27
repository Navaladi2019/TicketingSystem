package certs

import (
	"fmt"
	"regexp"
	"slices"
)

// Kind is what a certificate authority may sign.
type Kind string

// The three kinds of authority (ADR-027 D2).
const (
	KindServer            Kind = "server"
	KindTemporalClient    Kind = "temporal-client"
	KindTemporalInternode Kind = "temporal-internode"
)

// Request names of the two certificates that Temporal itself uses.
const (
	frontDoorName = "temporal"
	internodeName = "temporal-internode"
)

const label = `[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?`

var (
	podPattern        = regexp.MustCompile(`^(?:shared|pod[1-9][0-9]*)$`)
	serverNamePattern = regexp.MustCompile(`^` + label + `\.([a-z0-9]+)\.([a-z]+)\.internal$`)
	subjectPattern    = regexp.MustCompile(`^nava ([a-z-]+) CA ([a-z0-9]+) ([a-z]+)$`)
)

// scope says which kind of authority, for which pod of which environment.
type scope struct {
	kind        Kind
	environment string
	pod         string
}

func newScope(kind Kind, environment, pod string) (scope, error) {
	if !slices.Contains([]Kind{KindServer, KindTemporalClient, KindTemporalInternode}, kind) {
		return scope{}, fmt.Errorf("unknown kind %q: use server, temporal-client or temporal-internode", kind)
	}
	if !slices.Contains([]string{"dev", "ci", "staging", "production"}, environment) {
		return scope{}, fmt.Errorf("unknown environment %q: use dev, ci, staging or production", environment)
	}
	if !podPattern.MatchString(pod) {
		return scope{}, fmt.Errorf("unknown pod %q: use shared, or pod1, pod2 and so on", pod)
	}
	return scope{kind: kind, environment: environment, pod: pod}, nil
}

// subject is the authority's common name. parseSubject reads it back.
func (s scope) subject() string {
	return fmt.Sprintf("nava %s CA %s %s", s.kind, s.pod, s.environment)
}

func parseSubject(commonName string) (scope, error) {
	m := subjectPattern.FindStringSubmatch(commonName)
	if m == nil {
		return scope{}, fmt.Errorf("%q is not the name of a nava-certs authority", commonName)
	}
	return newScope(Kind(m[1]), m[3], m[2])
}

// domain is the only DNS domain a server authority may sign names in.
func (s scope) domain() string { return s.pod + "." + s.environment + ".internal" }

// needsHolders reports whether two people must hold the key.
func (s scope) needsHolders() bool { return s.environment != "dev" && s.environment != "ci" }

// serverScope returns the scope of the authority that signs a server name, and
// false when name is not exactly <server>.<pod>.<environment>.internal.
func serverScope(name string) (scope, bool) {
	m := serverNamePattern.FindStringSubmatch(name)
	if m == nil {
		return scope{}, false
	}
	s, err := newScope(KindServer, m[2], m[1])
	return s, err == nil
}

// temporalClients are the identities that Temporal reads from the common name.
// They match temporal-server/internal/devcerts (another Go module).
func temporalClients() []string {
	return []string{"nava-relay", "nava-core", "nava-worker", "nava-operator", "nava-offboard", "temporal-system"}
}

// temporalServerNames are the DNS names on Temporal's own two certificates.
// They match devcerts.ServerNames.
func temporalServerNames() []string { return []string{"localhost", "temporal", "temporal-server"} }

func knownName(name string) bool {
	_, server := serverScope(name)
	return server || name == frontDoorName || name == internodeName || slices.Contains(temporalClients(), name)
}
