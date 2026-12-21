## 2026-12-20: P16-01 (TICK-1489) replaces S53's tenant state guard; S63 goes before S36
- **Decided by:** the Technical Lead on TICK-1489. Approved in review of PR #1387 by the Principal Software Engineer and the Security & Multi-Tenancy Reviewer.
- **Why:** S53's trigger `tenants_onboard_state_guard` (TICK-1422) is newer than ADR-016, which doesn't mention it. It made every `nava_onboard` write of an active tenant's `state` change 0 rows with no error, so suspending a tenant would have done nothing and reported success.
- **Decision:** the migration drops it. ADR-016's `tenants_state_transition` takes over and raises `42501` on an illegal change. A second trigger, `tenants_access_two_person_suspended_guard`, keeps the two-person override off suspended tenants. The catalogue gate requires both.
- **Order:** S36 is parked (decision of 2026-12-17), so S63 goes first. S36 starts from TICK-1490's interpreter code, not the other way round. PLAN-021 is corrected.
- **Deferred:** nothing.
- **Dissent:** none.
