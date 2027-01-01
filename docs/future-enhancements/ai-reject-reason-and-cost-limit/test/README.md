# Does a monthly AI cost limit hold when many agents ask at once?

A functional check, not a benchmark. PostgreSQL 16.10 in a throwaway container, Windows, 2027-01-01. The tables are cut down to the columns the rule needs; our migrations and Go code weren't used, because the rule isn't built.

| File | Content |
|---|---|
| [setup.sql.txt](setup.sql.txt) | The roles, tables, row security and rights |
| [reserve.sql.txt](reserve.sql.txt) | The statement of F5 in the [proposal](../PROPOSAL.md) |
| [naive.sql.txt](naive.sql.txt) | The obvious alternative: add up the calls, then write |
| [run.sh.txt](run.sh.txt), [output.txt](output.txt) | The cases and their result |

**To repeat:** start `postgres:16.10` with `max_connections=200`, copy the files into one folder of it without `.txt`, and run `bash run.sh`.

| Case | Result |
|---|---|
| Limit 1,000, 60 calls of 30 at the same time, add up first | **60 allowed, 1,800 spent** |
| The same with the counter | 33 allowed, 990 spent |
| No limit, 60 at the same time | 60 allowed, all counted |
| Limit 0 | A call that costs something is refused, a free one is allowed |
| A call cost less than reserved | The next call fits again |
| Limit lowered below what is spent | The next call is refused |
| Last month is full | This month starts at 0 |
| Another tenant's counter | Can't be read or written |
| The API's role changes a counter | Refused |
| A reject reason outside the list, or on a suggestion that wasn't rejected | Refused |

**Not tested:** speed, and the statement inside `Turns.Ask`.
