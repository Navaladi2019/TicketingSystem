## 2026-12-09: S46, `EnsureHostClient` refuses a host client without PKCE S256 instead of setting it; `tools/realm-upgrade` reconciles it (ADR-013 D3 drift, owner Solution Architect)

- **Decided by:** the Security & Multi-Tenancy Reviewer accepted it in the security review of PR #1173 (TICK-1374, P14-02). Recorded by the Technical Lead on TICK-1380 (P14-08).
- **Drift:** ADR-013 D3 says `EnsureHostClient` sets S256 on host clients it adopts. As built, `EnsureHostClient` refuses to adopt a client without S256 (`ErrClientConflict`), and `tools/realm-upgrade` reconciles those clients to S256 instead. The reason is TICK-814: the onboarding account keeps no `manage-clients` right, so `nava-core` and `nava-onboard` create clients and never edit them.
- **Consequence:** on an existing installation, running `tools/realm-upgrade` is a required S46 upgrade step. Until it runs, host clients registered before S46 accept a code flow without PKCE. Recorded in the handbook (`system/keycloak.md`, `stories/s46.md` "Upgrade notes"). CI-C12 covers one host client created before the change (`TestHostClientsRequirePKCE`).
- **Owner:** the Solution Architect decides whether D3 needs an erratum to match the build (docs only; no code change is proposed).
- **Trigger:** the Solution Architect's ruling, or S46 acceptance, whichever comes first.
- **Dissent:** none.
