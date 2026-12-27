# Spikes for ADR-026

These test behaviour, not speed or load. The Go file ends in `.txt` so that this folder isn't a Go package.

| File | What it tests | Result |
|---|---|---|
| `solution-architect/apps_turn_probe.go.txt`, `apps_turn_probe_output.txt` | Turns in qjs v0.0.7 without our patch (wazero v1.9.0, Go 1.27.5), on a busy Windows laptop | Three waits of 200 ms finished in 618 ms under a 50 ms limit per turn. Endless loops stopped after 51 to 79 ms. The same seed gave the same clock and random number. **Filling memory with 1 MiB strings ran 5.5 to 11.4 s in one turn**; the memory cap stopped it, not the time limit |
| `postgres/rfc052_data_model_spike.sql`, `rfc052_races.sh`, `rfc052_output.txt` | RFC-052 rev 0's tables, indexes and races on PostgreSQL 16.10 | Counting engines let two workers start at limit 1; a slot row let one. Uninstall beside `kv.set` left a row behind; with the advisory lock, none. The loop count read 5 buffers on a record with 15,000 executions |

- **SP-2, the engine on Linux:** [`sp2/`](sp2/README.md). The import check is done: app code can import the engine's built-in modules, and our patch removes them and the timers. TICK-705's sleep patch is no longer needed. The measurement waits for a CPU slot.
- The Technical Architect's reading of the engine's source (no time check inside some built-in functions) is in [`../critique/technical-architect-round1.md`](../critique/technical-architect-round1.md).
- **Not measured yet:** SP-1 (what apps add to a ticket save) and SP-2 (the engine on Linux). Their pass marks are in [RFC-052 §8](../rfc/RFC-052-apps-platform.md).
- **Not tested:** the order in which an attempt starts (ADR-026, "What a retry gets") and the slot's `attempt` column. They were settled after these spikes; CI-A4, CI-A6 and CI-A10 cover them.
