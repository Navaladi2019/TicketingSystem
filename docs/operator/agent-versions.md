# Changing the version of the agent host

For whoever upgrades Google's agent library (ADK), its Temporal add-on or the Temporal SDK, or changes the workflow `nava.agent`. ADR-012 R7.

**The rule: drain, don't bump in place.** An agent's run can wait 30 days for a person. Temporal continues it by replaying its history against the code of that day. If the new code would do anything in another order, the run can't go on, and neither can any other that started before.

So a run finishes on the versions it started on. They are in the name of its task queue, `nava-agent-<pin>`, and in `agent_run.loop_pin`. The pin is, for example, `gadk1.0.0-adk2.8.0`.

## When the replay gate fails

`TestReplayRecordedRuns` replays recorded runs against the code of the pull request, in the CI job `integration-solo (1)`. If it fails, the pull request can't merge. Don't change or remove a recording to make it pass. Either:

- **The workflow's code changed** (`internal/ai/agent/adkhost/workflow.go`): put `workflow.GetVersion` around the change, so that older runs keep the old order, and add a recording of the new path. Or give the new code a new queue, as below.
- **A version in `go.mod` changed:** give it a new queue.

`TestAgentPinIsWhatWeBuild` fails if `go.mod` has other versions than the pin names.

## A new queue

1. Change `AgentPin` in `internal/workerguard/agent.go`: the new versions, or a suffix such as `-h2` if only our own code changed. New runs then go to the new queue. Temporal must let our workers use it: change `temporal-server/authz` too, and deploy that image first.
2. **Keep workers of the last release running** for the old queue, next to the new ones. One binary can hold only one version of ADK, so the new release can't serve the old queue.
3. Run what `docs/pins.md` asks for at an upgrade, and record new histories: `make agent-record-histories`.
4. Wait until the old queue is empty. This counts its open runs:

   ```sql
   SELECT count(*) FROM agent_run WHERE loop_pin = '<old pin>' AND closed_at IS NULL;
   ```

   It takes up to 30 days, the longest time a step may wait for a person.
5. Stop the old workers.

**A security flaw in the old version can't wait 30 days:** switch its pin off (`NAVA_AGENT_PINS_OFF`, handbook page "Switch off agents"). Its runs then wait and ask no model.
