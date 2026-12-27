# Checks behind ADR-030-E1

2026-12-27, PostgreSQL 16.10, throwaway containers, simplified tables. **Correctness only, no speed.** No real encryption, HTTP or mail was run.

| Folder | What it checks | Result |
|---|---|---|
| `tables-and-keys/` | The first draft | Two tables and the cap held. The triggers held at the default isolation level only |
| `security-round1/` | The Security reviewer's attacks on it (`attack.sh`) and a first fix (`fix.sh`), on the first draft's `check.sql` | A tenant could write a shared text; under `REPEATABLE READ` three keys lived and a deleted key id came back; 26 deadlocks in 60 pairs |
| `tables-and-keys-round1/` | **The accepted rules:** a restrictive policy, a unique index, a list of used ids, a count that is only updated | All attacks refused, at `READ COMMITTED` and `REPEATABLE READ`; no deadlock. `UPDATE` without `SELECT` isn't enough for the count |

The Technical Architect's scripts and output are in their [review](../critique/technical-architect-round1.md).

```bash
docker run -d --rm --name e1 -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.10
docker cp check.sql e1:/check.sql && docker exec -i e1 bash < run.sh; docker rm -f e1
```
