# Check of ADR-030-E1's first draft: tables, keys and the cap

> The triggers tested here were replaced after review round 1. See [the overview](../README.md).

2026-12-27, PostgreSQL 16.10, throwaway container, simplified tables. **Correctness only, no speed.** No real encryption or HTTP was run.

| Case | Question | Answer |
|---|---|---|
| T1 | One table for shared and tenants' own texts, a query without `WHERE` | **Tenant 11 reads tenant 12's text** |
| T2 to T5 | Two tables, the same mistake; no tenant set; writing for another tenant; another application | Own and shared texts only; an error; refused; nothing |
| K1, K2 | Two keys added at the same moment when one exists | **Three live keys** without a lock on the application's row; two with it |
| K3 | Other scopes, a tenant limit, a revoked key | Each combination counts on its own. A revoked key can't come back as a third |
| R1, R2 | A key id is added again while its delete is being committed | **It comes back** if the check runs before the insert; refused if it runs after |
| R3 to R5 | Added later; emptying the list; other roles | Refused |
| S1 to S3 | Two tenants hand over at once, together above the cap; the next minute; another application | One is refused and saves nothing; then accepted; counts of its own |

Files: `check.sql` (tables, policies, triggers), `run.sh`, `output.txt`. Run again:

```bash
docker run -d --rm --name e1 -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.10
docker cp check.sql e1:/check.sql && docker exec -i e1 bash < run.sh; docker rm -f e1
```
