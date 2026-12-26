-- +goose Up
SET LOCAL lock_timeout = '5s';
CREATE POLICY s56_ed_sel ON entity_definitions FOR SELECT TO nava_onboard USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('provisioning','active','suspended')));
CREATE POLICY s56_edv_sel ON entity_definition_versions FOR SELECT TO nava_onboard USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('provisioning','active','suspended')));
CREATE POLICY s56_ed_upd ON entity_definitions FOR UPDATE TO nava_onboard
  USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state = 'provisioning'))
  WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state = 'provisioning'));
CREATE POLICY s56_acl_sel ON acl_versions FOR SELECT TO nava_onboard USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state = 'provisioning'));
CREATE POLICY s56_acl_ins ON acl_versions FOR INSERT TO nava_onboard WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
  AND tenant_id IN (SELECT id FROM tenants WHERE state = 'provisioning') AND version = 1 AND published_by IS NULL AND change_request_id IS NULL);
CREATE POLICY s56_rif_sel ON record_index_fields FOR SELECT TO nava_onboard USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('provisioning','active','suspended')));
CREATE POLICY s56_rif_ins ON record_index_fields FOR INSERT TO nava_onboard WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state = 'provisioning'));
CREATE POLICY s56_rif_upd ON record_index_fields FOR UPDATE TO nava_onboard
  USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('active','suspended')))
  WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('active','suspended')));
CREATE POLICY s56_ob_sel ON outbox FOR SELECT TO nava_onboard USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('provisioning','active','suspended'))
  AND kind IN ('field_index.backfill','field_index.promote','field_index.demote'));
CREATE POLICY s56_ob_ins_bf ON outbox FOR INSERT TO nava_onboard WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
  AND tenant_id IN (SELECT id FROM tenants WHERE state = 'provisioning') AND kind = 'field_index.backfill');
CREATE POLICY s56_ob_ins_pd ON outbox FOR INSERT TO nava_onboard WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
  AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('active','suspended')) AND kind IN ('field_index.promote','field_index.demote'));
CREATE POLICY s56_tag_sel ON tenant_admin_group FOR SELECT TO nava_onboard USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
  AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('active','suspended')));
CREATE POLICY s56_gm_sel ON group_members FOR SELECT TO nava_onboard USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('provisioning','active','suspended'))
  AND group_id IN (SELECT g.group_id FROM tenant_admin_group g));
CREATE POLICY s56_p_sel ON principals FOR SELECT TO nava_onboard USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('provisioning','active','suspended')) AND kind = 'user');
CREATE TABLE operator_idempotency_keys (
  tenant_id uuid NOT NULL, principal_id uuid NOT NULL, key text NOT NULL, request_hash bytea NOT NULL,
  state text NOT NULL DEFAULT 'in_flight', response_status smallint, response_body bytea,
  created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL,
  PRIMARY KEY (tenant_id, principal_id, key));
ALTER TABLE operator_idempotency_keys ENABLE ROW LEVEL SECURITY;
ALTER TABLE operator_idempotency_keys FORCE ROW LEVEL SECURITY;
CREATE POLICY oik_all ON operator_idempotency_keys FOR ALL TO nava_onboard USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('provisioning','active','suspended')))
  WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state IN ('provisioning','active','suspended')));
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION record_index_fields_slot_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $f$
BEGIN -- REV1
    IF current_user = 'nava_onboard' THEN
      IF (OLD.state='ready' AND OLD.storage='side' AND OLD.slot IS NULL AND NEW.state='promoting' AND NEW.slot IS NOT NULL)
        OR (OLD.state='ready' AND OLD.slot IS NOT NULL AND NEW.state='demoting' AND NEW.slot IS NOT DISTINCT FROM OLD.slot) THEN RETURN NEW; END IF;
      RAISE EXCEPTION 'slot guard onboard' USING ERRCODE='insufficient_privilege';
    END IF;
    IF current_user = 'nava_app' AND NOT (OLD.state = 'ready' AND OLD.storage = 'side' AND OLD.slot IS NULL
                AND NEW.state = 'promoting' AND NEW.slot IS NOT NULL) THEN
        RAISE EXCEPTION 'slot guard app' USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd
DROP TRIGGER record_index_fields_slot_guard ON record_index_fields;
CREATE TRIGGER record_index_fields_slot_guard BEFORE UPDATE OF slot, state ON record_index_fields FOR EACH ROW
  WHEN (OLD.slot IS DISTINCT FROM NEW.slot OR current_user = 'nava_onboard') EXECUTE FUNCTION record_index_fields_slot_guard();
-- +goose Down
SELECT 1;
