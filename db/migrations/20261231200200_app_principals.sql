-- TICK-1684 (S20 P25-01; ADR-025 D1, ADR-001-A8, ADR-007-E4 E4-2), 3 of 5: the
-- principal kind 'app', the account of an installed app or agent.
--
--   * principals_kind_check also admits 'app'. An app has no Keycloak id, as an
--     outside user has none: principals_external_keycloak_check now says so of
--     both kinds. It keeps its name.
--   * principals_app_insert, principals_app_update: nava_app creates and changes
--     accounts of kind app. UPDATE policies combine with OR, so
--     nava_app now updates two kinds, app and external, and staff never.
--     Column rights are per table, not per policy: nava_app's new UPDATE right on
--     deleted_at (db/grants.yaml) also covers outside users' rows, through
--     principals_external_update.
--   * Group sync must not see an app: it would take the account for a member of
--     staff who left and switch it off. Its three policies, and the two that
--     decide who can be a member of a group or an org unit, name the kinds they
--     admit instead of the one they refuse, so a later kind is refused too.
--   * acl2_tenant_ids(): an access rule or mask cannot name an account of kind
--     app; the answer is that of an unknown id. In this file, so that no database
--     admits the kind without the refusal. TICK-1690 lifts it later, for agents
--     only.
--
-- internal/db/catalog/policy.go pins the seven policies.
--
-- Locks, held to COMMIT; lock_timeout bounds each wait for one: ACCESS EXCLUSIVE
-- on principals, then group_members, then org_unit_members, the order group sync
-- writes them in. Catalogue changes only: no scan, no rewrite, no index. The two
-- CHECKs are NOT VALID and validated by 20261231200400; new and updated rows are
-- checked from here on.
--
-- Down refuses while an account of kind app exists: the older schema requires a
-- Keycloak id. It lifts FORCE ROW LEVEL SECURITY for that read and restores it in
-- the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals
    DROP CONSTRAINT principals_kind_check,
    DROP CONSTRAINT principals_external_keycloak_check,
    ADD CONSTRAINT principals_kind_check CHECK (kind IN ('user', 'integration', 'external', 'app')) NOT VALID,
    ADD CONSTRAINT principals_external_keycloak_check
        CHECK ((kind IN ('external', 'app')) = (keycloak_user_id IS NULL)) NOT VALID;

ALTER POLICY principals_groupsync_select ON principals
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind IN ('user', 'integration'));
ALTER POLICY principals_insert ON principals
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind IN ('user', 'integration'));
ALTER POLICY principals_update ON principals
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind IN ('user', 'integration'))
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind IN ('user', 'integration'));
ALTER POLICY group_members_insert ON group_members
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND EXISTS (SELECT 1 FROM principals p
                            WHERE p.tenant_id = group_members.tenant_id AND p.id = group_members.principal_id
                              AND p.kind IN ('user', 'integration')));
ALTER POLICY org_unit_members_insert ON org_unit_members
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND EXISTS (SELECT 1 FROM principals p
                            WHERE p.tenant_id = org_unit_members.tenant_id AND p.id = org_unit_members.principal_id
                              AND p.kind IN ('user', 'integration')));

CREATE POLICY principals_app_insert ON principals FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind = 'app');
CREATE POLICY principals_app_update ON principals FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind = 'app')
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind = 'app');

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION acl2_tenant_ids() RETURNS trigger
    LANGUAGE plpgsql AS $$
DECLARE
    g uuid[]; u uuid[]; o uuid[];
    n_found int;
    col text; ptr text;
