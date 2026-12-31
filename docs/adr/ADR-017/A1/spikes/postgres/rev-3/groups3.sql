\set ON_ERROR_STOP 1
-- RFC-059 rev 2 section 6: the three group tables
SET ROLE nava_migrator;
CREATE TABLE external_customer_group (tenant_id uuid NOT NULL, id uuid NOT NULL, customer_id uuid NOT NULL, name text NOT NULL, version bigint NOT NULL DEFAULT 1,
  PRIMARY KEY (tenant_id,id), UNIQUE (tenant_id,id,customer_id), FOREIGN KEY (tenant_id,customer_id) REFERENCES external_customer (tenant_id,id));
CREATE UNIQUE INDEX external_customer_group_name ON external_customer_group (tenant_id,customer_id,lower(name));
CREATE TABLE external_customer_group_member (tenant_id uuid NOT NULL, group_id uuid NOT NULL, principal_id uuid NOT NULL, customer_id uuid NOT NULL, added_by uuid, created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id,group_id,principal_id),
  CONSTRAINT member_group_fkey FOREIGN KEY (tenant_id,group_id,customer_id) REFERENCES external_customer_group (tenant_id,id,customer_id),
  CONSTRAINT member_identity_fkey FOREIGN KEY (tenant_id,principal_id,customer_id) REFERENCES external_identity (tenant_id,principal_id,customer_id));
CREATE INDEX external_customer_group_member_person ON external_customer_group_member (tenant_id,principal_id);
CREATE TABLE external_customer_group_right (tenant_id uuid NOT NULL, group_id uuid NOT NULL, entity_definition_id uuid NOT NULL, can_reply boolean NOT NULL DEFAULT false, move_states text[] NOT NULL DEFAULT '{}',
  PRIMARY KEY (tenant_id,group_id,entity_definition_id) INCLUDE (can_reply,move_states), CHECK (cardinality(move_states)<=20 AND array_position(move_states,NULL) IS NULL AND octet_length(array_to_string(move_states,''))<=1000),
  FOREIGN KEY (tenant_id,group_id) REFERENCES external_customer_group (tenant_id,id),
  CONSTRAINT right_type_fkey FOREIGN KEY (tenant_id,entity_definition_id) REFERENCES entity_definitions (tenant_id,id));
ALTER TABLE external_unshare ADD CONSTRAINT unshare_customer_fkey FOREIGN KEY (tenant_id,customer_id) REFERENCES external_customer (tenant_id,id);
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY array['external_customer_group','external_customer_group_member','external_customer_group_right'] LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t); EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
 EXECUTE format('CREATE POLICY p ON %I TO nava_app, nava_migrator USING (tenant_id = NULLIF(current_setting(''app.tenant_id'', true), '''')::uuid)',t);
 EXECUTE format('GRANT SELECT,INSERT,UPDATE,DELETE ON %I TO nava_app',t); END LOOP; END $$;
RESET ROLE;
SET ROLE nava_migrator; ALTER TABLE external_unshare ADD CONSTRAINT unshare_person_fkey FOREIGN KEY (tenant_id,principal_id) REFERENCES external_identity (tenant_id,principal_id); GRANT SELECT (tenant_id,principal_id), DELETE ON external_customer_group_member TO nava_erasure; ALTER POLICY p ON external_customer_group_member TO nava_app, nava_migrator, nava_erasure; RESET ROLE; GRANT CONNECT ON DATABASE nava TO nava_app,nava_worker,nava_erasure;
