-- TICK-810 (S23 P8-05; ADR-007 D2, D13; PLAN-008 contract C4; RFC-017 I1, Q2):
-- the host-app registry and the tenant opt-in.
--
-- embedding_client_registry is a platform table (db/global-tables.yaml): one
-- row per host app, a Keycloak client the operator created. It holds no
-- tenant data, so it carries no tenant_id and no RLS; db/grants.yaml alone
-- decides who reaches it.
--
-- RFC-017 Q2, answered: the existing operator pattern, no allow-list change.
-- The operator route (POST /api/v1/operator/embedding-clients, TICK-814) runs
-- on nava-onboard behind operator-token authentication (D-P12) and writes
-- through its nava_onboard pool, as the tenant limits route does
-- (AR-TICK-916-01). nava_onboard is the registry's only writer: INSERT and
-- SELECT, no UPDATE or DELETE (retiring a client is a later route's grant).
-- nava_app may only read the four public columns (the tenant PUT's "not
-- registered or retired" check, TICK-815). With no RLS there is no policy, so
-- nothing joins the A.3 allow-list (catalog.AllowList) and no tenant
-- predicate is weakened.
--
-- embedding_client is a tenant table: ENABLE + FORCE RLS, one policy per
-- command, TO nava_app only, each testing exactly app.tenant_id. nava_app
-- SELECTs, INSERTs and UPDATEs its own tenant's rows; it never DELETEs
-- (disable is state = 'disabled'). UPDATE leaves the key (tenant_id,
-- client_id), id and the set-once columns alone.
--
-- id is the row's audit subject (subject_type embedding_client, R2): one
-- tenant has many clients, so the tenant id (tenant_limits' subject) would
-- merge their version chains. It is not indexed: nothing looks a row up by
-- it. The commit check is attached by TICK-815 with the PUT route that
-- writes the entry (db/audited-tables.yaml, attached: false), as
-- record_shares waits for its route.
--
-- Indexes: embedding_client_key (tenant_id, client_id) is the primary key and
-- the one index. It serves the client gate's per-request lookup
-- (SELECT state, allowed_origins, rate_limit_share FROM embedding_client
-- WHERE client_id = $1, tenant from RLS: one index probe), the PUT's upsert
-- and conflict target. The foreign key to the registry needs no index on
-- client_id: registry rows are never deleted and client_id never changes
-- (no UPDATE or DELETE grant on either side).
--
-- New, empty tables: only the foreign keys to tenants and principals take a
-- lock on an existing table (SHARE ROW EXCLUSIVE, milliseconds).

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE embedding_client_registry (
    client_id    text        NOT NULL,
    display_name text        NOT NULL,
    kind         text        NOT NULL,
    state        text        NOT NULL DEFAULT 'active',
    created_at   timestamptz NOT NULL DEFAULT now(),
    created_by   text        NOT NULL,
    CONSTRAINT embedding_client_registry_pkey PRIMARY KEY (client_id),
    CONSTRAINT embedding_client_registry_client_id_check CHECK (length(client_id) BETWEEN 1 AND 255),
    CONSTRAINT embedding_client_registry_display_name_check CHECK (length(display_name) BETWEEN 1 AND 200),
    CONSTRAINT embedding_client_registry_kind_check CHECK (kind IN ('browser', 'integration')),
    CONSTRAINT embedding_client_registry_state_check CHECK (state IN ('active', 'retired')),
    CONSTRAINT embedding_client_registry_created_by_check CHECK (length(created_by) BETWEEN 1 AND 255)
);

CREATE TABLE embedding_client (
    tenant_id        uuid          NOT NULL,
    client_id        text          NOT NULL,
    id               uuid          NOT NULL DEFAULT gen_random_uuid(),
    allowed_origins  text[]        NOT NULL DEFAULT '{}',
    state            text          NOT NULL,
    rate_limit_share numeric(3, 2) NOT NULL DEFAULT 0.50,
    version          bigint        NOT NULL DEFAULT 1,
    created_by       uuid          NOT NULL,
    created_at       timestamptz   NOT NULL DEFAULT now(),
    updated_at       timestamptz   NOT NULL DEFAULT now(),
    CONSTRAINT embedding_client_key PRIMARY KEY (tenant_id, client_id),
    CONSTRAINT embedding_client_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT embedding_client_client_id_fkey FOREIGN KEY (client_id)
        REFERENCES embedding_client_registry (client_id),
    CONSTRAINT embedding_client_created_by_fkey FOREIGN KEY (tenant_id, created_by)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT embedding_client_state_check CHECK (state IN ('enabled', 'disabled')),
    CONSTRAINT embedding_client_rate_limit_share_check CHECK (rate_limit_share > 0 AND rate_limit_share <= 1),
    CONSTRAINT embedding_client_version_check CHECK (version >= 1),
    CONSTRAINT embedding_client_allowed_origins_check CHECK (array_position(allowed_origins, NULL) IS NULL)
);
ALTER TABLE embedding_client ENABLE ROW LEVEL SECURITY;
ALTER TABLE embedding_client FORCE ROW LEVEL SECURITY;

CREATE POLICY embedding_client_select ON embedding_client FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY embedding_client_insert ON embedding_client FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY embedding_client_update ON embedding_client FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP TABLE embedding_client;
DROP TABLE embedding_client_registry;
