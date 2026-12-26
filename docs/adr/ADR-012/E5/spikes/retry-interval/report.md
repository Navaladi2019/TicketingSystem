# Which retry setting fits E2-1's 30 s window?

**Answer:** a fixed interval as long as the window (`InitialInterval` = window, `BackoffCoefficient` 1). It is the only setting of the three that also survives one failed read.

Measured 2026-12-26 for ADR-012-E5. It continues SP-3's `TestSP3RetryWindowVsAttempts` (TICK-1340). `go.temporal.io/sdk` v1.49.0, Temporal CLI 1.11.0 (server 1.33.0, in memory), Windows 11 laptop. The window is scaled from 30 s to 6 s. The external agent is a stub inside the activity, not an A2A server. `StartToClose` is 2 s, and there are 3 attempts (RFC D6).

Each first send reaches the agent. "Lost reply" returns an error at once. "Worker died" never reports, so `StartToClose` ends the attempt.

```text
case="lost reply" setting=default  failed_reads=0 ok=false sends=1 too_early=2 reads=0 elapsed=3.3s
case="lost reply" setting=delay    failed_reads=0 ok=true sends=1 too_early=1 reads=1 elapsed=6.3s
case="lost reply" setting=interval failed_reads=0 ok=true sends=1 too_early=0 reads=1 elapsed=6.1s
case="worker died" setting=default  failed_reads=0 ok=false sends=1 too_early=2 reads=0 elapsed=5.1s
case="worker died" setting=delay    failed_reads=0 ok=true sends=1 too_early=1 reads=1 elapsed=6.2s
case="worker died" setting=interval failed_reads=0 ok=true sends=1 too_early=0 reads=1 elapsed=8.1s
case="lost reply" setting=delay    failed_reads=1 ok=false sends=1 too_early=1 reads=1 elapsed=6.2s
case="lost reply" setting=interval failed_reads=1 ok=true sends=1 too_early=0 reads=2 elapsed=12.2s
```

- `default`: Temporal's 1 s, 2 s. `delay`: the "too early" error sets `NextRetryDelay`. `interval`: the chosen setting.
- With `delay`, the "too early" answer uses one attempt, so one failed read is enough to fail the step.
- With `interval`, "too early" never fired, also after a dead worker, because Temporal waits the interval after a timeout as well.
- Not tested: the real 30 s window, or default backoff with a failed read (it already fails without one).

**Rerun:** put `retry_test.go.txt` in an empty directory as `retry_test.go`, then `go mod init sp3retry && go get go.temporal.io/sdk@v1.49.0 && go mod tidy && go test -count=1 -v .` (about 70 s; it downloads the Temporal CLI the first time).
