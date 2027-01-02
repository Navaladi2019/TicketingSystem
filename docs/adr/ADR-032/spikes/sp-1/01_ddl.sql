-- SP-1 (TICK-2005): the RFC-066 section 7 tables, on top of the repo's own
-- migrations. Spike only: no audit, no triggers (the spike only reads).
\set ON_ERROR_STOP on
CREATE TABLE approval_request (
  tenant_id uuid NOT NULL, id uuid NOT NULL, record_id uuid NOT NULL,
  from_state text NOT NULL, to_state text NOT NULL, rule jsonb NOT NULL,
  content_format smallint NOT NULL, content_sha256 bytea NOT NULL, content_fields text[] NOT NULL,
  opened_by uuid, workflow_ref_id uuid, step_id uuid, signal_id uuid,
  state text NOT NULL CHECK (state IN ('pending','approved','refused','withdrawn','expired','replaced')),
  current_stage smallint NOT NULL, current_group_id uuid NOT NULL,
  created_at timestamptz NOT NULL, expires_at timestamptz NOT NULL,
  closed_by uuid, closed_at timestamptz, applied_version bigint,
  PRIMARY KEY (tenant_id, id),
  FOREIGN KEY (tenant_id, record_id) REFERENCES records (tenant_id, id),
  FOREIGN KEY (tenant_id, current_group_id) REFERENCES groups (tenant_id, id),
  FOREIGN KEY (tenant_id, opened_by) REFERENCES principals (tenant_id, id),
  CHECK ((applied_version IS NOT NULL) = (state = 'approved')));
CREATE TABLE approval_decision (
  tenant_id uuid NOT NULL, request_id uuid NOT NULL, principal_id uuid NOT NULL,
  stage smallint NOT NULL, decision text NOT NULL, fields_hidden boolean NOT NULL, decided_at timestamptz NOT NULL,
  PRIMARY KEY (tenant_id, request_id, principal_id),
  FOREIGN KEY (tenant_id, request_id) REFERENCES approval_request (tenant_id, id),
  FOREIGN KEY (tenant_id, principal_id) REFERENCES principals (tenant_id, id));
CREATE TABLE approval_excluded (
  tenant_id uuid NOT NULL, request_id uuid NOT NULL, principal_id uuid NOT NULL, reason text NOT NULL,
  PRIMARY KEY (tenant_id, request_id, principal_id),
  FOREIGN KEY (tenant_id, request_id) REFERENCES approval_request (tenant_id, id),
  FOREIGN KEY (tenant_id, principal_id) REFERENCES principals (tenant_id, id));
DO $$DECLARE t text; c text := $c$tenant_id = (NULLIF(current_setting('app.tenant_id', true), ''))::uuid$c$; BEGIN
  FOREACH t IN ARRAY ARRAY['approval_request','approval_decision','approval_excluded'] LOOP
    EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
    EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY', t);
    EXECUTE format('CREATE POLICY %I ON %I FOR SELECT TO nava_app, nava_worker USING (%s)', t || '_select', t, c);
    EXECUTE format('GRANT SELECT ON %I TO nava_app, nava_worker', t);
  END LOOP; END$$;
