## 2026-12-25: S71 (company sign-in, TICK-1640): turning on `sso_only` lets a company sign-in under way finish
- **Decided by:** the Technical Lead on TICK-1640. The Solution Architect confirmed it and corrected ADR-017-E3 in PR #1466.
- **What:** rule E3-6 ends only emailed-code sessions, but E3's test row CI-X9 read as if no session may remain. The rule wins.

| Change made during a sign-in | Result |
|---|---|
| Connection disabled, company sign-in under way | No working session |
| `sso_only` turned on, emailed-code sign-in under way | No working session |
| `sso_only` turned on, company sign-in under way | Signed in |

- **Dissent:** none.
