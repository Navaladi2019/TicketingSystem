-- TICK-1451 (S58, ADR-013-A1 A1-2a): a person's own display preferences. One
-- row per (tenant, principal); today only time_zone. NULL means "use the
-- tenant's zone", and a row with NULL is the same state as no row.
--
-- The composite foreign key (tenant_id, principal_id, principal_kind) pins the
-- row to a user principal of the same tenant: principal_kind is 'user' by
-- CHECK and default, so an integration principal's insert fails the FK
-- (SQLSTATE 23503). It is inline in the CREATE TABLE (TICK-715 FK guard).
-- No other index: the table is read and written by primary key only.
--
-- RLS is enabled and forced; one policy per command, TO nava_app only. There
-- is no DELETE policy: clearing sets time_zone to NULL.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE principal_preferences (
    tenant_id      uuid        NOT NULL,
    principal_id   uuid        NOT NULL,
    principal_kind text        NOT NULL DEFAULT 'user',
    time_zone      text        NULL,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT principal_preferences_pkey PRIMARY KEY (tenant_id, principal_id),
    CONSTRAINT principal_preferences_principal_fkey FOREIGN KEY (tenant_id, principal_id, principal_kind)
        REFERENCES principals (tenant_id, id, kind) ON DELETE CASCADE,
    CONSTRAINT principal_preferences_kind_check CHECK (principal_kind = 'user'),
    CONSTRAINT principal_preferences_time_zone_check CHECK (time_zone ~ '^[A-Za-z][A-Za-z0-9_+./-]{0,63}$')
);
ALTER TABLE principal_preferences ENABLE ROW LEVEL SECURITY;
ALTER TABLE principal_preferences FORCE ROW LEVEL SECURITY;

CREATE POLICY principal_preferences_select ON principal_preferences FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY principal_preferences_insert ON principal_preferences FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY principal_preferences_update ON principal_preferences FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP TABLE IF EXISTS principal_preferences;
