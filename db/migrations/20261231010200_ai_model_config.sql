-- TICK-1348 (S37 P13-10; ADR-012 D7; ADR-023 D3; the Solution Architect's
-- decision on TICK-1330, 2026-12-31): the models a customer has set up. One row
-- per version of a model.
--
--   * A version is fixed: nava_app may update state only (db/grants.yaml), so a
--     change of address, model, region or price makes a new version, and a
--     running agent keeps the one it was pinned to.
--   * state: active is the version a job (role) uses now; the partial unique
--     index allows one per job. A new version first sets the old one to
--     superseded.
--   * Exactly one of base_url (the customer's own address) and installation_model
--     (a name from the installation's configuration) is set. model is empty for
--     the latter: the provider's own name stays in that configuration. region is
--     where the model runs; empty means not known.
--   * The prices are micro-units of the billing currency per million tokens.
--     Empty means unknown, not free; an installation model's price is in the
--     installation's configuration (D-13-22).
--   * role has a format and no list: the list is in code, so that a new job
--     needs no migration.
--   * credential_ref has no foreign key yet: TICK-1670 adds it.
--
-- Locks: SHARE ROW EXCLUSIVE on principals for the foreign key, which holds the
-- tenant too: writes of principals wait, reads go on. Down takes ACCESS
-- EXCLUSIVE on it.
--
-- Down refuses while a row exists.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE ai_model_config (
    tenant_id           uuid        NOT NULL,
    id                  uuid        NOT NULL DEFAULT gen_random_uuid(),
    version             int         NOT NULL,
    role                text        NOT NULL,
    adapter             text        NOT NULL,
    base_url            text,
    model               text,
    credential_ref      uuid,
    installation_model  text,
    region              text,
    price_input_micros  bigint,
    price_output_micros bigint,
    state               text        NOT NULL DEFAULT 'active',
    created_by          uuid        NOT NULL,
    created_at          timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT ai_model_config_pkey PRIMARY KEY (tenant_id, id, version),
    CONSTRAINT ai_model_config_created_by_fkey FOREIGN KEY (tenant_id, created_by) REFERENCES principals (tenant_id, id),
    CONSTRAINT ai_model_config_version_check CHECK (version >= 1),
    CONSTRAINT ai_model_config_role_check CHECK (role ~ '^[a-z][a-z0-9_]{0,62}$'),
    CONSTRAINT ai_model_config_adapter_check CHECK (adapter IN ('ai.openai_compatible')),
    CONSTRAINT ai_model_config_target_check CHECK (num_nonnulls(base_url, installation_model) = 1),
    CONSTRAINT ai_model_config_model_check CHECK ((model IS NULL) = (base_url IS NULL)),
    CONSTRAINT ai_model_config_price_input_check CHECK (price_input_micros >= 0),
    CONSTRAINT ai_model_config_price_output_check CHECK (price_output_micros >= 0),
    CONSTRAINT ai_model_config_prices_check CHECK ((price_input_micros IS NULL) = (price_output_micros IS NULL)),
    CONSTRAINT ai_model_config_installation_price_check CHECK (installation_model IS NULL OR price_input_micros IS NULL),
    CONSTRAINT ai_model_config_lengths_check CHECK (char_length(model) BETWEEN 1 AND 256
        AND char_length(base_url) BETWEEN 1 AND 2048 AND char_length(installation_model) BETWEEN 1 AND 256),
    CONSTRAINT ai_model_config_region_check CHECK (region ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    CONSTRAINT ai_model_config_state_check CHECK (state IN ('active', 'superseded'))
);
CREATE UNIQUE INDEX ai_model_config_active_role ON ai_model_config (tenant_id, role) WHERE state = 'active';
ALTER TABLE ai_model_config ENABLE ROW LEVEL SECURITY;
ALTER TABLE ai_model_config FORCE ROW LEVEL SECURITY;
CREATE POLICY ai_model_config_select ON ai_model_config FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY ai_model_config_insert ON ai_model_config FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY ai_model_config_update ON ai_model_config FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE CONSTRAINT TRIGGER ai_model_config_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF state ON ai_model_config
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('ai_model_config', 'id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE ai_model_config NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM ai_model_config) THEN
        RAISE EXCEPTION 'ai_model_config has rows: a customer''s model settings are never dropped'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

DROP TABLE ai_model_config;
