-- TICK-1639 (S71 P17-14a): validates the previous migration's CHECK and foreign
-- key in a transaction of its own.
--
-- nava_migrator owns both tables but FORCE ROW LEVEL SECURITY hides their rows
-- from it, so a bare VALIDATE of the foreign key would check nothing. Two SELECT
-- policies let it read them, and are dropped before COMMIT
-- (docs/data/fk-validate-force-rls.md). CREATE POLICY takes ACCESS EXCLUSIVE, so
-- reads and writes of external_identity and external_connection wait until
-- COMMIT. The CHECK scans under SHARE UPDATE EXCLUSIVE, comes first, and audit
-- writes go on. Neither can fail: every older audit row met the narrower list,
-- and no identity has a connection yet.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_subject_type_check;

CREATE POLICY external_identity_migrator_validate ON external_identity FOR SELECT TO nava_migrator USING (true);
CREATE POLICY external_connection_migrator_validate ON external_connection FOR SELECT TO nava_migrator USING (true);
ALTER TABLE external_identity VALIDATE CONSTRAINT external_identity_connection_fkey;
DROP POLICY external_connection_migrator_validate ON external_connection;
DROP POLICY external_identity_migrator_validate ON external_identity;

-- +goose Down

-- Nothing to undo: the previous migration's Down replaces or drops both.
SELECT 1;
