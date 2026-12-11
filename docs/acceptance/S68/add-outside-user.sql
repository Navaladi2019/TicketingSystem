-- S68 kit (TICK-1510): adds one outside user to each of the seeded tenants A
-- and B. For a throwaway stack only, as the bootstrap superuser: it loosens
-- principals, because until story S69 (P17-03) the schema refuses such a row.
-- Safe to run twice. See README.md.
\set ON_ERROR_STOP on

BEGIN;
SET LOCAL lock_timeout = '5s';
ALTER TABLE principals DROP CONSTRAINT IF EXISTS principals_kind_check;
ALTER TABLE principals ALTER COLUMN keycloak_user_id DROP NOT NULL;
INSERT INTO principals (tenant_id, id, kind, keycloak_user_id, email, enabled, synced_at) VALUES
    ('00000000-0000-4000-8000-0000000000a1', '00000000-0000-4000-8000-0000000068a1', 'external', NULL, 'outside-a@example.test', true, now()),
    ('00000000-0000-4000-8000-0000000000b1', '00000000-0000-4000-8000-0000000068b1', 'external', NULL, 'outside-b@example.test', true, now())
ON CONFLICT (tenant_id, id) DO NOTHING;
COMMIT;

SELECT tenant_id, id, kind, keycloak_user_id, email, enabled FROM principals WHERE kind = 'external' ORDER BY tenant_id;
