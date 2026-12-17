<!-- TICK-1595 comment 01a282d4-2e8e-76d5-b854-47b2c6103b86, 2026-12-17T07:07:53Z, on commit 795886c4c -->

**TA-1 and TA-2 are both resolved at `795886c4c`.** I read the revised text and tests and ran nothing. I have no isolation finding.

| Item | Result | What I checked |
|---|---|---|
| **TA-1** · what counts as a change | **Resolved** | "The same" is now defined: edits and side effects are equal as parsed JSON, and input values must fit both versions. One changed action no longer stops the step, and the offered list is stored on `agent_run`, so a retry gives the same list. `AR-TICK-1595-03` is corrected for runs already started. A3-T8 and A3-T14 cover the cases |
| **TA-1** · the CTO's addition | **Resolved, and it closes a real gap in my text** | Suppose the current version adds an optional input `reason` and the criterion "`reason` is not equal to `legal`". The AI never saw `reason`, so its values fit both versions, and "not equal" passes because the value is missing. My text would have let that run; now it is 409 `action_changed` |
| **TA-1** · the addition when the step starts | **Resolved** | Right place: it depends only on the two documents, so it can be decided before any model call. Each proposal, accept and run checks it again, so a change published after the start counts too |
| **TA-2** · `round_robin` cursor | **Resolved** | A3-16 puts `entity_definition_id` in the key and in a foreign key. CI-6 has the case with incident and request |

**Can the current version ever give the AI more than the pin allows?** I found no way. The pinned edits run, with inputs the pin allows, and both versions' criteria must pass.

An AI can still leave out an optional input that the pin does have, and "not equal" then passes. A person running the action can do the same, so this doesn't get past a tightened rule.

RESULT: DONE
VERDICT: APPROVE
