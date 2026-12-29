-- RFC-059 section 6, on top of all migrations of d41ccf76. Run as the owner
-- role nava_migrator (the harness does SET ROLE), on empty tables: the indexes
-- are built online in the real migrations.
-- Started from ../postgres/rfc059-lock-schema.sql and ../postgres/rev-3/groups3.sql.
-- Where those differ from section 6, section 6 wins; "S6:" marks each place.

-- records: the stamp, its foreign key, two partial indexes, the statistic.
ALTER TABLE records ADD COLUMN shared_customer_id uuid,
    ADD CONSTRAINT records_shared_customer_fkey FOREIGN KEY (tenant_id, shared_customer_id)
        REFERENCES external_customer (tenant_id, id);
CREATE INDEX records_list_shared_customer ON records
    (tenant_id, entity_definition_id, shared_customer_id, updated_at DESC, id DESC)
    WHERE shared_customer_id IS NOT NULL;
CREATE INDEX records_list_shared_customer_state ON records
    (tenant_id, entity_definition_id, shared_customer_id, state DESC, updated_at DESC, id DESC)
    WHERE shared_customer_id IS NOT NULL;
-- S6: neither older file has the statistic.
CREATE STATISTICS records_shared_customer_mcv (mcv) ON entity_definition_id, shared_customer_id FROM records;
-- S6: the commit check watches the stamp. The rest of the list is 20261211070200's.
DROP TRIGGER records_audit_commit_check ON records;
CREATE CONSTRAINT TRIGGER records_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF version, schema_version, state, requester_id, assignee_id,
        assignment_group_id, org_unit_id, updated_at, data, dormant_data, causation_origin_id, causation_depth,
        shared_customer_id ON records
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('record', 'id');
-- S6: grants per column, not the older file's grants on every table.
GRANT UPDATE (shared_customer_id) ON records TO nava_app, nava_worker;

-- external_customer, external_identity.
ALTER TABLE external_customer ADD COLUMN share_tickets boolean NOT NULL DEFAULT false;
GRANT UPDATE (share_tickets) ON external_customer TO nava_app;
CREATE UNIQUE INDEX external_identity_person ON external_identity (tenant_id, principal_id);
CREATE UNIQUE INDEX external_identity_person_customer ON external_identity (tenant_id, principal_id, customer_id);
DROP INDEX external_identity_principal;
GRANT UPDATE (customer_id) ON external_identity TO nava_app;
GRANT SELECT (customer_id) ON external_identity TO nava_worker;

-- The three group tables.
CREATE TABLE external_customer_group (
    tenant_id   uuid   NOT NULL,
    id          uuid   NOT NULL,
    customer_id uuid   NOT NULL,
    name        text   NOT NULL,
    version     bigint NOT NULL DEFAULT 1,
    PRIMARY KEY (tenant_id, id),
    UNIQUE (tenant_id, id, customer_id),
    FOREIGN KEY (tenant_id, customer_id) REFERENCES external_customer (tenant_id, id)
);
CREATE UNIQUE INDEX external_customer_group_name ON external_customer_group (tenant_id, customer_id, lower(name));
CREATE TABLE external_customer_group_member (
    tenant_id    uuid        NOT NULL,
    group_id     uuid        NOT NULL,
    principal_id uuid        NOT NULL,
    customer_id  uuid        NOT NULL,
    added_by     uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, group_id, principal_id),
    CONSTRAINT member_group_fkey FOREIGN KEY (tenant_id, group_id, customer_id)
        REFERENCES external_customer_group (tenant_id, id, customer_id),
    CONSTRAINT member_identity_fkey FOREIGN KEY (tenant_id, principal_id, customer_id)
        REFERENCES external_identity (tenant_id, principal_id, customer_id)
);
CREATE INDEX external_customer_group_member_person ON external_customer_group_member (tenant_id, principal_id);
CREATE TABLE external_customer_group_right (
    tenant_id            uuid    NOT NULL,
    group_id             uuid    NOT NULL,
    entity_definition_id uuid    NOT NULL,
    can_reply            boolean NOT NULL DEFAULT false,
    move_states          text[]  NOT NULL DEFAULT '{}',
    PRIMARY KEY (tenant_id, group_id, entity_definition_id) INCLUDE (can_reply, move_states),
    CHECK (cardinality(move_states) <= 20 AND array_position(move_states, NULL) IS NULL
           AND octet_length(array_to_string(move_states, '')) <= 1000),
    FOREIGN KEY (tenant_id, group_id) REFERENCES external_customer_group (tenant_id, id),
    CONSTRAINT right_type_fkey FOREIGN KEY (tenant_id, entity_definition_id) REFERENCES entity_definitions (tenant_id, id)
) WITH (
    -- S6: the vacuum settings, which neither older file has.
    autovacuum_vacuum_scale_factor = 0, autovacuum_vacuum_threshold = 100,
    autovacuum_vacuum_insert_scale_factor = 0, autovacuum_vacuum_insert_threshold = 100
);

