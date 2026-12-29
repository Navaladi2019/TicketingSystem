# output.txt

Archived spike file for ADR-012-A3 (TICK-1876). Kept as Markdown so the docs-only CI rule applies.

~~~~text
== A. every sequence of up to 3 proposals, times how the step ends
sequences tried: 120
a proposal ran: false, one rejected: false | error | on_error | 1
a proposal ran: false, one rejected: true | error | on_error | 3
a proposal ran: true, one rejected: false | error | on_error | 14
a proposal ran: true, one rejected: true | error | on_error | 22
a proposal ran: false, one rejected: false | finished | next | 1
a proposal ran: false, one rejected: true | finished | on_rejected | 3
a proposal ran: true, one rejected: false | finished | next | 14
a proposal ran: true, one rejected: true | finished | next | 22
a proposal ran: false, one rejected: false | timed_out | on_timeout | 1
a proposal ran: false, one rejected: true | timed_out | on_timeout | 3
a proposal ran: true, one rejected: false | timed_out | on_timeout | 14
a proposal ran: true, one rejected: true | timed_out | on_timeout | 22
== B. a repeat, and a decision after the path was saved
ok   finish, then a repeat that would now choose on_error: on_rejected on_rejected
ok   accept after on_timeout was saved (answer, signals, path): 409 0 on_timeout
ok   accept a still-pending suggestion after on_error was saved: 409 0
ok   finish while a suggestion is undecided: refused: undecided
ok   finish while an accepted action hasn't run: refused: undecided
ok   a second open suggestion: 11
== C. statuses and paths that the table refuses
ok   cancelled with 'next' leaves the row as: running
ok   succeeded with NULL leaves the row as: running
ok   succeeded with 'on_error' leaves the row as: running
ok   failed with 'next' leaves the row as: running
ok   failed with NULL leaves the row as: running
ok   running with 'next' leaves the row as: running
== D. two transactions, the first held open for 1 s
ok   failure first, then accept: on_error 409 0
ok   accept first: finish must not leave yet: 200 / refused: undecided
ok   reject first: finish sees it: 200 on_rejected
== E. accept and expire at once, 60 rounds
ok   rounds where both or neither won: 0
     accepted 16, timed out 44
ALL OK
~~~~
