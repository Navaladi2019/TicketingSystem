-- TICK-1266 (S23, PLAN-005-A3 T-A3-1; ADR-004-A3 A3-2 to A3-7, A3-9, A3-11;
-- RFC-026 rev 1 §4.1): the platform audit sink, platform_audit_log, and its
-- commit check on embedding_client_registry.
--
-- platform_audit_log is a global table (db/global-tables.yaml): it has no
-- tenant_id and no FK to tenants, so an entry outlives an offboarded tenant.
-- It is written and read only by nava_onboard (db/grants.yaml). audit_log,
-- audit_chain_head and their policies and triggers are not touched (PA-10).
--
-- Indexes (A3-3): platform_audit_log_pkey (id) and platform_audit_log_commit_key
-- UNIQUE (txid, subject_type, subject_key, action), both backing constraints,
-- and no other. The commit-check probe (txid, subject_type, subject_key) is
-- an Index Only Scan on the first three columns of _commit_key: 0.02 ms at
-- 10^5 rows, and the generic plan holds on a never-analysed table
-- (docs/adr/ADR-004/spikes/postgres/rfc-026/pg-q2-commit-check-and-indexes.md).
-- About 10^4 rows a year, 20 MB of heap after ten: no partitioning.
--
-- Append-only (A3-5), for every role, the owner included:
--   * platform_audit_log_insert_assert, BEFORE INSERT FOR EACH ROW: occurred_at
--     must be now() and txid pg_current_xact_id(). No migrator exemption: the
--     owner has no INSERT policy, so it could never use one (spike F7).
--   * platform_audit_log_append_only, BEFORE UPDATE OR DELETE OR TRUNCATE FOR
--     EACH STATEMENT: raises 42501. Statement-level, because a row guard never
--     fires when FORCE RLS leaves the owner 0 rows, and TRUNCATE has no rows
--     (spike T1, T1b, T7).
--   Both are SECURITY INVOKER and owned by nava_migrator. The catalogue gate
--   pins both enabled (C3, internal/db/catalog). A disable / tamper /
--   re-enable inside one migration is AR-TICK-1260-01.
--
-- RLS (A3-6): ENABLE + FORCE with exactly two policies, both TO nava_onboard,
-- both on the A.3 allow-list (catalog.AllowList) and pinned (C1). A role
-- granted access by mistake still reads 0 rows.
--
-- Commit check (A3-9): platform_audit_commit_check(subject_type, key_column),
-- a deferred SECURITY INVOKER constraint trigger written like
-- audit_commit_check: at COMMIT it requires an entry with this transaction's
-- txid, the subject type and subject_key = key::text; DELETE reads OLD. One
-- entry covers every checked row of that subject in the transaction. The
-- probe runs as the committing role, so only a role that can read the log
-- (nava_onboard, or a superuser) can commit a checked write: exactly the
-- registry's writers. Attached here to embedding_client_registry (A3-11),
-- listed under platform: in db/audited-tables.yaml.
--
-- Locks: creating the table locks nothing existing. The trigger attach takes
-- SHARE ROW EXCLUSIVE on embedding_client_registry under lock_timeout 5s; the
-- registry is empty until the operator route (TICK-814) ships.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE platform_audit_log (
    id           uuid        NOT NULL,
    occurred_at  timestamptz NOT NULL DEFAULT now(),
    txid         xid8        NOT NULL DEFAULT pg_current_xact_id(),
    action       text        NOT NULL,
    subject_type text        NOT NULL,
    subject_key  text        NOT NULL,
    actor_system text        NOT NULL,
    source       text        NOT NULL,
    request_id   text,
    detail       json,
    CONSTRAINT platform_audit_log_pkey PRIMARY KEY (id),
    CONSTRAINT platform_audit_log_commit_key UNIQUE (txid, subject_type, subject_key, action),
    CONSTRAINT platform_audit_log_action_check CHECK (action IN ('create', 'update', 'state_change', 'delete')),
    CONSTRAINT platform_audit_log_subject_type_check CHECK (subject_type IN ('embedding_client_registry', 'tenant')),
    CONSTRAINT platform_audit_log_source_check CHECK (source IN ('onboarding', 'system')),
    CONSTRAINT platform_audit_log_subject_key_check CHECK (length(subject_key) BETWEEN 1 AND 255),
    CONSTRAINT platform_audit_log_text_nonempty_check CHECK (actor_system <> '' AND request_id <> ''),
    CONSTRAINT platform_audit_log_detail_size_check CHECK (octet_length(detail::text) <= 65536)
);

