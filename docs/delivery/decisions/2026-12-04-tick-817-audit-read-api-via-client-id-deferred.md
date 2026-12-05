## 2026-12-04: TICK-817, the audit read API does not return `via_client_id` or `envelope_version` yet; S23 AC4 is checked through the export

- **Decided by:** the Technical Lead, on TICK-1264 (review of TICK-817, PR #1067).
- **Decision:** envelope v2 ships without adding `via_client_id` and `envelope_version` to `GET /api/v1/audit/entries`. No task is created now.
- **Reason:** ADR-007 D5 and PLAN-008 C5 require the two members to be hashed into the envelope and accepted by the export and the offline verifier. Neither asks for the read API. S23 AC4 ("`actor_principal_id` = the agent, `via_client_id = kit-host`"; first-party is null) can be checked in `GET /api/v1/audit/entries:export`: every v2 envelope in the export carries both members, and the same file feeds the verifier for the mixed v1/v2 chain. Adding the fields to the read API needs an OpenAPI change and an SDK regen (D-8-5), which is outside this task.
- **Kit instruction:** the S23 kit (TICK-819) checks AC4 in the export, not in the entries list.
- **Deferred:** `GET /api/v1/audit/entries` returns `via_client_id` and `envelope_version` (`backend-dev`). The reader already scans both columns (`internal/audit/read.Entry`), so the work is the API mapping, OpenAPI, SDK regen and the Bruno check.
- **Trigger:** whichever comes first: the S23 kit cannot check AC4 through the export; the human asks for it at S23 acceptance; or a UI or SDK feature needs to show which app made a change.
- **Dissent:** none. The Principal Software Engineer proposed the same follow-up in the TICK-817 report.
