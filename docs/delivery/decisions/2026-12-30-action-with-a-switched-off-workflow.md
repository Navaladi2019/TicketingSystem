## 2026-12-30: An action still runs when a workflow it starts is switched off

- **Decided by:** the Technical Lead on TICK-1647 (S80). The Principal Software Engineer agrees.
- **Decision:** when a named action would start a workflow that is switched off, the action saves and answers 200, and the workflow doesn't start. No start is claimed, so the workflow can start for the same cause once it is on again. Its key goes into `refused` in the `action_run` audit entry, without a `cascade_cycle` entry, because this is no loop.
- **Why it was open:** ADR-024 D5 says only that nothing new starts while a workflow is off. It doesn't say what an action does that names one.
- **Rejected:** refusing the action. Switching a workflow off would then also block the change of the record.
- **Known gap:** no API route shows `refused`, so the person isn't told that the workflow was skipped.
- **Next:** the rule is E2-3 of [ADR-019-E2](../../adr/ADR-019-E2-limits-version-check-switched-off-null.md), which amends ADR-024 D5. Code: `internal/records/actionrun/workflows.go`; test: `TestActionSkipsAWorkflowThatIsSwitchedOff`.
- **Dissent:** none.
