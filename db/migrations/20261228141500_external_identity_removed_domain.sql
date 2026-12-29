-- TICK-1918 (ADR-017-A1 "Order of work", RFC-059 section 4): correct once the
-- people a removed domain left with a wrong company. Until the release that
-- brings this, removing a domain from a customer company kept
-- external_identity.customer_id of the people at it.
--
-- Cleared, in every tenant: customer_id of each identity whose company no
-- longer has its email_domain, unless a personal invitation names that
-- company. "Personal" is what personalInvitationSQL in
-- internal/externalaccess/customers.go means: the same address, not withdrawn,
-- and used or not yet expired. Nobody's state or session changes.
--
-- Tenants: every join is on tenant_id. FORCE ROW LEVEL SECURITY binds the
-- owner too and would hide every row, so it is lifted for this transaction
-- only; no other session can see that, and a failure rolls it back. The
-- migration stops when any of the four tables still hides rows, instead of
-- clearing nobody without a word.
--
-- Locks: each ALTER takes ACCESS EXCLUSIVE until commit. The order is that of
-- the session check on every outside user's request (checkSQL in
-- internal/platform/portalsession/store.go), so the two never deadlock.
-- Administrators' requests, such as a domain removal, lock the other way
-- round. For them, lock_timeout keeps four waits under PostgreSQL's
-- deadlock_timeout (1 s): a blocked run gives up first, and the migrator tries
-- it again (it does so only after a lock timeout, never after a deadlock).
-- Once it has all four locks, reads and writes of these tables, principals
-- included, wait for one UPDATE over the outside users.
--
-- No audit entry: nobody took this action. The notice gives the number.

-- +goose Up

SET LOCAL lock_timeout = '200ms';

ALTER TABLE external_identity NO FORCE ROW LEVEL SECURITY;
ALTER TABLE principals NO FORCE ROW LEVEL SECURITY;
ALTER TABLE external_invitation NO FORCE ROW LEVEL SECURITY;
ALTER TABLE external_customer_domain NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
DECLARE
    hidden  text;
    cleared bigint;
BEGIN
    SELECT string_agg(t, ', ') INTO hidden
    FROM unnest(ARRAY['external_customer_domain', 'external_identity', 'external_invitation', 'principals']) AS t
    WHERE row_security_active(t);
    IF hidden IS NOT NULL THEN
        RAISE EXCEPTION 'row-level security hides rows of % from this migration', hidden
            USING HINT = 'Run it as the owner of the tables, unchanged: it lifts FORCE ROW LEVEL SECURITY itself.';
    END IF;

    UPDATE external_identity i SET customer_id = NULL
    FROM principals p
    WHERE p.tenant_id = i.tenant_id AND p.id = i.principal_id
      AND i.customer_id IS NOT NULL AND i.email_domain IS NOT NULL
      AND NOT EXISTS (
          SELECT 1 FROM external_customer_domain d
          WHERE d.tenant_id = i.tenant_id AND d.customer_id = i.customer_id AND d.domain = i.email_domain)
      AND NOT EXISTS (
          SELECT 1 FROM external_invitation v
          WHERE v.tenant_id = i.tenant_id AND v.customer_id = i.customer_id
            AND v.email = CASE WHEN i.method = 'email' THEN i.subject ELSE lower(p.email) END
            AND v.withdrawn_at IS NULL
            AND (v.used_at IS NOT NULL OR v.expires_at > statement_timestamp()));
    GET DIAGNOSTICS cleared = ROW_COUNT;
    RAISE NOTICE 'external_identity: % rows no longer name a company that lost their domain', cleared;
END
$$;
-- +goose StatementEnd

ALTER TABLE external_customer_domain FORCE ROW LEVEL SECURITY;
ALTER TABLE external_invitation FORCE ROW LEVEL SECURITY;
ALTER TABLE principals FORCE ROW LEVEL SECURITY;
ALTER TABLE external_identity FORCE ROW LEVEL SECURITY;

-- +goose Down

-- Changes no data: the wrong companies are not kept anywhere, and nobody
-- should get one back.
SELECT 1;