BEGIN
    SELECT array_agg(DISTINCT x::uuid) INTO g FROM (
        SELECT jsonb_path_query(NEW.rules, 'lax $.**.groups[*]') #>> '{}' x
        UNION ALL SELECT jsonb_path_query(NEW.rules, 'lax $.** ? (@.column == "assignment_group_id" && exists(@.values)).values[*]') #>> '{}'
        UNION ALL SELECT jsonb_path_query(NEW.masks, 'lax $.**.groups[*]') #>> '{}') s;
    SELECT array_agg(DISTINCT x::uuid) INTO u FROM (
        SELECT jsonb_path_query(NEW.rules, 'lax $.**.users[*]') #>> '{}' x
        UNION ALL SELECT jsonb_path_query(NEW.rules, 'lax $.** ? ((@.column == "requester_id" || @.column == "assignee_id") && exists(@.values)).values[*]') #>> '{}'
        UNION ALL SELECT jsonb_path_query(NEW.masks, 'lax $.**.users[*]') #>> '{}') s;
    -- of is an array of ids or the string "caller"; type() does not unwrap.
    SELECT array_agg(DISTINCT x::uuid) INTO o FROM (
        SELECT jsonb_path_query(NEW.rules, 'lax $.**.under ? (@.of.type() == "array").of[*]') #>> '{}' x) s;
    IF g IS NOT NULL THEN
        SELECT count(*) INTO n_found FROM public.groups
        WHERE tenant_id = NEW.tenant_id AND deleted_at IS NULL AND id = ANY (g);
        IF n_found = cardinality(g) THEN g := NULL; END IF;
    END IF;
    IF u IS NOT NULL THEN
        -- An app or an agent is nobody an access rule can name (ADR-007-E4).
        SELECT count(*) INTO n_found FROM public.principals
        WHERE tenant_id = NEW.tenant_id AND deleted_at IS NULL AND kind <> 'app' AND id = ANY (u);
        IF n_found = cardinality(u) THEN u := NULL; END IF;
    END IF;
    IF o IS NOT NULL THEN
        SELECT count(*) INTO n_found FROM public.org_units
        WHERE tenant_id = NEW.tenant_id AND deleted_at IS NULL AND id = ANY (o);
        IF n_found = cardinality(o) THEN o := NULL; END IF;
    END IF;
    IF g IS NULL AND u IS NULL AND o IS NULL THEN
        RETURN NULL;
    END IF;
    -- The first foreign id: rules before masks, then by pointer (C
    -- collation), the order the route sorts its problems in.
    SELECT s.col, s.pointer INTO col, ptr FROM (
        SELECT 'rules' col, r.* FROM public.acl2_id_pointers(NEW.rules) r
        UNION ALL SELECT 'masks', m.* FROM public.acl2_id_pointers(NEW.masks) m) s
    WHERE CASE s.kind
          WHEN 'group' THEN NOT EXISTS (SELECT 1 FROM public.groups x
              WHERE x.tenant_id = NEW.tenant_id AND x.deleted_at IS NULL AND x.id = s.id::uuid)
          WHEN 'org_unit' THEN NOT EXISTS (SELECT 1 FROM public.org_units x
              WHERE x.tenant_id = NEW.tenant_id AND x.deleted_at IS NULL AND x.id = s.id::uuid)
          ELSE NOT EXISTS (SELECT 1 FROM public.principals x
              WHERE x.tenant_id = NEW.tenant_id AND x.deleted_at IS NULL AND x.kind <> 'app' AND x.id = s.id::uuid) END
    ORDER BY s.col = 'masks', s.pointer COLLATE "C"
    LIMIT 1;
    RAISE EXCEPTION 'acl_versions: an id is not a live group or user (or org unit) of the tenant'
        USING ERRCODE = 'check_violation', SCHEMA = 'public', TABLE = 'acl_versions',
              DETAIL = jsonb_build_object('column', coalesce(col, 'rules'), 'code', 'foreign_id',
                                          'pointer', coalesce(ptr, ''))::text;
END
$$;
-- +goose StatementEnd

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM principals WHERE kind = 'app') THEN
        RAISE EXCEPTION 'principals has app rows: the older schema requires a Keycloak id on every member of staff and has no kind app'
            USING ERRCODE = 'object_in_use',
                  HINT = 'There is no rollback after the first installed app (ADR-025). Uninstall the apps and fix forward.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE principals FORCE ROW LEVEL SECURITY;

DROP POLICY principals_app_update ON principals;
DROP POLICY principals_app_insert ON principals;

ALTER POLICY principals_groupsync_select ON principals
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind <> 'external');
ALTER POLICY principals_insert ON principals
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind <> 'external');
ALTER POLICY principals_update ON principals
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind <> 'external')
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind <> 'external');
ALTER POLICY group_members_insert ON group_members
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND EXISTS (SELECT 1 FROM principals p
                            WHERE p.tenant_id = group_members.tenant_id AND p.id = group_members.principal_id
                              AND p.kind <> 'external'));
ALTER POLICY org_unit_members_insert ON org_unit_members
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND EXISTS (SELECT 1 FROM principals p
                            WHERE p.tenant_id = org_unit_members.tenant_id AND p.id = org_unit_members.principal_id
                              AND p.kind <> 'external'));

