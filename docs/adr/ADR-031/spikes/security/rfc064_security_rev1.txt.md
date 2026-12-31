# `rfc064_security_rev1.txt`

````text
PostgreSQL 16.10, rfc064_rev1.sql's functions and simplified tables
T1 S1 again, a colleague exists and nobody clicks, at every day of the notice: refused each time
INSERT 0 1
UPDATE 1
UPDATE 1
UPDATE 1
ERROR:  no colleague agreed
UPDATE 1
ERROR:  no colleague agreed
UPDATE 1
ERROR:  no colleague agreed
T2 S2 again: placed on day 7, sync stalls 8 days after the Keycloak change; X joins our database on day 15 and approves: refused; 7 days later: UPDATE
INSERT 0 1
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
INSERT 0 1
UPDATE 1
INSERT 0 1
ERROR:  admin_restore_wait
UPDATE 1
INSERT 0 1
UPDATE 2
T3 the accomplice agrees under another address, then takes the candidate address: placing refused
UPDATE 1
INSERT 0 1
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
ERROR:  no colleague agreed
T4 the restored person files nothing new: a second restore confirmed during the first wait lists them; approval still refused
INSERT 0 1
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
INSERT 0 1
UPDATE 1
UPDATE 1
INSERT 0 1
UPDATE 1
INSERT 0 1
ERROR:  admin_restore_wait
T5 placed and added, then disabled before admin_since: can the row ever finish? day 60
INSERT 0 1
UPDATE 1
UPDATE 1
UPDATE 1
UPDATE 1
INSERT 0 1
UPDATE 1
UPDATE 1
ERROR:  not an administrator yet
ERROR:  may not stop
ERROR:  duplicate key value violates unique constraint "admin_restore_one"
UPDATE 0
T6 a colleague exists, the admins group is empty, nava_directory cannot see principals (no policy); group sync can
DELETE 1
ALTER TABLE
DROP POLICY
NOTICE:  policy "pa" for relation "principals" does not exist, skipping
NOTICE:  policy "pb" for relation "principals" does not exist, skipping
DROP POLICY
CREATE POLICY
INSERT 0 1
UPDATE 1
   open, needs_agreement false, notice 7 days, agreed false
UPDATE 1
UPDATE 1
ERROR:  no colleague agreed
T7 the same, group sync cannot see principals either
DELETE 1
ALTER TABLE
DROP POLICY
NOTICE:  policy "pb" for relation "principals" does not exist, skipping
DROP POLICY
CREATE POLICY
INSERT 0 1
UPDATE 1
   open, needs_agreement false, notice 7 days, agreed false
UPDATE 1
UPDATE 1
UPDATE 1
   placed, needs_agreement false, notice 7 days, agreed false
````
