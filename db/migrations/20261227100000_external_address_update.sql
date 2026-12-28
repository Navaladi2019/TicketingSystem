-- TICK-1836 (ADR-017-E5 E5-3): nava_portal saves the address a company sign-in
-- brings, when it changed. Every switch on a mail domain reads the saved one.
--
-- Two UPDATE policies. The columns, principals.email and
-- external_identity.email_domain, are granted in db/grants.yaml, and
-- catalog.PinnedTenantPolicies pins both predicates. Only the address of
-- someone who signs in at a company changes: that of an emailed-code person is
-- who they are, and a guest has none.
--
-- Locks: CREATE POLICY and DROP POLICY take ACCESS EXCLUSIVE on principals and
-- external_identity until COMMIT; nothing is read or rewritten. lock_timeout
-- bounds each wait for one.
--
-- Order: this migration, then nava-portal. Without the policies a sign-in
-- whose address changed fails with 500; the older nava-portal never updates
-- either column. No backfill: an address is known only when its person signs in.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE POLICY principals_external_address_update ON principals FOR UPDATE TO nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind = 'external'
        AND EXISTS (SELECT 1 FROM external_identity i
                    WHERE i.tenant_id = principals.tenant_id AND i.principal_id = principals.id AND i.method = 'oidc'))
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND kind = 'external'
        AND EXISTS (SELECT 1 FROM external_identity i
                    WHERE i.tenant_id = principals.tenant_id AND i.principal_id = principals.id AND i.method = 'oidc'));

CREATE POLICY external_identity_address_update ON external_identity FOR UPDATE TO nava_portal
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND method = 'oidc')
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND method = 'oidc');

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP POLICY external_identity_address_update ON external_identity;
DROP POLICY principals_external_address_update ON principals;
