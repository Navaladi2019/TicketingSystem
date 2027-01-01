---
title: "Switch off agents"
section: operations
status: delivered
sources: [docs/adr/ADR-012-E4-agent-plain-ids-and-adk-ceiling.md, cmd/nava-worker/agents.go, internal/platform/config/config.go, docs/architecture/agent-host.md]
adrs: [ADR-012]
tests: [TestADR012E4AgentsOn, TestADR012E4PinOffRegistersNoAgent]
---

For whoever deploys `nava-worker`, when the code that runs agents must stop at once. Each version of that code has a name, its **pin**, for example `gadk1.0.0-adk2.8.0`.

## When

- **`govulncheck` reports a flaw in `google.golang.org/adk/v2`.** Switch the pin off at once, unless Security has written on the issue that neither ticket text nor a model's answer can reach the flaw.
- **Within 14 days of the first failed scan,** new runs must use a fixed pin or the fallback loop.

## Switch off

1. Set `NAVA_AGENT_PINS_OFF` to the pin. Separate several pins with commas.
2. Restart every `nava-worker`. It reads the setting only when it starts.
3. Check its log for `agents are off: their runs and new AI steps wait`, with the pin.

A name that the release doesn't know stops the start, so a typo can't leave the pin on.

To switch it on again, remove the pin from the setting and restart.

**Before an upgrade to a release that no longer has the pin, remove it from `NAVA_AGENT_PINS_OFF`.** That release doesn't know the name, so `nava-worker` wouldn't start.

## What stops, and what does not

| Thing | While the pin is off |
|---|---|
| Agents that are running | Wait where they are. They ask no model and apply nothing, also if somebody approves a proposal |
| New AI steps | The workflow starts the agent, and both wait |
| Steps that are not AI steps, and every other job of the worker | Go on |
| Time limits for an approval | Run on. An agent that wakes too late finds the limit passed |

**A run that must not wait:** terminate the agent's workflow in Temporal. Its step then goes on by `on_error`.
