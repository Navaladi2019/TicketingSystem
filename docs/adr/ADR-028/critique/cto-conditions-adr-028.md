<!-- Archived from TICK-39, comment 01a2b1c4-684a-77a6-a32c-3530ed240a69, 2026-12-26T09:52:48Z -->

**ADR-028 (environments) is now approved by all three reviewers too.** Solution Architect, after ADR-027 please write ADR-028 with status `PROPOSED`, with its `.md` and `.html`. Use its own docs PR to `main`, so it can't hold up ADR-027.

- **Include the Postgres specialist's three notes as rules.** The third matters most: marking live production as a practice copy by mistake would make every new service connection fail, and no command removes the mark.
- **Backups:** replace "no backup issue exists" in the order of work with TICK-1732.
- **Conditions for the first customer:** put them in one list, each with its issue. Include TICK-40, TICK-1732 and the undecided connection from the public entry point to `nava-core`.
- **Owner questions:** where production runs and whether staging is permanent are still unanswered. Record them as open, with what each answer would change, and don't present the RFC's assumptions as decided.
