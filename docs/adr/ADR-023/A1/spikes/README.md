# Spikes for ADR-023-A1

These test behaviour, not speed. Go files end in `.txt` so that this folder isn't a Go package.

| File | What it tests | Result |
|---|---|---|
| `solution-architect/rfc051_go_resend_probe_test.go.txt` | Go 1.27.5 over HTTP/1.1: does it resend a POST by itself, and when does `GotConn` fire? Output at the end of the file | A POST with `Idempotency-Key` or `X-Idempotency-Key` arrived **twice**, without them once. `GotConn` didn't fire for a refused connection, a failed name lookup or a failed TLS handshake |
| `solution-architect/ar033_default_probe_test.go.txt` | The outgoing client on `main` at `30adf313`. Run it from `internal/platform/telemetry` | With default options it **reached a loopback server**. With `EgressPublicOnly` it was refused, here because the URL was `http` |
| `security/rfc051_probe_test.go.txt` | Attacks on RFC-051 rev 0 | Path templates could change the host. An escaped or compressed key got past the search. 41 calls found a password among 1,000,000 guesses |
| `postgres/rfc051_data_model_spike.sql`, `rfc051_races.sh`, `rfc051_output.txt` | The two tables on PostgreSQL 16.10, with cut-down tables | Without the installation lock, a create during an uninstall left a connection behind; with it, none. Two overlapping claims left one row. The purge needs its index: 9,616 buffers without, 69 with, on an empty last batch |

- The Technical Architect's HTTP/2 spike, code and output, is in [`../critique/technical-architect-recheck.md`](../critique/technical-architect-recheck.md): one POST arrived **5 times** after `REFUSED_STREAM`.
- **Not tested:** the claim from `not_sent`, the approval checks and the suspension. They have no code yet; CI-C4, CI-C5 and CI-C9 cover them.
