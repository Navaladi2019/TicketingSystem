# output.txt

Archived spike file for ADR-012-A3 (TICK-1876). Kept as Markdown so the docs-only CI rule applies.

~~~~text
== A. 120 sequences: path and number of actions that ran
sequences 120, wrong 0
== B. one row per proposal
ok   insert repeated after the accept: accepted
ok   a second open suggestion: ERROR:  duplicate key value violates unique constraint "ai_suggestion_one_open"
== C. a closed run doesn't change
ok   stored: succeeded on_rejected 0
ok   change exit: ERROR:  agent_run is closed
ok   change closed_at: ERROR:  agent_run is closed
ok   change applied_count: ERROR:  agent_run is closed
ok   finish again, as failed: on_rejected 0
ok   on_rejected with an action that ran: ERROR:  new row for relation "agent_run" violates check constraint "agent_run_applied"
ok   action ran, then the agent died: failed on_error 1
== D. the API's rights
ok   set timed_out: ERROR:  new row violates row-level security policy for table "ai_suggestion"
ok   no decider: ERROR:  new row violates row-level security policy for table "ai_suggestion"
ok   move expires_at: ERROR:  permission denied for table ai_suggestion
ok   set applied_count: ERROR:  permission denied for table agent_run
ok   other tenant: 409 pending
ok   accept: 200
ok   decide twice: 409 accepted
ok   stop: cancelled
ok   accept after the stop: 409
ok   expiry after the stop: closed pending
== E. overlaps, the first transaction held open
ok   expiry first, then accept, 10 rounds: wrong: 0
ok   accept begins before expires_at, commits after it: 200 accepted 0
ok   action being written while the run is closed as failed: failed on_error 1
== F. the 30-day cap
ok   run 29 days old, timeout 5 days: time left: 1 day
ALL OK
~~~~
