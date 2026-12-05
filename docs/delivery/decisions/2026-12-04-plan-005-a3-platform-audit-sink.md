## 2026-12-04: PLAN-005-A3, ADR-004-A3 delivered as two S23 tasks and a new story S33

- **Decided by:** the Technical Lead, on TICK-1265 ([plan](../plan-adr-004-a3.md)).
- **Decision:** ADR-004-A3 Task A ships inside S23 (TICK-802) as TICK-1266 (`postgres-dev`: table, guards, pins, registry commit-check and its fixtures) and TICK-1267 (`core-dev`: `AppendPlatform`, actor, lint). TICK-814 cannot merge before TICK-1267. Task B is story S33 (TICK-1268), cut from `main` after S23 merges: the fixture sweep first (TICK-1269), then the triggers and onboarding code in one PR (TICK-1270), the kit (TICK-1271) and the handbook (TICK-1272).
- **Deferred:** Task C, the operator read route and its index. Trigger: platform entries are needed through the API or UI, or M1 closes. No backfill of tenants onboarded before S33 (R-A3-4).
- **Dissent:** none.
