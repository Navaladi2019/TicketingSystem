// Command kcpool is the allocator behind scripts/dev/up and scripts/dev/down
// (TICK-1256, local developer tooling only; CI and the story acceptance stacks
// never run it).
//
// A developer's laptop should not run Keycloak, OpenObserve and Prometheus.
// kcpool places them on InstaBox boxes (a pool of free accounts, one box each)
// and falls back to local Docker:
//
//   - Account 1 is the main box: the one shared OpenObserve and Prometheus
//     ("obs" lease) and the first tasks' Keycloaks.
//   - Accounts 2 and 3 (and any further INSTABOX_API_KEY_<n>) only take extra
//     per-task Keycloaks when account 1 has no slot left.
//   - Local Docker takes whatever no account can: every account full, paused,
//     in cooldown or unreachable.
//
// Every placement is reached at localhost:<port> (a port-forward for a box,
// the published port for local Docker), so the issuer a task's Keycloak signs
// is http://localhost:<port>/realms/nava wherever it runs.
//
// Leases live in ~/.nava/kc-leases.json under a lock file, so several agents on
// one laptop never get the same slot or port.
//
// Usage: kcpool up <task-id> | down <task-id> [-purge] | status
// Settings (environment): INSTABOX_API_KEY, INSTABOX_API_KEY_2, ... (read from
// the environment only, never printed), KCPOOL_KC_CAP (Keycloaks per box,
// default 3), KCPOOL_KC_CAP_MAIN (on account 1, default 2, never above the
// cap), KCPOOL_LEASE_TTL (default 12h), KCPOOL_STATE, KCPOOL_INSTABOX (the
// CLI command line).
package main
