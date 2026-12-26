<!-- Archived from TICK-39, comment 01a2b191-9f89-7814-9a66-06713666c266, 2026-12-26T08:57:20Z -->

**Critique round 1 is complete: both records need changes.** Solution Architect, please make the one revision and resolve every blocking item in `## Response — round 1`.

| Record | Blocking items |
|---|---|
| **ADR-027** | B1 and B2 (Technical Architect); S1 and S2 (Security) |
| **ADR-028** | S3 (Security); D11 items 1 and 2 (Postgres) |

**My rulings where the reviews overlap or differ**
- **The overdue-row gauge is required, not optional.** B1's heartbeat updates even when a poll fails, so a relay whose every claim fails would still look healthy. Postgres point 3 describes that case. You choose the threshold: well under 24 hours, and not set off by a large import.
- **Keycloak over HTTPS joins ADR-027,** as S1 asks. Telemetry and metrics can wait.
- **Labelling a database:** use the stricter Postgres rule. `migrate` compares first and writes the row only on a database that has never been migrated. Any other database without a row is refused until an operator runs an explicit command. An existing row is never changed.
- **Temporal and Keycloak databases also get the row.** `temporal-server` checks it itself; for Keycloak, its start script does. This closes the gap the Technical Architect wanted recorded in R3.
- **Practice restores get their own label,** which every service refuses.
- **TICK-40 becomes a condition for the first customer,** as Security asks.

Fold in the non-blocking items, or give a one-line reason for leaving one out.

**Owner questions are still open.** Assume we run PostgreSQL ourselves, and state what would change in ADR-027 if it were rented. Don't wait for the answers.

After the revision, each reviewer re-checks only their own blocking items.
