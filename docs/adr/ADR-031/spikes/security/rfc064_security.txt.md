# `rfc064_security.txt`

````text
PostgreSQL 16.10, simplified tables of rfc064_rules.sql
######## sec
==== S1 nobody ever saw the notice: file, confirm, wait, place
SET
INSERT 0 1
UPDATE 1
RESET
UPDATE 1
SET
UPDATE 1
==== S2 Keycloak step fails for 7 days, X joins on day 14 (written_at still NULL), approves one hour later
RESET
UPDATE 1
INSERT 0 1
UPDATE 1
SET
INSERT 0 1
UPDATE 1
RESET
state|not_written
placed|t
(1 row)
x_is_admin_for
00:58:00.020512
(1 row)
==== S3 two-person rule off by nava_onboard at the same moment
SET
UPDATE 1
==== S4 nava_app stops and names somebody else, an id that does not exist
RESET
UPDATE 1
SET
INSERT 0 1
UPDATE 1
SET
UPDATE 1
==== S5 nava_directory cannot see group_members rows (missing policy): old admin enabled and listed
RESET
UPDATE 1
ALTER TABLE
SET
INSERT 0 1
UPDATE 1
notice|listed_admins
7 days|{}
(1 row)
######## fix
==== F1 day 7, nobody agreed: refused
RESET
UPDATE 1
SET
ERROR:  no colleague agreed
==== F2 the candidate agrees with themselves: refused. A colleague agrees, then place: UPDATE 1 twice
SET
ERROR:  may not agree
UPDATE 1
SET
UPDATE 1
==== F3 = S2 again: joins day 14, approves: refused
RESET
UPDATE 1
INSERT 0 1
SET
UPDATE 1
SET
INSERT 0 1
==== F4 7 days after written_at: UPDATE 1
ERROR:  admin_restore_wait
RESET
UPDATE 1
SET
UPDATE 1
==== F5 no colleague: only the candidate and a listed administrator on leave; day 15 refused
RESET
DELETE 1
UPDATE 1
UPDATE 1
UPDATE 1
SET
INSERT 0 1
UPDATE 1
RESET
UPDATE 1
SET
ERROR:  no colleague: 30 days
````
