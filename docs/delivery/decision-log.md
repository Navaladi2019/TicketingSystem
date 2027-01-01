# Decision log

**Entry rule:** a new decision is its own file, `docs/delivery/decisions/<YYYY-MM-DD>-<slug>.md`, starting with a `## <title>` heading; then run `go run ./tools/docindex` to refresh this index (`task lint` fails when it is stale). Entries below the index are the older ones, newest first.

Delivery decisions that change a task's contract, newest first.

<!-- docindex:start -->

- [2027-01-02: S72 (guest tickets, TICK-1507): choices the ADR leaves open, and four accepted risks](decisions/2027-01-02-s72-choices-and-risks.md)
- [2027-01-01: S88 as built: auditors get the audit log on screen, and Retry learns about AI steps in S38](decisions/2027-01-01-s88-as-built.md)
- [2027-01-01: PLAN-033: ADR-033 (files on tickets) lands as S122, S123 and S124 after S40, and its speed test goes first](decisions/2027-01-01-plan-033-adr-033.md)
- [2027-01-01: PLAN-031: ADR-031 (a customer gets an administrator again) lands as S102 after S95 and S100](decisions/2027-01-01-plan-031-adr-031.md)
- [2027-01-01: PLAN-024-A2: ADR-024-A2 (all workflow activity on a ticket) lands as S121, and its first code task ships ahead](decisions/2027-01-01-plan-024-a2-adr-024-a2.md)
- [2026-12-31: S72 (guest tickets) resumes ahead of S34 (webhooks)](decisions/2026-12-31-s72-before-s34.md)
- [2026-12-31: Up to five stories may be open at once, and paused work resumes](decisions/2026-12-31-five-open-stories.md)
- [2026-12-31: AI triage only suggests at first, and AI that acts by itself comes before the freer kind](decisions/2026-12-31-ai-triage-only-suggests-first.md)
- [2026-12-31: AI triage waits for a small part of S20 and S91, not for both stories](decisions/2026-12-31-agent-part-before-s40.md)
- [2026-12-30: S89 accepts two small risks, and "needs attention" means five failed tries](decisions/2026-12-30-s89-accepted-risks.md)
- [2026-12-30: The board and Retry (S88) go before the engine's action and rules steps (S81)](decisions/2026-12-30-s88-before-s81.md)
- [2026-12-30: PLAN-017-A1 follows ADR-017-A2: the session check with a kept plan comes with S119, as a PR of its own](decisions/2026-12-30-plan-017-a1-follows-adr-017-a2.md)
- [2026-12-30: An action still runs when a workflow it starts is switched off](decisions/2026-12-30-action-with-a-switched-off-workflow.md)
- [2026-12-28: PLAN-024-A1 follows ADR-024-E3: TICK-1843 carries the rule for a repeated step in one PR](decisions/2026-12-28-plan-024-a1-follows-adr-024-e3.md)
- [2026-12-28: PLAN-017-A1: ADR-017-A1 (colleagues at one customer company share tickets) lands as S119 and S120 after S74; a fix and a speed test go first](decisions/2026-12-28-plan-017-a1-adr-017-a1.md)
- [2026-12-28: PLAN-007-A4: ADR-007-A4 (customers approve sign-in addresses) lands as S118 after S91](decisions/2026-12-28-plan-007-a4-adr-007-a4.md)
- [2026-12-28: PLAN-007-A3: ADR-007-A3 (staff create no ticket sign-in) lands as two standalone PRs after S85; S20 and S91 go before S40](decisions/2026-12-28-plan-007-a3-adr-007-a3.md)
- [2026-12-27: Workflows, AI, S85 and the connectors come first; everything else waits](decisions/2026-12-27-workflows-ai-connectors-first.md)
- [2026-12-27: The workflow builder goes first, ahead of AI and connectors](decisions/2026-12-27-workflow-builder-first.md)
- [2026-12-27: PLAN-024-A1: ADR-024-A1 (a workflow step calls an app) lands as S116 and S117, after S94 and S88](decisions/2026-12-27-plan-024-a1-adr-024-a1.md)
- [2026-12-27: PLAN-016-A1: ADR-016-A1 (operator service without access to customers' data) lands as S95 after S104, token limit first](decisions/2026-12-27-plan-016-a1-adr-016-a1.md)
- [2026-12-26: Up to three stories may be open at once, and eight Delivery tasks](decisions/2026-12-26-three-open-stories.md)
- [2026-12-26: S72 (guest tickets, TICK-1507): P17-17 becomes four tasks and P17-18 two](decisions/2026-12-26-s72-task-split.md)
- [2026-12-26: PLAN-030: ADR-030 (the notification product) lands as S109 to S112 in its own repository, then S113 to S115 in the platform](decisions/2026-12-26-plan-030-adr-030.md)
- [2026-12-26: PLAN-029: ADR-029 (support access) lands as S100 and S101, consent before reading](decisions/2026-12-26-plan-029-adr-029.md)
- [2026-12-26: PLAN-028: ADR-028 (environments and database labels) lands as S106, S107 and S108, labels first](decisions/2026-12-26-plan-028-adr-028.md)
- [2026-12-26: PLAN-027: ADR-027 (encrypted connections, outage alert) lands as S103 and S104, alerts first](decisions/2026-12-26-plan-027-adr-027.md)
- [2026-12-26: PLAN-026: ADR-026 (apps platform) lands as two spikes, then S96 to S99, with S94 after S97](decisions/2026-12-26-plan-026-adr-026.md)
- [2026-12-26: PLAN-025: ADR-025 (app accounts and keys) lands as S20, S91 and S92, number formats first](decisions/2026-12-26-plan-025-adr-025.md)
- [2026-12-26: PLAN-023-A1: ADR-023-A1 (connections) lands as S93 and S94, after the apps platform is designed](decisions/2026-12-26-plan-023-a1-adr-023-a1.md)
- [2026-12-25: S71 (company sign-in, TICK-1640): turning on `sso_only` lets a company sign-in under way finish](decisions/2026-12-25-s71-sso-only-during-sign-in.md)
- [2026-12-25: S71 (company sign-in, TICK-1506): P17-14 becomes two tasks](decisions/2026-12-25-s71-p17-14-split.md)
- [2026-12-25: S71 (company sign-in, TICK-1506): what switching a customer company off covers](decisions/2026-12-25-s71-customer-company-switch.md)
- [2026-12-25: S71 (company sign-in, TICK-1506): a company's client secret is a file, not a database value](decisions/2026-12-25-s71-client-secrets-are-files.md)
- [2026-12-25: PLAN-024: ADR-024 (workflow builder and run view) lands as S89, S90, S87 and S88, run view first](decisions/2026-12-25-plan-024-adr-024.md)
- [2026-12-25: PLAN-019 takes in ADR-019-A2: finished and paused states replace the list of open states](decisions/2026-12-25-plan-019-a2.md)
- [2026-12-24: The CI `stack` job may take 60 minutes on GitHub's runners (TICK-1538)](decisions/2026-12-24-stack-job-60-minutes.md)
- [2026-12-24: S70 (outside users sign in, TICK-1536): all tenants share one mail queue](decisions/2026-12-24-s70-shared-mail-queue.md)
- [2026-12-21: S67 (suspend a tenant, TICK-1488): the index for a tenant's history is deferred](decisions/2026-12-21-s67-history-index-deferred.md)
- [2026-12-21: PLAN-019 follows ADR-019-A3: actions and routing rules on each record type, S79 merged into S80](decisions/2026-12-21-plan-019-a3.md)
- [2026-12-20: S55 (layout and access approval screens, TICK-1427): what is left out, and what is accepted](decisions/2026-12-20-s55-layout-and-approval-screens.md)
- [2026-12-20: PLAN-022 and PLAN-021 follow ADR-022-A1: the tenant fence covers background jobs only](decisions/2026-12-20-plan-022-adr-022-a1.md)
- [2026-12-20: P16-01 (TICK-1489) replaces S53's tenant state guard; S63 goes before S36](decisions/2026-12-20-p16-01-replaces-s53-state-guard.md)
- [2026-12-19: PLAN-022: ADR-022 (removing a tenant) lands as S64 (TICK-1481), after the fence spike, S67 and S75](decisions/2026-12-19-plan-022-adr-022.md)
- [2026-12-17: PLAN-012 takes in ADR-011-A1 (customer labels in addresses) without a new task](decisions/2026-12-17-plan-012-adr-011-a1.md)
- [2026-12-16: PLAN-021: ADR-021 (customer pods) starts with groundwork only: S36 with workflow positions, ADR-011-A1 and the load test](decisions/2026-12-16-plan-021-adr-021.md)
- [2026-12-16: PLAN-020: ADR-020 (512 Temporal history shards) lands as one task in Milestone 2, before the load test](decisions/2026-12-16-plan-020-adr-020.md)
- [2026-12-16: PLAN-019: typed links (S83, S84) are postponed; date starts, actions and rules go ahead](decisions/2026-12-16-plan-019-links-postponed.md)
- [2026-12-15: PLAN-019: ADR-019 (date starts, named actions, rules, typed links) lands as S77 to S84, phase 1 right after S53](decisions/2026-12-15-plan-019-adr-019.md)
- [2026-12-14: PLAN-011-E5: ADR-010-E5 (create forms send only set fields) lands as three tasks under TICK-1559](decisions/2026-12-14-plan-011-e5-adr-010-e5.md)
- [2026-12-12: PLAN-011-A7: ADR-010-A7 (write-field allow-list) lands as three tasks under TICK-1546](decisions/2026-12-12-plan-011-a7-adr-010-a7.md)
- [2026-12-11: S70 (outside users sign in, TICK-1505): registration, removed domains and the bot puzzle](decisions/2026-12-11-s70-registration-domains-puzzle.md)
- [2026-12-11: S49 (admin console, TICK-1372) runs alongside S76 and S51, a one-time exception to D-14-4](decisions/2026-12-11-s49-alongside-s76.md)
- [2026-12-11: PLAN-018: ADR-018 (cancelling a failed customer setup) lands as S75 (TICK-1521), after S67](decisions/2026-12-11-plan-018-adr-018.md)
- [2026-12-11: PLAN-017: ADR-017 (outside users) lands as S68 to S74 (TICK-1503 to TICK-1509)](decisions/2026-12-11-plan-017-adr-017.md)
- [2026-12-11: PLAN-016: ADR-016 lands as S63 (list, TICK-1480), S67 (suspend, TICK-1488) and S65 (web screens, TICK-1482), after S53](decisions/2026-12-11-plan-016-adr-016.md)
- [2026-12-11: PLAN-014-A2: ADR-013-A2 (the No group queue) lands as S76 (TICK-1530)](decisions/2026-12-11-plan-014-a2-adr-013-a2.md)
- [2026-12-10: PLAN-015 gains S61, an admin screen for ticket categories (TICK-1471), and the v1 widget draws category fields in S60](decisions/2026-12-10-plan-015-product-review.md)
- [2026-12-10: PLAN-015: ADR-015 lands as S59 (server, TICK-1460) after S50, then S60 (forms, TICK-1456) after S48](decisions/2026-12-10-plan-015-adr-015.md)
- [2026-12-09: S46, `EnsureHostClient` refuses a host client without PKCE S256 instead of setting it; `tools/realm-upgrade` reconciles it (ADR-013 D3 drift, owner Solution Architect)](decisions/2026-12-09-s46-ensurehostclient-drift.md)
- [2026-12-09: PLAN-014-E1 drafted: ADR-013-E1 lands as one backend task (TICK-1393) inside S46, after PR #1175](decisions/2026-12-09-plan-014-e1-adr-013-e1.md)
- [2026-12-09: PLAN-014-A1 drafted: ADR-013-A1 lands as one task (TICK-1451) in a new story S58 (TICK-1450) after S46 merges](decisions/2026-12-09-plan-014-a1-adr-013-a1.md)
- [2026-12-09: PLAN-013-A1 drafted: ADR-012-A1 and ADR-014 land as SP-T2 now, then S53 (two-person approval and dry run, after S50), S54 (layout API), S55 (console), S56 (AI drafters, after S37 and S40)](decisions/2026-12-09-plan-013-a1-adr-012-a1-adr-014.md)
- [2026-12-09: PLAN-008-A2 drafted: ADR-007-A2 and ADR-010-A6 land as tokens inside S47, then S50 (API), then S51 (widget v2) beside S52 (branded portal)](decisions/2026-12-09-plan-008-a2-adr-007-a2.md)
- [2026-12-08: PLAN-014 drafted: ADR-013 lands as four serial stories, S46 console foundation (spikes S2 and S1 first), S47 portal, S48 workspace, S49 admin](decisions/2026-12-08-plan-014-adr-013.md)
- [2026-12-08: PLAN-013 drafted: ADR-012 lands as spikes SP-0/SP-3/SP-6/SP-1, then milestone 1 (S36 signal sequence in its own release, S37 to S40 walking skeleton); phases 2 and 3 parked](decisions/2026-12-08-plan-013-adr-012.md)
- [2026-12-08: PLAN-012 drafted: ADR-011 lands as spike S1 and the verify library now, S34 (webhooks) after Epic 17, S35 (email) after Q1 and spike S3](decisions/2026-12-08-plan-012-adr-011.md)
- [2026-12-07: PLAN-011-A5 drafted: ADR-010-A5 lands as one backend task PR into main (TICK-1303), then TICK-1244's rerun in a CPU slot](decisions/2026-12-07-plan-011-a5-adr-010-a5.md)
- [2026-12-06: PLAN-007-A4 drafted: ADR-006-A4 lands in S21c as one store task (TICK-1298), then TICK-1099's two kit runs, then the handbook](decisions/2026-12-06-plan-007-a4-adr-006-a4.md)
- [2026-12-05: S24, `/me` does not show the principal's kind; AC1 is checked in the database (spec drift, owner Solution Architect)](decisions/2026-12-05-s24-me-has-no-kind.md)
- [2026-12-04: TICK-817, the audit read API does not return `via_client_id` or `envelope_version` yet; S23 AC4 is checked through the export](decisions/2026-12-04-tick-817-audit-read-api-via-client-id-deferred.md)
- [2026-12-04: TICK-815, the GET of an embedding client is audited as config / read, on a 200 only](decisions/2026-12-04-tick-815-get-audit-config-read.md)
- [2026-12-04: PLAN-005-A3, ADR-004-A3 delivered as two S23 tasks and a new story S33](decisions/2026-12-04-plan-005-a3-platform-audit-sink.md)
- [2026-12-02: TICK-1242, a workflow type already on `main` whose command sequence changes needs a `workflow.GetVersion` gate and a test of the old branch](decisions/2026-12-02-tick-1242-workflow-versioning-rule.md)
- [2026-12-02: TICK-1002, the 0.25% `in` no-ACL miss (156.9 ms) is recorded, not re-budgeted; the request path is tuned under TICK-1245](decisions/2026-12-02-tick-1002-025pct-in-miss.md)
- [2026-12-02: D-3-30 to D-3-33, S12 contract: work notes are the ACL op `internal`; comments and links never change the record](decisions/2026-12-02-d-3-30-s12-interface-contract.md)
- [2026-11-28: PLAN-007-A3 drafted: ADR-006-A3 lands as new story S21d after spikes SP-4 and T9 and one erratum; S22/S29 reworks move into S21d; TICK-1203 cancelled](decisions/2026-11-28-plan-007-a3-adr-006-a3.md)
- [2026-11-27: TICK-1154, vulncheck required on `main`, ADR-001-E4 FU2](decisions/2026-11-27-tick-1154-vulncheck-required-on-main.md)
- [2026-11-27: PLAN-001-A7 drafted: ADR-001-A7 lands as seven task PRs into main; S4 gates them; PR #950 closed unmerged](decisions/2026-11-27-plan-001-a7-adr-001-a7.md)
- [2026-11-26: TICK-1146, until ADR-001-E4 lands, a merge into `main` or a story branch is checked against each required job's last executed result, not the merge button](decisions/2026-11-26-tick-1146-interim-merge-rule.md)
- [2026-11-26: S29, the backfill outbox payload holds UUIDs only, and publish inserts the job row as `nava_app` (D-10-10, D-10-11)](decisions/2026-11-26-s29-outbox-payload-and-publish-job-row.md)
- [2026-11-26: S22 and S29 ship together in two days on one branch; 14 tasks fold into 6, and no p95 gate, spike or bench is in scope](decisions/2026-11-26-s22-s29-two-day-consolidation.md)
- [2026-11-26: S22 P7-12, the JSONB data-filter scan and the 2 s data-filter timeout are retired; this supersedes the data-filter half of D25](decisions/2026-11-26-s22-retire-jsonb-scan-and-data-filter-timeout.md)
- [2026-11-26: S21 ships without the 350 ms p95 for the ≥ 40% band under a row ACL; the target moves to S21c (`AR-S21-01`)](decisions/2026-11-26-s21-40pct-acl-latency-split.md)
- [2026-11-26: PLAN-011-A4 drafted: ADR-010-A4 lands as one core-dev task PR into main after TICK-1104 and before S21; TICK-1105 and TICK-1106 are extended](decisions/2026-11-26-plan-011-a4-adr-010-a4.md)
- [2026-11-25: TICK-1128, CI pulls OpenObserve by one digest from ECR Public, then Docker Hub; our own copy is deferred (`AR-TICK-1128-01`)](decisions/2026-11-25-tick-1128-openobserve-two-registries.md)
- [2026-11-25: TICK-1113, group sync leaves out a user only after two 404s; a 404 that is not from Keycloak is a follow-up (`AR-TICK-1113-01`)](decisions/2026-11-25-tick-1113-group-sync-404.md)
- [2026-11-25: S31, the probe load of one list is deferred with a trigger (`AR-S31-05`)](decisions/2026-11-25-s31-probe-load-deferred.md)
- [2026-11-25: S19 starts after S21 and S12 merge into `main` (order S21, then S12, then S19)](decisions/2026-11-25-s19-after-s21-and-s12.md)
- [2026-11-22: S31, `groupsync_org_subtree_max` has no tenant label; the tenant is named in the 8,000+ warning log line](decisions/2026-11-22-s31-subtree-metric-no-tenant-label.md)
- [2026-11-22: S31, region-list latency inside one tenant shows the page shape (accepted, `AR-TICK-1040-01`)](decisions/2026-11-22-s31-region-list-latency-bit.md)
- [2026-11-22: PLAN-011-A3 drafted: ADR-010-A3 lands after S31 as standalone task PRs into main; one core-dev task, the TICK-1037 rerun as a new issue, and its own handbook task](decisions/2026-11-22-plan-011-a3-adr-010-a3.md)
- [2026-11-22: PLAN-007-E2 drafted: PR #827 ships at 140 ms provisional; E2 lands in S21 as three tasks; 170 ms ships only on a (3e) PASS](decisions/2026-11-22-plan-007-e2-adr-006-e2.md)
- [2026-11-21: S32, the missing-policy audit entry stores only a hash of the name; adding the name is a product follow-up](decisions/2026-11-21-s32-policy-ref-audit-hash-only.md)
- [2026-11-21: S32 has no stack CI case; the fresh-stack acceptance kit is the gate](decisions/2026-11-21-s32-no-stack-ci-case.md)
- [2026-11-21: PLAN-011-A2 drafted: ADR-010-A2 lands inside S31; N-hat is a new table plus a nava-worker refresh job; groupsync alerts at 10,111 live units and never refuses](decisions/2026-11-21-plan-011-a2-adr-010-a2.md)
- [2026-11-21: PLAN-007-A2 drafted: ADR-006-A2 lands inside S21 as eight tasks; the A2-8 gate stacks into the compiler PR's branch; PR #796 closed](decisions/2026-11-21-plan-007-a2-adr-006-a2.md)
- [2026-11-20: S30, a format-1 rule id that is not a valid name is renamed when published; no legacy_id is stored](decisions/2026-11-20-s30-format1-rule-names-renamed-on-publish.md)
- [2026-11-20: PLAN-007-A1 drafted: ADR-006-A1's watch and spikes land as S21b after S21 merges; A1-6 waits for the R-a trigger](decisions/2026-11-20-plan-007-a1-adr-006-a1.md)
- [2026-11-19: PLAN-011 folds ADR-010-A1 into S30's existing tasks; no separate plan](decisions/2026-11-19-plan-011-folds-adr-010-a1.md)
- [2026-11-15: TICK-961, Go 1.27 upgrade ships the toolchain, UUIDv7 ids and strict JSON decode; the stdlib `uuid` move is cut to its own story](decisions/2026-11-15-tick-961-go-1-27-upgrade.md)
- [2026-11-15: PLAN-011 drafted: ADR-010 lands as SP-1 and SP-2 now, S30 (composition) after TICK-900, then S31 (regions) and S32 (workflow references)](decisions/2026-11-15-plan-011-adr-010.md)
- [2026-11-15: PLAN-010 drafted: ADR-009 lands as one story, S29, after S21 and S22 merge; OQ-4 retry deferred](decisions/2026-11-15-plan-010-adr-009.md)
- [2026-11-15: PLAN-009 drafted: ADR-008 lands as S27 (CI gates) now, S28 (X1a timed run) after S11b, and an X4 cost model](decisions/2026-11-15-plan-009-adr-008.md)
- [2026-11-15: Epic 04 gap list: backfill and cross-version reads go to an RFC; references and i18n parked with triggers](decisions/2026-11-15-epic-04-gap-list-routing.md)
- [2026-11-14: TICK-673 review risks: mode-only If-Match is fixed in S18; the C13 republish-report filter is an accepted risk until per-type rights exist](decisions/2026-11-14-tick-673-review-risks.md)
- [Counter rows for recurring keys keep `period_end` NULL and are never purged (S18)](decisions/2026-11-14-recurring-counter-rows-never-purged.md)
- [2026-11-14: PLAN-008 drafted: ADR-007 lands as four spikes, then S25 (SDK) now, S23 (gate) after S18 and S22, S26 (widget), S24 (M2M)](decisions/2026-11-14-plan-008-adr-007.md)
- [2026-11-14: PLAN-008 absorbs ADR-007-A1 without a new story; two new S23 tasks](decisions/2026-11-14-plan-008-adr-007-a1.md)
- [2026-11-14: PLAN-005-E9 drafted: the number_space_exhausted audit row lands in four S18 tasks](decisions/2026-11-14-plan-005-e9.md)
- [2026-11-13: TICK-712, the worker reads `groups` through a column grant (TICK-782), not a pipeline-side fork](decisions/2026-11-13-tick-712-worker-groups-column-grant.md)
- [2026-11-12: PLAN-007 drafted: ADR-006 lands as S21 then S22 after S17 and S11b; S18 waits for S22](decisions/2026-11-12-plan-007-adr-006.md)
- [2026-11-12: product handbook in docs/handbook/ (TICK-718)](decisions/2026-11-12-handbook.md)
- [2026-11-11: D-3-29, S11b contract: causation is copied durably into workflow_cause, and the waiting state is tracked on workflow_ref](decisions/2026-11-11-d-3-29-s11b-interface-contract.md)
- [2026-11-10: TICK-660 ships the numbering_mode API only; the type admin UI control is deferred](decisions/2026-11-10-tick-660-numbering-mode-ui-deferred.md)
- [2026-11-10: the `filter[state]=new` miss reopens the list-shape work as one index task](decisions/2026-11-10-state-filter-index.md)
- [2026-11-10: PLAN-006 drafted: ADR-005 lands in Milestone 2 as S17, S18, S19 after S10; M3 one release after the expand](decisions/2026-11-10-plan-006-adr-005.md)
- [2026-11-10: D-3-9, each type chooses gaps (default) or gapless numbering; gaps are never reclaimed](decisions/2026-11-10-d-3-9-numbers-may-have-gaps.md)
- [2026-11-09: TICK-638: every pull request into a story branch runs the full suite on open; skipped is not green](decisions/2026-11-09-full-suite-on-story-branch-prs.md)
- [2026-11-09: D25, the list `total` is capped at 1,000 and a data-filter list has a 2 s timeout; the index and shape work for the P3-36 misses is deferred](decisions/2026-11-09-d25-list-total-cap-and-data-filter-timeout.md)
- [2026-11-09: D-3-28, S10 contract amendment A3: ACL audit entries get the subject acl_policy; the default incident ACL lets a requester raise its own incident; a non-object PUT body is 400](decisions/2026-11-09-d-3-28-acl-audit-subject-default-acl-body-shape.md)
- [2026-11-09: D-3-27, the stack seed publishes a temporary allow-all ACL until P3-35](decisions/2026-11-09-d-3-27-stack-seed-allow-all-acl.md)
- [2026-11-09: D-3-26, S10 contract amendment A1: CanWrite takes the transaction and the record rows; only four system sources skip it](decisions/2026-11-09-d-3-26-authorizer-a1.md)
- [2026-11-07: TICK-594: guarderrtype covers the audit.seal message; cause and details stay runtime-checked; a seal type held in a variable is deferred](decisions/2026-11-07-tick-594-seal-guard-lint-scope.md)
- [2026-11-07: PLAN-005-E7 drafted: ADR-004-E7 lands as two tasks in S15; S15 acceptance waits for them](decisions/2026-11-07-plan-005-e7-adr-004-e7.md)
- [2026-11-05: C5 amended: WithDelay option (P5-34a) and EnqueueReseed with reseed dedupe key (P5-35)](decisions/2026-11-05-c5-withdelay-and-enqueuereseed.md)
- [2026-11-04: TICK-559 / D-A1-6: rule 1 exempts four test files by exact path and finding kind](decisions/2026-11-04-tick-559-rule1-test-exemptions.md)
- [2026-11-04: PLAN-005-E5 approved: ADR-004-E5 lands as seven tasks in S14; step (ii) waits for the tombstoning sync; P5-13c attaches last](decisions/2026-11-04-plan-005-e5-adr-004-e5.md)
- [2026-11-04: PLAN-005-A1 drafted: ADR-004-A1 lands as three tasks in S14; role, revoke and pool ship as one PR; the masker fails closed first](decisions/2026-11-04-plan-005-a1-adr-004-a1.md)
- [2026-11-04: P5-17 drops audit_log_v0 in the same PR as the reader; reads fail between deploy and migrate](decisions/2026-11-04-p5-17-drop-v0-with-the-reader.md)
- [2026-11-04: E5 step (ii) lands with an ACCESS EXCLUSIVE lock and no RESTRICT index; task PRs on a story branch must be green against its head](decisions/2026-11-04-e5-step-ii-lock-index-branch-collisions.md)
- [2026-11-04: D-5-14, the records commit-check attach is held for TICK-529; the history gap until P5-17 is accepted](decisions/2026-11-04-d-5-14-records-attach-held.md)
- [2026-11-04 — CI on task branches only via PR + `ci:run` label; push trigger on `TICK-**` removed (reverses the accepted cost of TICK-289)](decisions/2026-11-04-ci-run-label.md)
- [2026-11-03: S8 schemas mark secrets only on top-level properties; the R6 check reads the whole schema](decisions/2026-11-03-secret-markers-top-level-only.md)
- [2026-11-03: PLAN-005-E3 drafted: ADR-004-E3 lands as two postgres-dev tasks in S14; the clause ships as a new migration; TICK-452 waits on both](decisions/2026-11-03-plan-005-e3-adr-004-e3.md)
- [2026-11-02: PLAN-005 groomed: 30 tasks, D-3-13 revised, `diff_truncated` inside the hash, v0 dropped in P5-17](decisions/2026-11-02-plan-005-grooming.md)
- [2026-11-02: PLAN-005 approved; S14 and S15 move S10 to S12 back about 4 to 5 weeks](decisions/2026-11-02-plan-005-approved.md)
- [2026-11-02: PLAN-005 drafted: ADR-004 lands as four stories; S14 goes before S10; the idempotency key leaves the audit log](decisions/2026-11-02-plan-005-adr-004.md)
- [2026-11-01: PLAN-004 approved: ADR-003 lands as two qa tasks inside S11a; the manifest-creating PR is human-merged](decisions/2026-11-01-plan-004-adr-003.md)
- [2026-11-01: D-3-13 amended: an interpreter start uses the existing outbox start key `nava.interpreter:<outbox_id>`](decisions/2026-11-01-interpreter-start-target-key.md)
- [2026-11-01: agents accept and merge stories and ADRs; `MergePr` retired](decisions/2026-11-01-agent-only-story-and-adr-acceptance.md)
- [2026-10-31: PLAN-003 drafted: records path in two lanes; four task-text defects fixed before grooming](decisions/2026-10-31-plan-003-records-path.md)
- [2026-10-31: PLAN-003 groomed twice (TICK-360, TICK-363); #293 kept, #294 closed; step ids are random v4; I9 ruling open with the CTO](decisions/2026-10-31-plan-003-grooming.md)
- [2026-10-31: PLAN-003 approved; golang-zod not adopted](decisions/2026-10-31-plan-003-approved-zod.md)
- [2026-10-28: shared tables are append-safe: story-prefixed ids, `merge=union`, one file per decision](decisions/2026-10-28-append-safe-shared-tables.md)

<!-- docindex:end -->

## 2026-10-28: migration order is checked against `main`, not the pull request's base
- **Decided by:** the Technical Lead on TICK-309, after PR #244 (TICK-281/TICK-284) went red only on `TestNewMigrationsLaterThanBase`.
- **Decision:** every pull request, including one into a story branch, checks its migrations against `origin/main`. A migration is new when `main` does not have it, and it must be later than `main`'s newest version. The ci `unit` job sets `BASE=origin/main` for every event, no longer `github.base_ref`. The invariant (TICK-299) protects databases that applied shipped migrations, and only `main` ships.
- **Allowed:** a story renumbers its own unshipped migrations (S5: `00008`–`00010` → `00010`–`00012`).
- **Accepted risk:** a long-lived database built from a story branch must be rebuilt after the story renumbers its migrations.
- **Unchanged:** `ci-stages`, `review-paths` and `check-openapi` still diff against the pull request's base.
- **Dissent:** none.

## 2026-10-28: Merge safety: `main` is protected and tested after every merge; shared files are split
- **Decided by:** the Technical Lead on TICK-288 (`docs/delivery/merge-safety.md`), at the request of vknavaladi after S5 (PR #221) and S7 (PR #223) broke on late merges of `main`.
- **Decision:**
  - D1: `main` gets branch protection. Every `ci.yml` job is required, the branch must be up to date, and direct pushes are blocked. The owner applies it.
  - D2: `ci.yml` runs on `push` to `main` and `TICK-*`, and a red `main` opens a P0 issue (TICK-289).
  - D3: new migrations use timestamp versions, and `task test` fails on a duplicate or malformed version (TICK-290).
  - D4–D7: `Makefile`, `api/openapi.yaml`, the shared doc tables and the stack tests are split so each story adds new files (TICK-293 to TICK-296).
  - D8: the Technical Lead merges `main` into every open story branch after each merge to `main`.
  - D9: a test checks that every token-validating service trusts the pinned issuer (TICK-291), and every landed story suite runs on `main` (TICK-292).
  - Review standard: a PR merges only if it is green against the current tip of its base branch.
- **Sequencing:** D1, TICK-289, TICK-290 and TICK-291 start now and do not touch `Makefile`. The splits wait for TICK-47 and TICK-49 to land, so that the split itself does not conflict with them.
- **Supersedes:** the 2026-10-25 "no run on push to main" decision (its accepted trade-off is what let S5 and S7 break unseen; vknavaladi approved the change on TICK-288), and the 2026-10-26 deferral of branch protection on `main` (TICK-231 entry). Pull requests keep the change-based job selection. Story branches stay unprotected.
- **Applied (2026-10-28):** protection is on `main` (the eight `ci.yml` jobs are required, the branch must be up to date, admins are included, no force pushes); the Technical Lead applied it with the owner's go-ahead on TICK-288. A new `ci.yml` job must be added to the required list in the same PR.
- **Deferred:**
  - Merge queue. Trigger: more than three PRs a day waiting on rebases.
  - One file per entry for `todo.md` and `accepted-risks.md`. Trigger: a union merge produces a malformed table.
- **Dissent:** none.

## 2026-10-28: PLAN-002-E1 implements ADR-002-E1 as one task, TICK-302, under S5
- **Decided by:** the Technical Lead on TICK-301 (`docs/delivery/plan-adr-002-e1.md`).
- **Decision:** ADR-002-E1 ships as TICK-302 (`qa`, reviewed by the Security & Multi-Tenancy Reviewer). It waits in `backlog` until nava signs TICK-272. It targets the S5 story branch, because the `api.go` exclusion exists only there, so `main` never carries R-b. TICK-302, TICK-298 and TICK-300 all edit `internal/server/api.go`; whichever merges second rebases. `docs/security/accepted-risks.md` stays with PR #225, which adds AR-039.
- **Fallback:** if TICK-272 is still unsigned when every other S5 task is `done`, TICK-302 leaves S5 and targets `main` after S5 merges, so S5 acceptance is not held up.
- **Deferred:** the `navalint` `grouppaths` analyzer (R-e). Trigger: a second `forbidigo` waiver is needed, or the directive line is moved once. Owner: the Solution Architect.
- **Dissent:** none.

## 2026-10-27: a principal who leaves the directory is tombstoned, not deleted
- **Decided by:** the Postgres & Data Modeling Specialist on TICK-220, on QA finding 2 of the T25 review (`docs/reviews/tick-78-groupsync-worker.md`, PR #121).
- **Decision:** option 1, soft-delete. `principals.deleted_at` (migrations `00010_principal_tombstone.sql` and `00011_principal_tombstone_validate.sql`) marks a principal removed from the Keycloak directory. `CHECK (deleted_at IS NULL OR NOT enabled)` makes every tombstone disabled, so the resolver's existing `enabled` test refuses it with no new read. Group sync tombstones the principal (`enabled = false, deleted_at = now()`) and removes its memberships. It no longer deletes the row. A user who comes back keeps the same row and id, and sync clears `deleted_at`.
- **Reason:**
  - The tables coming next point at people: ticket reporter and assignee, comment author, audit actor. With option 2 they would need `CASCADE`, which deletes a ticket when its reporter leaves, or `SET NULL`, which erases who did what. Both are wrong for a ticketing system. With a tombstone they keep the default `NO ACTION` and the history stays intact.
  - It is cheaper to reverse. Turning tombstones into hard deletes later is one `DELETE`. Rebuilding authorship after `SET NULL` cannot be done.
  - Cost (`docs/data/principal-tombstone.md`, 519,000 principals, PostgreSQL 16.10):
    - The migration holds ACCESS EXCLUSIVE for about 5 ms. The CHECK is validated in a separate migration that blocks nothing (86 to 172 ms).
    - Removing 1,000 users from a 50,000-user tenant takes 90.1 ms as a tombstone, against 95.8 ms for a hard delete.
    - A tombstone stays in the table, about 330 bytes with its index entries. No new index.
- **Rejected:** option 2. A lint cannot tell an explicit `NO ACTION` from the default (`pg_constraint` stores both as `a`), and every allowed action loses ticket data.
- **Contract (expand, then contract):**
  1. This change: the column, the CHECK (validated in its own migration), and `deleted_at` in `nava_groupsync`'s `UPDATE` grant. Sync is unchanged and still correct.
  2. A Senior Software Engineer task, filed from TICK-220: `applyPrincipals` tombstones instead of deleting. Its test is a table with a `NO ACTION` foreign key to `principals`, and sync still commits when that user leaves.
  3. In the same PR as step 2: revoke `DELETE` on `principals` from `nava_groupsync` and drop `principals_delete`. Sync can then no longer hard-delete, even by mistake. `TestT16DeletesCascadeWithinTenant` and the cross-tenant `DELETE` probe in `TestT16TenantRowsInvisible` move to the tombstone.
- **Rule for new tables:** a foreign key to `principals` keeps the default `NO ACTION`. Readers that list people filter `deleted_at IS NULL`. Readers that show history do not.
- **Open, same hazard:** `applyGroups` and `applyOrgUnits` also hard-delete. Today nothing outside the identity tables references `groups` or `org_units`. Trigger: the first such foreign key, for example a ticket queue that points at a group. Give that table the same tombstone first.
- **Deferred:** erasing a departed user's personal data (`email`) from the tombstone. Trigger: a right-to-erasure requirement, or a tenant asking for it.
- **Dissent:** none.

## 2026-10-27: PLAN-002 implements ADR-002 as one task, TICK-268
- **Decided by:** the Technical Lead on TICK-270 (`docs/delivery/plan-adr-002.md`).
- **Decision:** ADR-002 ships as TICK-268 (`backend-dev`, under S5). It restarts from the story branch, because commit `62d604e` changed `groups` itself and is not the design. The S5 explainer's section 10 moves from TICK-268 to the acceptance kit (PR #187), so no two open PRs share that file. AC5's new entry in `registry.go` needs CTO sign-off, which ADR §6 did not list; the implementer asks for it on TICK-268. TICK-268 and TICK-265 both touch `groupsync/apply.go` and run in parallel; whichever merges second rebases.
- **Deferred:** the ACL-compiler test (TODO-013). Trigger: the first I5 ACL compiler PR.
- **Dissent:** none.

## 2026-10-26: agents merge task PRs and close tasks; stories and ADRs stay with the human
- **Decided by:** vknavaladi (workspace merge and close policy), recorded by the Technical Lead on TICK-243.
- **Decision:**
  - **Tasks and subtasks** (anything that is not a story task or an ADR): once the reviewer's `VERDICT: APPROVE` is in, CI is green and the acceptance criteria are met, the reviewer or implementer merges the task PR into the story branch and sets the task `done`.
  - **Story tasks and story → `main` PRs** (superseded on 2026-11-01 by TICK-402: the Technical Lead accepts and merges; `MergePr` retired): agents never merge or close them. Add the `MergePr` label to the issue and the PR; the human merges after replying `ACCEPTED`.
  - **ADRs, amendments and errata** (superseded on 2026-11-01 by TICK-402: the Solution Architect accepts and merges; `MergePr` retired): agents never merge or close them. Add `MergePr` after the human's sign-off; the human merges. The ADR still needs its `.md` and self-contained `.html` under `docs/adr/`.
- **Supersedes:** any earlier "never merge the PR yourself" or "only the human sets a task `done`" instruction for task PRs.
- **Dissent:** none.

## 2026-10-26: Task PRs target story branches; branches are named `TICK-<no>/<description>`
- **Decided by:** nava (human), on TICK-231. Written up by the Technical Lead in `docs/delivery/branching-strategy.md`.
- **Decision:** the flow is task branch → story branch → `main`. Story branches start from `main` and the owner merges them after acceptance. Task PRs never target `main`.
- **Technical Lead calls:**
  - Open PRs #116, #126, #129 and #130 were retargeted to their story branches. Their `agent/...` head names stay, because renaming a PR's head branch closes the PR on GitHub.
  - Who merges is settled by the TICK-243 entry above: agents merge task PRs into story branches, and the owner merges story → `main` PRs and ADRs (superseded on 2026-11-01 by TICK-402: the Technical Lead merges story PRs, the Solution Architect merges ADRs).
  - TICK-231 itself has no story, so it targets `main`.
- **Addendum (owner, same day):** stories must not share files. A dependent story waits in `backlog` until the story it depends on has merged into `main`. A story → `main` PR needs: `main` merged into the story branch, a full CI re-run, a whole-diff review by the Principal Software Engineer (plus Security when tenant data, auth or ACLs are touched), QA's green CI and acceptance kit, and the list of files it changes.
- **Deferred:**
  - Branch protection on `main` and on story branches. Today nothing is protected. Owner: the CTO with the Quality, Testing & CI Advisor (TICK-232). The owner applies the settings.
  - Deleting about 60 legacy branches. Trigger: the owner approves the cleanup.
- **Dissent:** none.

## 2026-10-25: T27k classifies every id-shaped request field by a rule; the Authorizer gains D9h and closes D9g and D9c gaps
- **Decided by:** the Technical Lead on TICK-133 (PR #102), answering the Principal Software Engineer's three questions.
- **Decision:** T27k: no inert class; link and child-failure workflow ids get prefix rules; failure `workflow_type.name` classed not-id; D9g also applies to poll heartbeats; D9c pins Kind. Decided by the Technical Lead, 2026-10-25, per the ADR-001-A2 Annex A.2 statement.
  - **D9h-links:** every link on a relay start, signal-with-start or signal, or a core cancel (including `completion_callbacks[].links[]`), is a workflow event link whose workflow id has a `t:<tenant>:` prefix.
  - **D9h-failures:** every `ChildWorkflowExecutionFailureInfo` workflow id along a failure's whole `cause` chain has the prefix. This covers worker task failures, query failures, `FailWorkflowExecution`, `RecordMarker` and continue-as-new command failures, query results and the relay's `continued_failure`. It also covers update protocol `messages` on `RespondWorkflowTaskCompleted` and `RespondWorkflowTaskFailed` (`Rejection.failure`, `Response.outcome.failure`). A message body that is not an update `Acceptance`, `Rejection` or `Response`, or that does not decode, is denied, and the drift golden expands those three bodies of the `google.protobuf.Any` (Technical Lead review of PR #102). On worker task-token paths the child id must carry the task's own tenant, as E1's `checkTarget` requires, and another tenant's id is `command_cross_tenant`. The relay's start and `RespondQueryTaskCompleted` stay prefix-only. In the golden, `links[].batch_job.job_id` is classed `D9h-links: variant denied` (Security findings 2 and 3, ruled by the Technical Lead).
- **Supersedes:** TICK-133's contract wording "workflow type". A child failure's `workflow_type.name` is failure data, not an id or queue.
- **Revisit if:** a legitimate path carries an unprefixed id in a link or child failure. That is an ADR erratum for the Solution Architect, not a new class.
- **Deferred (Security re-review, Low):** relay and core `links`, and the relay's `continued_failure`, stay prefix-only. They are not bound to the tenant of the request's own workflow id. **Trigger:** the relay forwards links or failures that a client supplied. Then bind them to the request's tenant, which `checkStartRequest` and `requestIDDenial` already hold. Owner: Security & Multi-Tenancy Reviewer.
- **Dissent:** none.

## 2026-10-25: PLAN-001-E3 narrows nava_onboard's SELECT on tenants to a column list; E3's T21 condition joins T21
- **Decided by:** the Technical Lead on TICK-178 (`docs/delivery/plan-adr-001-e3.md`), after nava approved ADR-001-E3 on TICK-170.
- **Decision 1 (D-E3-2):** `db/grants.yaml` gives `nava_onboard` `SELECT [id, state, onboarding_request_hash, created_at]` on `tenants` instead of `SELECT: []` (T09d, TICK-180). Today nothing changes. A column added later isn't readable until it's granted on purpose. That closes RS8's "tenants gains a column" trigger by construction. Rejected: a tripwire test that fails on a new column. It fails open, because it depends on someone reading the failure.
- **Decision 2 (D-E3-3):** T21 (TICK-81) gains two acceptance tests from E3's condition: the onboarding tenant id is derived on the server, and a replayed Idempotency-Key from another operator sees 0 rows. Security reviews T21.
- **Decision 3 (D-E3-1):** PR #85 lands as T09c (TICK-179), owned by its author and reviewed by the Postgres & Data Modeling Specialist.
- **Precondition (D-E3-4):** PR #84 conflicts with `main`, where PR #87 took AR-026..028. RS8 is renumbered to the next free id before PR #84 merges. Owner: the Solution Architect.
- **Dissent:** none.

## 2026-10-25: T30a anchors the relay's max redelivery age on `created_at`
- **Decided by:** the Technical Lead on TICK-74 (PR #87), option (a) of the Principal Software Engineer's question.
- **Decision:** the 24 h max redelivery age (D-P8) is measured from `outbox.created_at`, not from the first attempt as D-P8 and ADR-001 A.2 say. `outbox` has no first-attempt column, and `nava_relay` cannot reconstruct one. `created_at` is never later than the first attempt, so redelivery stays inside the worker's 48 h signal window. No migration.
  - **Where it applies:** `Backoff` marks a failed row dead once it is 24 h old. `Claim` marks a row dead instead of claiming it when the row was attempted before (`attempts > 0`, its lease or backoff over) and is 24 h old. That covers a crash between dispatch and `MarkDispatched`, which never reaches `Backoff`. Without it the row would be redelivered past 48 h and could start a second workflow.
  - A row with no attempts is never marked dead.
- **Accepted cost:** a row that waited a long time before its first attempt (behind a backing-off head, or through a relay outage) gets fewer than 24 h of retries.
  - **Revisit if:** T33 or the operators see rows marked dead after fewer than 3 attempts. Then do option (b): a `first_attempt_at` column, owned by the Postgres & Data Modeling Specialist.
- **Accepted deferrals:**
  - A leased head is not backing off, so its available successors can fill its tenant's 200-row scan window until it settles. **Revisit if:** T33's flood test shows it.
  - A poll has no limit on tenants. **Revisit if:** T33 shows poll latency growing with the tenant count.
- **Accepted risks:** AR-026 (short retry window), AR-027 (successors behind a leased head) and AR-028 (no tenant limit per poll), all 🟡 Low, in `docs/security/accepted-risks.md`.
- **Dissent:** none.

## 2026-10-25: T29 carries the trace context through the outbox; signal name is `outbox.kind`
- **Decided by:** the Principal Software Engineer on TICK-70, the decision the TICK-93 audit asked for before coding. Resolves the TICK-89 deferral "trace continuity across the outbox" (trigger: T29 and T30a start).
- **Decision 1 (adopt, no migration):** `outbox.Enqueue` stores the W3C `traceparent` of the caller's span in the existing nullable `outbox.trace_context` column (T09, ADR-001 A.3). `nava_relay` already has `SELECT` on it in `db/grants.yaml`, so no migration and no grant change. NULL when the caller has no valid span.
  - **Only `traceparent` crosses.** `tracestate` is dropped (vendor-defined, free text), and baggage never crosses: the producer runs only `propagation.TraceContext{}` and keeps one key.
  - **Relay (T30a, T30b):** extracts it with `propagation.TraceContext{}` and starts the dispatch span as a **new root with a link** to it, never as its child, matching the edge rule of 2026-10-16.
- **Decision 2:** the pinned `Entry` has `Kind` and the target's kind or signal name, but `outbox` has no signal-name or start/signal column. So `outbox.kind` is the Temporal name the relay dispatches to: the workflow type for a start (`Entry.Kind` must equal `TargetStart.Kind`) and the signal name for a signal (`Entry.Kind` must equal `TargetSignal.SignalName`). The relay tells a start from a signal by `target_key`: only a start row's `target_key` ends in its own id. Kinds match `^[a-z][a-z0-9._-]{0,99}$`, so `target_key` (`<kind>:<uuid>`) carries no PII (TICK-94 item 3, for T30b).
- **Also decided:** the payload check is code (`outbox.ValidatePayload`): a JSON object whose values are UUID strings or arrays of them. T32b's CI-7 schema reuses or replaces it.
- **Dissent:** none. The Technical Lead confirms Decision 2 in the PR review.

## 2026-10-25: T31 worker guards land as a library; worker binary, alert rule and query guards deferred
- **Decided by:** the Technical Lead on TICK-65 (PR #73, merged as `85a9202`; reviews TICK-158 and TICK-162), with the Security & Multi-Tenancy Reviewer's approval of `e29682b`.
- **Decision:** `internal/workerguard` enforces every ADR-001 A.2 worker guard, writes the `nava-tenant` header on outbound commands, and dedupes signals for 48 h across continue-as-new. The shared Temporal telemetry constructor is `telemetry.NewTemporal`. T31 landed first, so T30b (TICK-85) reuses it and `workerguard.ConfigureClient`.
- **Also decided:** the Security Reviewer's two Low findings were fixed in this PR, and the worker now rejects both:
  - `NavaTenantId` set through a key type other than Keyword;
  - a continue-as-new header rewritten after the early check.
  - **Reason:** the contract says these commands are "rejected in the worker", and the Authorizer denying them only leaves the task stuck. PR #75's adversarial tests stay as regression guards.
- **Deferred:**
  - The `cmd/nava-worker` binary, its compose service and the `NAVA_ADMIN_ADDR` admin listener (TICK-94 item 1), as TICK-159 (T31b). Trigger: released now; needed before T32b (TICK-86) runs the worker in the stack.
  - The alert rule on `nava.worker.guard.decisions{outcome!="allow"}`. Owner: TODO-004, next to AR-011 and AR-012.
  - Query guards. Queries are read-only, and the Authorizer gates who can query. Trigger: a query handler returns tenant data that is not from its own workflow.
- **Accepted risk:** AR-025 (Low): history paging and task-token APIs need a compromised worker process.
- **Dissent:** none.

## 2026-10-25: T13 purge windows are floored by the RLS policies; follow-ups split out
- **Decided by:** the Technical Lead on TICK-68 (T13, PR #51). The Principal Software Engineer and the Security & Multi-Tenancy Reviewer approved.
- **Contract clarification:** the three retention windows are still config values, but they can only be *longer* than the policy floors. The floors are 7 days dispatched / 30 days dead for `outbox`, 30 days for `workflow_ref`, and `expires_at` for `idempotency_keys`, all hard-coded in the `*_purge` policies (T09). `LoadPurge` rejects a shorter window at startup, because otherwise it would silently delete nothing. *Trigger:* a D23 change to any window needs a policy migration under the 10-entry allow-list, not just a config change.
- **Deferred to follow-up tasks, released after PR #51 merged:**
  - TICK-143: Dockerfile and compose service for `nava-purge`.
  - TICK-145: startup assertion that the role is `nava_purge` and neither `BYPASSRLS` nor superuser. This was the Security Reviewer's Low finding.
  - TICK-146: indexes for the purge predicates, or evidence from a measured plan that none are needed.
- **Not taken:** an exec-mode integration test, quieter shutdown logging, and a timestamp check in `CannotWidenItsReach`. All three were optional review notes.
## 2026-10-25: GitHub CI runs only the jobs a pull request needs; no run on push to main
- **Decided by:** nava (human), in chat with the Quality, Testing & CI Advisor. This settles TICK-153 D5, which was left to the Technical Lead.
- **Decision:** a new `changes` job runs `make ci-stages` (`tools/ci/cichanged`, the rules of `make ci-changed`), and `unit`, `temporal-server`, `integration` and the three stack jobs run only when the change needs their stage. `lint` always runs, and a change under `.github/workflows` runs every job. The `push: main` trigger is gone. A full run on any branch is a manual `workflow_dispatch` from the Actions tab.
- **Supersedes:** "the full run stays the gate" (`docs/quality/ci-pipeline.md`, TICK-153 D5).
- **Trade-off:** `main` is no longer re-checked after a merge, and a docs-only PR skips `govulncheck` in temporal-server (the root module's still runs in `lint`). A new advisory or a merge-order conflict now shows up on the next PR that needs the stage, or on a manual run.
- **Dissent:** none.

## 2026-10-24: T15 operator token through IdentityResolver; JWKS client without a telemetry accessor
- **Decided by:** the Technical Lead on TICK-150 (review of PR #56, T15 / TICK-63). The Security & Multi-Tenancy Reviewer approved the client deviation on TICK-63.
- **Erratum to the T15 contract:** "an operator token through `IdentityResolver` returns `ErrTenantUnresolved`" now holds only when the token also carries `aud=nava-api`. With only `aud=nava-operator-api` it returns `ErrInvalidToken`, because TICK-94 item 11 gives each verifier one audience. Both map to 401, so T20 is unchanged.
- **Deviation accepted (T04 carry-over):** no telemetry accessor for the JWKS `*http.Client`. jwx and httprc take any `Do` client, so the adapter passes `*telemetry.OutboundClient` through `routedClient`. No `*http.Client` leaves telemetry, there is no forbidigo exception, and URL redaction stays on.
- **Deferred:**
  - `jwks_uri` canonicalisation and same-origin redirects: TICK-152 (T15a), released when T15 merges.
  - The operator role must not be reachable through IdP mappers or default/composite roles: an acceptance criterion on TICK-151.
  - navalint `idpclaims` flags any `"organization"`/`"idp"` constant outside the adapter. Trigger: the first false positive in a domain package; then add a scoped exemption.
- **Dissent:** none.

## 2026-10-23: PLAN-001-A2 splits ADR-001-A2 delivery into three tasks; R-CORE gates the first nava-core Temporal call
- **Decided by:** the Technical Lead on TICK-130 (`docs/delivery/plan-adr-001-a2.md`). Approved by nava on TICK-130 (2026-10-23). ADR-001-A2 was approved by nava on TICK-129 (2026-10-23).
- **Decision:** the ADR's single `core-dev` acceptance becomes three PRs under S7 (TICK-49), each waiting for PR #38 to merge:
  - T27i (TICK-131): D9b+, D9d (both clauses), D9e, D9f and D9g. Un-skips F2-1 to F2-6.
  - T27j (TICK-132), in parallel: the D6-K row `frontend.enableTokenNamespaceEnforcement` must be `true`. Un-skips F2-3b.
  - T27k (TICK-133), after T27i: the CI-C request-field drift golden.
- **R-CORE gate:** R-CORE-1 and R-CORE-2 aren't a task, because no planned task makes `nava-core` call Temporal yet. The first task that does must carry both as acceptance tests, plus the single workflow-id constructor, with Security reviewing (RS6). *Trigger:* that task is planned (likely Epic 09, TICK-12). It may use T23's (TICK-58) sealed cursor for the opaque-token clause. Owner: Technical Lead.
- **No grooming meeting:** same reason as D-A1-6.
- **Dissent:** none.

## 2026-10-20: PLAN-001-A1 splits ADR-001-A1 delivery into D9 first, then the 1.29.7 upgrade
- **Decided by:** the Technical Lead on TICK-119 (`docs/delivery/plan-adr-001-a1.md`). Approved by nava on TICK-119 (2026-10-20).
- **Decision:** RFC-002 §9's single T27d PR becomes two PRs, merged in order:
  - T27e (TICK-120): the D9 workload allow-list on 1.28.4. It closes S1, which is live on every version.
  - T27f (TICK-121): server 1.29.7 / api 1.53.0, schema 1.18, the D6-K guard and the vulncheck gate.
  - CI-A to CI-I must all be green on T27f's PR. T27d (TICK-111) closes when T27f merges.
- **E4:** no 1.28.4 data needs keeping (M1 is dev-only and single-node). T27f still checks the upgrade in place, schema-before-binary, with an in-flight execution. *Trigger:* the first non-dev deployment needs a runbook, together with F1.
- **RS5:** accepted. Each new workflow type or task queue is a policy PR plus an image rebuild. *Trigger:* more than about one such change a week, or PLAN-002 Epic 09 needing a type per definition.
- **Deferred:** F1 (mixed-version node smoke). *Trigger:* before any multi-node deployment. Owner: Technical Architect. F2 is T27g (TICK-122, `security`), released after T27f.
- **No grooming meeting.** The task text is lifted directly from the ADR, which was reviewed twice. The PR reviews carry that weight instead.
- **Dissent:** none recorded. RFC-002 §9 proposed one PR; the split keeps every test it named.

## 2026-10-20: CI wall clock under 5 minutes; stack tests split over three jobs
- **Decided by:** the Technical Lead on TICK-59, on the human's escalation (CI took about 22 minutes).
- **Decision:** `ci.yml` runs seven parallel jobs: `lint`, `unit`, `temporal-server`, `integration`, `stack`, `stack-db` and `stack-internal`. This replaces `lint-unit` and the single `stack` job. Every gate and every stack test still runs, and none is skipped or weakened. `make ci` and `make ci-stack` are unchanged locally.
- **Caching:** each job keeps a Go build cache keyed per job. CI tools are cached by Makefile hash, and image layers live in the Actions cache (`make image-ci`, `IMAGE_CACHE=gha`).
- **temporal-server image:** it no longer runs `go test -short` during the build. The `temporal-server` job already runs the full suite, which is a superset. Its Temporal dependencies now compile in a layer keyed on `go.mod`/`go.sum`.
- **Accepted cost:** a run that changes `go.sum` or a base image is cold and takes about 8 to 10 minutes. Three stacks per run use more Actions minutes.
- **Dissent:** none.

## 2026-10-19: T28 operator UI reached only through a tunnel; UI login deferred
- **Decided by:** the Technical Lead on TICK-59, on the Security Reviewer's Finding 1 (PR #21).
- **Decision:** `temporal-ui` publishes no port. Operators reach it with `make operator-tunnel`, which lives only while it runs. `stack-test.sh temporal_operator_reach` checks the default state, with no tunnel.
- **Accepted risk (Low):** while the tunnel is open, a compromised nava-core can reach the UI through `host.docker.internal` and act as `nava-operator`.
- **Deferred:** Temporal UI login through Keycloak OIDC (TODO-006). Trigger: the UI must be reachable without a tunnel, the stack runs in a shared or non-local environment, or Milestone 1 closes, whichever is first.
- **Also decided:** `temporal-server` pins `go.temporal.io/server/cmd/tools/sql` with a `tool` directive. Its indirect dependencies (`urfave/cli`, `go-md2man`, `blackfriday`) come only from the pinned server module and are accepted under the no-new-dependencies rule.
- **Dissent:** none.

## 2026-10-19: T05 keeps docker-CLI integration containers; CI gates run as parallel required checks
- **Decided by:** the Technical Lead on TICK-56 (testcontainers, 2026-10-18; gate order, 2026-10-19), after the PR #19 review.
- **Decision 1:** the integration tests keep starting containers through the docker CLI. `testcontainers-go` and `moby/go-archive` are approved, not adopted.
  - **Reason:** T03 and T04 already use this pattern, and converting would add a dependency that fixes nothing.
  - **Intent kept (TICK-94 item 16):** real containers, image tags from `docs/pins.md` (`check-pins` fails on an inline tag), and per-test cleanup. Go-started containers are removed in `t.Cleanup`. The shared container that `scripts/ci/test-integration.sh` starts is removed by its trap on exit, Ctrl-C or TERM.
  - **Trigger:** if testcontainers is adopted later, the `moby/go-archive` ≥ v0.3.0 pin comes with it (GO-2026-6253).
- **Decision 2:** "Gates, in order" means each gate is a separate required check that blocks merge. The four CI jobs (`lint-unit`, `temporal-server`, `integration`, `stack`) run in parallel, with no `needs: lint-unit`. That keeps the pipeline under the 10-minute target (6m15s). `make ci` still runs the stages in order locally.
- **Dissent:** none.

## 2026-10-17: TICK-94 rulings folded into PLAN-001; T01g owns span redaction
- **Decided by:** the Technical Architect on TICK-94 (verdicts for items 1–16, 2026-10-16). Folded in by the Technical Lead on TICK-104.
- **Decision:** each affected task (T03, T04, T05, T07, T15, T18, T20, T24, T30a, T30b, T31, T33) has an "Audit TICK-93 / TICK-94" section that quotes its conditions. T05 commits the pin rows and a forbidden-module list to `docs/pins.md`.
- **Rejected, now forbidden:** go-oidc → `jwx/v3`; gocloak → a hand-written client in `internal/identity/keycloak`; ogen → `oapi-codegen` + `kin-openapi`; golang-migrate and tern → goose; gofrs/uuid → google/uuid; golangci-lint module plugins → `go vet -vettool` (`tools/navalint`).
- **New task:** T01g (TICK-105, `core-dev`) turns the span export filter into an allow-list (item 3). T07 and T15 depend on it.
- **Technical Lead calls:** T04 renames T01d's `NAVA_METRICS_ADDR` to `NAVA_ADMIN_ADDR` and builds the shared outbound HTTP client. T15's token skew tightens from ±60 s to ±30 s (item 11). The CI-11 depguard exclusion is narrowed to `internal/identity/keycloak`, to match D-P6.
- **Dissent:** none.

## 2026-10-16: T01 telemetry on OpenTelemetry; the edge is a trace trust boundary
- **Decided by:** nava (human), on TICK-89. Shaped by the Technical Lead's review.
- **Decision:** nava-core uses the OTel API for traces and metrics. Prometheus stays only as the `/metrics` scrape format, through the OTel Prometheus exporter. The public listener uses `otelhttp.WithPublicEndpoint()`, so an inbound `traceparent` is linked and never continued. The edge propagator is TraceContext only, which drops inbound baggage. Sampling is `parentbased_traceidratio`. The request id stays server-generated.
- **Supersedes:** T01's "inbound `traceparent` is honoured" and the metric names `http_requests_total` and `http_request_duration_seconds`.
- **Dissent:** the Technical Lead preferred a separate T01c, merged after T01, to keep the PLAN-001 root unblocked. The human chose the same PR. T02 and T20 wait on it.
- **Deferred:**
  - OTLP log export (`otelslog`). Trigger: the T02 Collector exists.
  - Collector tail sampling. Trigger: T02.
  - Trace continuity across the outbox (the producer stores the trace context on the outbox row, and the relay starts the workflow as a linked span). Trigger: T29 and T30a start.
- **Erratum (2026-10-16):** otelhttp v0.72.0 removed `WithPublicEndpoint()`. The code uses `WithPublicEndpointFn(func(*http.Request) bool { return true })`, which does the same thing (otelhttp `handler.go`: new root span, and a remote inbound context is added as a link).