-- S6: NOT NULL and both foreign keys, which rfc059-lock-schema.sql left out.
CREATE TABLE external_unshare (
    tenant_id    uuid        NOT NULL,
    customer_id  uuid        NOT NULL,
    principal_id uuid        NOT NULL,
    requested_by uuid,
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, customer_id, principal_id),
    CONSTRAINT unshare_customer_fkey FOREIGN KEY (tenant_id, customer_id) REFERENCES external_customer (tenant_id, id),
    CONSTRAINT unshare_person_fkey FOREIGN KEY (tenant_id, principal_id) REFERENCES external_identity (tenant_id, principal_id)
);

DO $$ DECLARE t text; BEGIN
  FOREACH t IN ARRAY ARRAY['external_customer_group', 'external_customer_group_member', 'external_customer_group_right', 'external_unshare'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY %I ON %I TO nava_app USING (tenant_id = NULLIF(current_setting(''app.tenant_id'', true), '''')::uuid)', t || '_tenant', t);
  END LOOP;
END $$;
GRANT SELECT, INSERT, DELETE ON external_customer_group, external_customer_group_member, external_customer_group_right TO nava_app;
GRANT UPDATE (name, version) ON external_customer_group TO nava_app;
GRANT UPDATE (can_reply, move_states) ON external_customer_group_right TO nava_app;
GRANT SELECT, INSERT ON external_unshare TO nava_app;

-- The triggers on records, as rfc059-lock-schema.sql has them.
CREATE FUNCTION records_stamp_check() RETURNS trigger LANGUAGE plpgsql VOLATILE AS $$
DECLARE c uuid;
BEGIN
  IF TG_OP = 'UPDATE' AND NEW.shared_customer_id IS DISTINCT FROM OLD.shared_customer_id THEN
    RAISE EXCEPTION 'stamp can only be cleared' USING ERRCODE = 'check_violation';
  END IF;
  PERFORM pg_advisory_xact_lock_shared(hashtextextended('external_sharing:' || NEW.tenant_id::text, 0));
  SELECT customer_id INTO c FROM external_identity WHERE tenant_id = NEW.tenant_id AND principal_id = NEW.requester_id;
  IF TG_OP = 'INSERT' THEN
    IF NEW.created_by IS DISTINCT FROM NEW.requester_id OR c IS DISTINCT FROM NEW.shared_customer_id THEN
      RAISE EXCEPTION 'stamp is not the requester''s company' USING ERRCODE = 'check_violation';
    END IF;
  ELSIF c IS DISTINCT FROM NEW.shared_customer_id THEN
    NEW.shared_customer_id := NULL;
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER records_stamp_insert BEFORE INSERT ON records FOR EACH ROW
  WHEN (NEW.shared_customer_id IS NOT NULL) EXECUTE FUNCTION records_stamp_check();
CREATE TRIGGER records_stamp_update BEFORE UPDATE ON records FOR EACH ROW
  WHEN (NEW.shared_customer_id IS NOT NULL
        AND (NEW.shared_customer_id IS DISTINCT FROM OLD.shared_customer_id OR NEW.requester_id IS DISTINCT FROM OLD.requester_id))
  EXECUTE FUNCTION records_stamp_check();