ALTER TABLE platform_audit_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE platform_audit_log FORCE ROW LEVEL SECURITY;
CREATE POLICY platform_audit_log_onboard_select ON platform_audit_log FOR SELECT TO nava_onboard USING (true);
CREATE POLICY platform_audit_log_onboard_insert ON platform_audit_log FOR INSERT TO nava_onboard WITH CHECK (true);

-- +goose StatementBegin
CREATE FUNCTION platform_audit_log_insert_assert() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    IF NEW.occurred_at IS DISTINCT FROM now() OR NEW.txid IS DISTINCT FROM pg_current_xact_id() THEN
        RAISE EXCEPTION 'platform_audit_log: occurred_at and txid are set by the database, not the writer'
            USING ERRCODE = '42501', TABLE = TG_TABLE_NAME, SCHEMA = TG_TABLE_SCHEMA,
                  HINT = 'Leave occurred_at and txid to their defaults.';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION platform_audit_log_append_only() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    RAISE EXCEPTION 'platform_audit_log is append-only: % refused', TG_OP
        USING ERRCODE = '42501', TABLE = TG_TABLE_NAME, SCHEMA = TG_TABLE_SCHEMA;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER platform_audit_log_insert_assert BEFORE INSERT ON platform_audit_log
    FOR EACH ROW EXECUTE FUNCTION platform_audit_log_insert_assert();
CREATE TRIGGER platform_audit_log_append_only BEFORE UPDATE OR DELETE OR TRUNCATE ON platform_audit_log
    FOR EACH STATEMENT EXECUTE FUNCTION platform_audit_log_append_only();

-- +goose StatementBegin
CREATE FUNCTION platform_audit_commit_check() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
DECLARE
    v_key  text;
    v_type text := TG_ARGV[0];
    v_txid xid8 := pg_current_xact_id();
BEGIN
    IF TG_NARGS <> 2 THEN
        RAISE EXCEPTION 'platform_audit_commit_check on %: want (subject_type, key_column), got % arguments',
            TG_TABLE_NAME, TG_NARGS USING ERRCODE = '39P01';
    END IF;
    IF TG_OP = 'DELETE' THEN
        EXECUTE format('SELECT ($1).%I::text', TG_ARGV[1]) INTO v_key USING OLD;
    ELSE
        EXECUTE format('SELECT ($1).%I::text', TG_ARGV[1]) INTO v_key USING NEW;
    END IF;
    PERFORM 1 FROM platform_audit_log
     WHERE txid = v_txid AND subject_type = v_type AND subject_key = v_key
     LIMIT 1;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'platform_audit_missing: % % written without a platform audit entry in this transaction',
            TG_TABLE_NAME, v_type
            USING ERRCODE = '23514', CONSTRAINT = TG_NAME, TABLE = TG_TABLE_NAME, SCHEMA = TG_TABLE_SCHEMA,
                  HINT = 'Write the platform_audit_log entry as nava_onboard in the same transaction.';
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER embedding_client_registry_platform_audit_commit_check
    AFTER INSERT OR UPDATE OR DELETE ON embedding_client_registry
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('embedding_client_registry', 'client_id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP TRIGGER embedding_client_registry_platform_audit_commit_check ON embedding_client_registry;
DROP FUNCTION platform_audit_commit_check();
DROP TABLE platform_audit_log;
DROP FUNCTION platform_audit_log_append_only();
DROP FUNCTION platform_audit_log_insert_assert();
