# Evidence for ADR-024

| Folder | What | Result |
|---|---|---|
| `technical-architect/round-1/sp1-canvas-library.md` | SP-1: does React Flow, or the Workflow Builder SDK, work under our console's security policy with 200 steps? | React Flow 13.1.0 passes with no violation. The SDK 4.0.0 fails with 48 |
| `technical-architect/round-1/sp2-close-failed-run-and-replay.md` | SP-2: can a failed run close its row and still replay? | Passes with UUID codes, `GetVersion`, and failed histories recorded first |
| `postgres/round-1/`, `postgres/round-2/` | The Postgres reviewer's checks of the log key, the board index, the dead-run condition and both orders of a stop | In each file |
| `solution-architect/adr/` | The database rights for stop and retry, and the fence as ruled. Run with `sh run.sh`; output in `output.txt` | All as expected |

These are functional checks, not benchmarks. **Not here:** SP-3, the storage test with 800,000 records. It runs on TICK-1654 once the owner allots a CPU slot.
