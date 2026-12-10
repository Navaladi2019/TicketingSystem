Archived verbatim: `rls-and-transitions.txt`

~~~~txt
== T1 baseline: onb bound to tenant 1 inserts a binding for tenant 2 (want refused)
BEGIN
SET
SET
ERROR:  new row violates row-level security policy for table "binding"
ROLLBACK
RESET
== T2 option B: list policy TO onb USING(true), same insert
CREATE POLICY
BEGIN
SET
SET
INSERT 0 1
ROLLBACK
RESET
DROP POLICY
== T3 option A: list policy TO opread
CREATE POLICY
BEGIN
SET
 id |    state     | display_name 
----+--------------+--------------
  1 | provisioning | A
  2 | provisioning | B
  3 | active       | C
(3 rows)

ROLLBACK
BEGIN
SET
ERROR:  permission denied for table tenants
ROLLBACK
BEGIN
SET
ERROR:  permission denied for table tenants
ROLLBACK
BEGIN
SET
ERROR:  permission denied for table binding
ROLLBACK
BEGIN
SET
 id 
----
(0 rows)

SET
ERROR:  new row violates row-level security policy for table "binding"
ROLLBACK
BEGIN
SET
 id 
----
(0 rows)

SET
 id 
----
  1
(1 row)

ROLLBACK
== T4 pairwise suspend/reactivate policies, provisioning to suspended to active (want refused)
CREATE POLICY
CREATE POLICY
BEGIN
SET
SET
UPDATE 1
UPDATE 1
ROLLBACK
== T5 with the transition trigger
CREATE FUNCTION
CREATE TRIGGER
BEGIN
SET
SET
ERROR:  tenants: provisioning to suspended refused
CONTEXT:  PL/pgSQL function trans() line 2 at RAISE
ROLLBACK
BEGIN
SET
SET
UPDATE 1
UPDATE 1
ERROR:  tenants: active to provisioning refused
CONTEXT:  PL/pgSQL function trans() line 2 at RAISE
ROLLBACK
BEGIN
SET
SET
UPDATE 0
ROLLBACK

~~~~
