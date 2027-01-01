-- TICK-1980 (S91 P25-19; ADR-007-E4, "Tables" and "The releases"): the key that
-- agent_run's foreign key (tenant_id, installation_id, agent_key) will name
-- (TICK-1361), so that a run can't point to another agent's installation or to an
-- app's. An app's row has no agent_key, so no such reference matches it.
--
-- It ships with the lock on the AI model, in nava-core: nava-db (TICK-1690) takes
-- this migration as the sign that the lock was installed before the release that
-- installs agents.
--
-- Locks: ACCESS EXCLUSIVE on app_installation while the index is built. The table
-- is empty: no released version installs an app or an agent. lock_timeout bounds
-- the wait.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE app_installation ADD CONSTRAINT app_installation_id_agent_key_key UNIQUE (tenant_id, id, agent_key);

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE app_installation DROP CONSTRAINT app_installation_id_agent_key_key;
