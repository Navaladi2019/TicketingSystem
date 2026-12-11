-- TICK-1510 (S68, P17-01, ADR-017 D2 and Annex): row-level security hides
-- outside users (principals rows of kind 'external') from group sync. Such a
-- row has no Keycloak id, so group sync would fail to read it, and a tenant
-- whose sync fails keeps the access of staff who left. This ships before the
-- first such row can exist (P17-03).
--
--   principals_select            nava_app, nava_worker: unchanged predicate;
--                                nava_groupsync leaves it
--   principals_groupsync_select  new: nava_groupsync, never an external row
--   principals_insert, _update   nava_groupsync: never an external row, nor
--                                one it would turn into one
--
-- The last three are pinned in internal/db/catalog (pinnedTenantPolicies).
-- kind is NOT NULL, so kind <> 'external' is never NULL.
--
-- Catalogue-only: no scan, no rewrite, no index. A brief ACCESS EXCLUSIVE
-- lock on principals, bounded by lock_timeout. principals_pkey and
-- principals_keycloak_user_key still back the tenant predicate; the kind
-- test is a filter, and no row is filtered out today.
--
-- Down restores the policies of before. It is safe until the first outside
-- user exists (story S70); after that it stops that tenant's group sync for a
-- nava-groupsync built before TICK-1510.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE POLICY principals_groupsync_select ON principals FOR SELECT TO nava_groupsync
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind <> 'external');
ALTER POLICY principals_select ON principals TO nava_app, nava_worker;
ALTER POLICY principals_insert ON principals
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind <> 'external');
ALTER POLICY principals_update ON principals
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind <> 'external')
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind <> 'external');

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER POLICY principals_update ON principals
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
ALTER POLICY principals_insert ON principals
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
ALTER POLICY principals_select ON principals TO nava_app, nava_groupsync, nava_worker;
DROP POLICY principals_groupsync_select ON principals;
