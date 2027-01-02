-- SP-1 (TICK-1748), throwaway. RFC-052 section 4's tables on the migrated schema,
-- run as the superuser. app_execution has its final event row: RFC-052, plus
-- app_id and engine_losses (PLAN-026) and acted and unanswered (ADR-024-A1).
-- One column is ours: app_trigger.app_id. Without it the save would have to join
-- app_installation to fill app_execution.app_id.
SET client_min_messages = warning;

CREATE TABLE app (
    tenant_id  uuid NOT NULL,
    id         uuid NOT NULL,
    key        text NOT NULL,
    name       text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, key)
);

CREATE TABLE app_version (
    tenant_id   uuid NOT NULL,
    app_id      uuid NOT NULL,
    version     integer NOT NULL,
    manifest    jsonb NOT NULL,
    code        text NOT NULL,
    sha256      bytea NOT NULL,
    created_by  uuid NOT NULL,
    check_state text NOT NULL DEFAULT 'pending',
    check_code  text,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, app_id, version),
    FOREIGN KEY (tenant_id, app_id) REFERENCES app (tenant_id, id)
);

-- ADR-025's table isn't built yet: only what SP-1 needs of it.
CREATE TABLE app_installation (
    tenant_id    uuid NOT NULL,
    id           uuid NOT NULL,
    app_id       uuid NOT NULL,
    app_version  integer NOT NULL,
    state        text NOT NULL DEFAULT 'enabled',
    settings     jsonb NOT NULL DEFAULT '{}',
    records_ever boolean NOT NULL DEFAULT false,
    PRIMARY KEY (tenant_id, id),
    FOREIGN KEY (tenant_id, app_id, app_version) REFERENCES app_version (tenant_id, app_id, version)
);

CREATE TABLE app_trigger (
    tenant_id            uuid NOT NULL,
    entity_definition_id uuid NOT NULL,
    event                text NOT NULL,
    installation_id      uuid NOT NULL,
    handler_key          text NOT NULL,
    app_id               uuid NOT NULL,
    app_version          integer NOT NULL,
    "when"               jsonb,
    fields               text[],
    PRIMARY KEY (tenant_id, entity_definition_id, event, installation_id, handler_key),
    FOREIGN KEY (tenant_id, installation_id) REFERENCES app_installation (tenant_id, id),
    CONSTRAINT app_trigger_event_check CHECK (event IN ('record.created', 'record.updated'))
);

CREATE TABLE app_schedule (
    tenant_id       uuid NOT NULL,
    installation_id uuid NOT NULL,
    handler_key     text NOT NULL,
    next_at         timestamptz NOT NULL,
    PRIMARY KEY (tenant_id, installation_id, handler_key)
);

CREATE TABLE app_clock_head (
    tenant_id      uuid PRIMARY KEY,
    next_outbox_id uuid,
    next_at        timestamptz
);

CREATE TABLE app_execution (
    tenant_id       uuid NOT NULL,
    id              uuid NOT NULL, -- UUIDv7, the id of its outbox row (D11)
    app_id          uuid,
    installation_id uuid,
    handler_key     text,
    app_version     integer,
    trigger_kind    text NOT NULL,
    record_id       uuid,
    origin_id       uuid,
    depth           smallint NOT NULL DEFAULT 0,
    trigger_at      timestamptz NOT NULL,
    changed_fields  text[],
    created_at      timestamptz NOT NULL DEFAULT now(),
    attempt         integer NOT NULL DEFAULT 0,
    engine_losses   integer NOT NULL DEFAULT 0,
    state           text NOT NULL DEFAULT 'open',
    outcome         text,
    acted           boolean NOT NULL DEFAULT false,
    unanswered      boolean NOT NULL DEFAULT false,
    PRIMARY KEY (tenant_id, id),
    CONSTRAINT app_execution_kind_check CHECK (trigger_kind IN ('event', 'schedule', 'manual', 'check', 'connection_test')),
    CONSTRAINT app_execution_event_check CHECK (trigger_kind <> 'event'
        OR num_nulls(record_id, origin_id, installation_id, handler_key, app_id, app_version) = 0),
    CONSTRAINT app_execution_state_check CHECK (state IN ('open', 'running', 'closed'))
);
CREATE UNIQUE INDEX app_execution_event_claim ON app_execution
    (tenant_id, installation_id, handler_key, record_id, origin_id) WHERE trigger_kind = 'event';
CREATE INDEX app_execution_purge ON app_execution (created_at);
CREATE INDEX app_execution_list ON app_execution (tenant_id, installation_id, id);

CREATE TABLE app_execution_content (
    tenant_id    uuid NOT NULL,
    execution_id uuid NOT NULL,
    kind         text NOT NULL CHECK (kind IN ('input', 'answer', 'kv')),
    item         text NOT NULL,
    content      bytea NOT NULL,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, execution_id, kind, item)
);

CREATE TABLE app_engine_slot (
    tenant_id     uuid NOT NULL,
    pool          text NOT NULL CHECK (pool IN ('engine', 'form')),
    slot          smallint NOT NULL,
    execution_id  uuid,
    running_until timestamptz NOT NULL DEFAULT '-infinity',
    PRIMARY KEY (tenant_id, pool, slot)
);

CREATE TABLE app_kv (
    tenant_id       uuid NOT NULL,
    installation_id uuid NOT NULL,
    key             text NOT NULL,
    value           jsonb NOT NULL,
    version         bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant_id, installation_id, key)
);

CREATE TABLE app_log (
    tenant_id       uuid NOT NULL,
    execution_id    uuid NOT NULL,
    installation_id uuid NOT NULL,
    text            text NOT NULL,
    created_at      timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, execution_id)
);

-- Forced row-level security with the platform's tenant expression, on every table.
DO $$
DECLARE
    t text;
    q constant text := $q$tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid$q$;
BEGIN
    FOREACH t IN ARRAY ARRAY['app', 'app_version', 'app_installation', 'app_trigger', 'app_schedule', 'app_clock_head',
        'app_execution', 'app_execution_content', 'app_engine_slot', 'app_kv', 'app_log'] LOOP
        EXECUTE format('ALTER TABLE %I OWNER TO nava_migrator', t);
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
        EXECUTE format('CREATE POLICY %I ON %I FOR SELECT TO nava_app, nava_worker USING (%s)', t || '_select', t, q);
        EXECUTE format('CREATE POLICY %I ON %I FOR INSERT TO nava_app, nava_worker WITH CHECK (%s)', t || '_insert', t, q);
    END LOOP;
END $$;

-- Only the rights a ticket save uses. created_at, acted, unanswered and
-- engine_losses are in no INSERT right, and changed_fields can't be read.
GRANT SELECT ON app_trigger TO nava_app, nava_worker;
GRANT INSERT (tenant_id, id, app_id, installation_id, handler_key, app_version, trigger_kind, record_id, origin_id, depth,
    trigger_at, changed_fields) ON app_execution TO nava_app, nava_worker;
GRANT SELECT (tenant_id, id, app_id, installation_id, handler_key, app_version, trigger_kind, record_id, origin_id, depth,
    trigger_at, created_at, attempt, state, outcome) ON app_execution TO nava_app, nava_worker;
CREATE POLICY app_execution_purge_select ON app_execution FOR SELECT TO nava_purge USING (created_at < now() - interval '768 hours');
CREATE POLICY app_execution_purge ON app_execution FOR DELETE TO nava_purge USING (created_at < now() - interval '768 hours');
GRANT SELECT (tenant_id, id, created_at), DELETE ON app_execution TO nava_purge;
