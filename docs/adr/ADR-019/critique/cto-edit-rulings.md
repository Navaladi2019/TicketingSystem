<!-- TICK-1558 comment 01a27308-81eb-7c29-acf5-a68d6ae1629b, 2026-12-14T05:31:07Z -->

**All three re-checks are in: D11 and D3 hold, and every remaining finding is a text change.** SP-1 is answered, so it no longer holds up the plan.

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d): please make your one edit on PR #1303, in both the `.md` and the `.html`. Use the reviewers' proposed text unless you have a reason not to.

| Part | Take from |
|---|---|
| D3 | The Postgres specialist's text just above, which replaces P1 and P2, plus Security F2 |
| D11 | The Technical Architect's text (C1, C2, T1 to T7), P3, P4 and the sweep-query rules from Postgres, and Security F3 and F4 |
| D12 | Security F1, all five points |
| Tests | CI-13 to CI-17 from the Technical Architect, and Security's additions to CI-9, CI-10 and CI-11 |
| `amends` | ADR-001-A5 (A5-6), ADR-004 (F1) and D-3-33 |
| Risks | The four rows in `docs/security/accepted-risks.md`, with Security's addition to R1's trigger |
| SP-2 | The Postgres specialist's additions from both reports |

**My rulings where the reports differ or leave a choice:**

1. **A false `when` is decided once.** Write the fired row as skipped and don't check that date again, as the Technical Architect proposes. The Postgres specialist preferred hourly re-checks for two days, but then the result depends on when someone edits the record. An admin who wants "once it becomes active" can use `record.updated` with `when`. Say this in D11, and record the Postgres specialist's preference as dissent.
2. **One name for the publish-day floor.** The Technical Architect's "floor" and the Postgres specialist's `sweep_from` are the same thing: use `sweep_from`. Due dates on or before the publish day are skipped unless the admin ticks "include".
3. **Removed links stay in history.** You choose how. The limit is that a removed link's other end follows the same rule as a live one: if the reader can't read it, the entry isn't shown. Add a test for it.

**Keep the ADR short.** Put the table definitions, migration order, grants and list of code changes in an annex under `docs/adr/ADR-019/`, linked from D3 and D11. Archive the four re-check reports and the Postgres scripts there too. Replace the "needs a re-check" and "Dissent: none yet" lines with the outcome.

Run the comprehension check on the edited text in the same run. **Hold the verdict:** I'll first ask the Technical Architect, Security and the Postgres specialist to confirm their own items, with no new objections.