ALTER TABLE principals
    DROP CONSTRAINT principals_external_keycloak_check,
    DROP CONSTRAINT principals_kind_check,
    ADD CONSTRAINT principals_kind_check CHECK (kind IN ('user', 'integration', 'external')) NOT VALID,
    ADD CONSTRAINT principals_external_keycloak_check CHECK ((kind = 'external') = (keycloak_user_id IS NULL)) NOT VALID;

-- 20261121000100's text: a rule may name any live principal.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION acl2_tenant_ids() RETURNS trigger
    LANGUAGE plpgsql AS $$
DECLARE
    g uuid[]; u uuid[]; o uuid[];
    n_found int;
    col text; ptr text;
BEGIN
    SELECT array_agg(DISTINCT x::uuid) INTO g FROM (
        SELECT jsonb_path_query(NEW.rules, 'lax $.**.groups[*]') #>> '{}' x
        UNION ALL SELECT jsonb_path_query(NEW.rules, 'lax $.** ? (@.column == "assignment_group_id" && exists(@.values)).values[*]') #>> '{}'
        UNION ALL SELECT jsonb_path_query(NEW.masks, 'lax $.**.groups[*]') #>> '{}') s;
    SELECT array_agg(DISTINCT x::uuid) INTO u FROM (
        SELECT jsonb_path_query(NEW.rules, 'lax $.**.users[*]') #>> '{}' x
        UNION ALL SELECT jsonb_path_query(NEW.rules, 'lax $.** ? ((@.column == "requester_id" || @.column == "assignee_id") && exists(@.values)).values[*]') #>> '{}'
        UNION ALL SELECT jsonb_path_query(NEW.masks, 'lax $.**.users[*]') #>> '{}') s;
    -- of is an array of ids or the string "caller"; type() does not unwrap.
    SELECT array_agg(DISTINCT x::uuid) INTO o FROM (
        SELECT jsonb_path_query(NEW.rules, 'lax $.**.under ? (@.of.type() == "array").of[*]') #>> '{}' x) s;
    IF g IS NOT NULL THEN
        SELECT count(*) INTO n_found FROM public.groups
        WHERE tenant_id = NEW.tenant_id AND deleted_at IS NULL AND id = ANY (g);
        IF n_found = cardinality(g) THEN g := NULL; END IF;
    END IF;
    IF u IS NOT NULL THEN
        SELECT count(*) INTO n_found FROM public.principals
        WHERE tenant_id = NEW.tenant_id AND deleted_at IS NULL AND id = ANY (u);
        IF n_found = cardinality(u) THEN u := NULL; END IF;
    END IF;
    IF o IS NOT NULL THEN
        SELECT count(*) INTO n_found FROM public.org_units
        WHERE tenant_id = NEW.tenant_id AND deleted_at IS NULL AND id = ANY (o);
        IF n_found = cardinality(o) THEN o := NULL; END IF;
    END IF;
    IF g IS NULL AND u IS NULL AND o IS NULL THEN
        RETURN NULL;
    END IF;
    -- The first foreign id: rules before masks, then by pointer (C
    -- collation), the order the route sorts its problems in.
    SELECT s.col, s.pointer INTO col, ptr FROM (
        SELECT 'rules' col, r.* FROM public.acl2_id_pointers(NEW.rules) r
        UNION ALL SELECT 'masks', m.* FROM public.acl2_id_pointers(NEW.masks) m) s
    WHERE CASE s.kind
          WHEN 'group' THEN NOT EXISTS (SELECT 1 FROM public.groups x
              WHERE x.tenant_id = NEW.tenant_id AND x.deleted_at IS NULL AND x.id = s.id::uuid)
          WHEN 'org_unit' THEN NOT EXISTS (SELECT 1 FROM public.org_units x
              WHERE x.tenant_id = NEW.tenant_id AND x.deleted_at IS NULL AND x.id = s.id::uuid)
          ELSE NOT EXISTS (SELECT 1 FROM public.principals x
              WHERE x.tenant_id = NEW.tenant_id AND x.deleted_at IS NULL AND x.id = s.id::uuid) END
    ORDER BY s.col = 'masks', s.pointer COLLATE "C"
    LIMIT 1;
    RAISE EXCEPTION 'acl_versions: an id is not a live group or user (or org unit) of the tenant'
        USING ERRCODE = 'check_violation', SCHEMA = 'public', TABLE = 'acl_versions',
              DETAIL = jsonb_build_object('column', coalesce(col, 'rules'), 'code', 'foreign_id',
                                          'pointer', coalesce(ptr, ''))::text;
END
$$;
-- +goose StatementEnd
