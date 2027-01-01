# `daily_limit.txt`

````text
== A. upload 25 MiB and delete it, 60 times, limit 1 GiB, purge after each
NOTICE:  tenant 5: accepted 40, last answer: daily limit
NOTICE:  tenant 6: accepted 40, last answer: daily limit
A | tenant 5 (hold): counted today 1000 MiB, on disk 1000 MiB
A | tenant 6: counted today 1000 MiB, on disk 0 MiB
== B. the object is stored but the upload never finishes; 10 minutes between tries; 60 times
NOTICE:  tenant 5: accepted 40, last answer: daily limit
NOTICE:  tenant 6: accepted 40, last answer: daily limit
B | tenant 5 (hold): counted today 1000 MiB, on disk 1000 MiB
B | tenant 6: counted today 1000 MiB, on disk 0 MiB
B, next day | tenant 5 (hold): counted today 0 MiB, on disk 1000 MiB
B, next day | tenant 6: counted today 0 MiB, on disk 0 MiB
== C. one upload, the browser drops again and again after the object is stored
NOTICE:  tenant 5: attempts 40, last answer: no second attempt, then finish: expired
NOTICE:  tenant 6: attempts 40, last answer: no second attempt, then finish: expired
C | tenant 5 (hold): counted today 1000 MiB, on disk 1000 MiB
C | tenant 6: counted today 1000 MiB, on disk 0 MiB
== D. reserved at 23:50, one dropped attempt, finished at 00:05: counts for the first day only
D, 23:50 | tenant 5 (hold): counted today 50 MiB, on disk 25 MiB
D, 23:50 | tenant 6: counted today 50 MiB, on disk 25 MiB
tenant 5: finish ok
tenant 6: finish ok
tenant 5: charged 50 MiB, created_at 2027-01-01 23:50:00 UTC
tenant 6: charged 50 MiB, created_at 2027-01-01 23:50:00 UTC
D, 00:05 | tenant 5 (hold): counted today 0 MiB, on disk 25 MiB
D, 00:05 | tenant 6: counted today 0 MiB, on disk 0 MiB
== E. start or finish after the reservation expired, purge has run; and a finished file keeps counting
NOTICE:  tenant 5: attempt: expired, finish: expired, counted as stored: 25 MiB
NOTICE:  tenant 6: attempt: expired, finish: expired, counted as stored: 25 MiB
````
