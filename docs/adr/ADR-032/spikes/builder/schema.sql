-- Simplified tables for publishing a workflow and an approval rule together.
CREATE TABLE entity_definitions (id int PRIMARY KEY);
CREATE TABLE entity_action_versions (entity_id int REFERENCES entity_definitions, version int, doc jsonb, PRIMARY KEY (entity_id, version));
CREATE TABLE approval_guard (entity_id int REFERENCES entity_definitions, state text, PRIMARY KEY (entity_id, state));
CREATE TABLE workflow_definitions (key text PRIMARY KEY, entity_id int REFERENCES entity_definitions, current_version int, enabled bool DEFAULT true);
CREATE TABLE workflow_versions (key text REFERENCES workflow_definitions, version int, PRIMARY KEY (key, version));
CREATE TABLE workflow_drafts (key text PRIMARY KEY, version int, base_version int, state text, base jsonb, rule jsonb);
CREATE TABLE audit_chain_head (id int PRIMARY KEY, seq bigint);
CREATE TABLE audit_log (seq bigint PRIMARY KEY, what text);
INSERT INTO entity_definitions VALUES (1);
INSERT INTO entity_action_versions VALUES (1, 1, '{"rules":[1],"approvals":{"approved":{"need":1}}}');
INSERT INTO approval_guard VALUES (1, 'approved');
INSERT INTO workflow_definitions VALUES ('a', 1, 1), ('b', 1, 1);
INSERT INTO workflow_versions VALUES ('a', 1), ('b', 1);
INSERT INTO audit_chain_head VALUES (1, 0);

CREATE FUNCTION audit(w text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE s bigint; BEGIN
  UPDATE audit_chain_head SET seq = seq + 1 WHERE id = 1 RETURNING seq INTO s;
  INSERT INTO audit_log VALUES (s, w);
END $$;

-- Writes a new actions version with the rule of one state. The caller holds the type's row.
CREATE FUNCTION write_rule(st text, r jsonb) RETURNS void LANGUAGE plpgsql AS $$
DECLARE v int; d jsonb; BEGIN
  SELECT version, doc INTO v, d FROM entity_action_versions WHERE entity_id = 1 ORDER BY version DESC LIMIT 1;
  INSERT INTO entity_action_versions VALUES (1, v + 1, jsonb_set(d, ARRAY['approvals', st], r));
  DELETE FROM approval_guard WHERE entity_id = 1;
  INSERT INTO approval_guard SELECT 1, jsonb_object_keys(jsonb_set(d, ARRAY['approvals', st], r) -> 'approvals');
  PERFORM audit('actions');
END $$;

CREATE FUNCTION write_workflow(k text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE v int; BEGIN
  PERFORM 1 FROM workflow_definitions WHERE key = k FOR UPDATE;
  SELECT max(version) INTO v FROM workflow_versions WHERE key = k;
  INSERT INTO workflow_versions VALUES (k, v + 1);
  UPDATE workflow_definitions SET current_version = v + 1 WHERE key = k;
  PERFORM audit('workflow');
END $$;

-- The publish under test. rule_first = the order that was considered and dropped.
-- Statements in plpgsql (VOLATILE) each take a new snapshot, as in the Go store.
CREATE FUNCTION publish_both(k text, rule_first bool, late_error bool DEFAULT false) RETURNS text LANGUAGE plpgsql AS $$
DECLARE dr workflow_drafts; live jsonb; BEGIN
  PERFORM 1 FROM workflow_drafts WHERE key = k FOR UPDATE;
  SELECT * INTO dr FROM workflow_drafts WHERE key = k;
  IF dr.key IS NULL THEN RETURN 'no_draft'; END IF;
  PERFORM 1 FROM entity_definitions WHERE id = 1 FOR NO KEY UPDATE;
  SELECT doc #> ARRAY['approvals', dr.state] INTO live FROM entity_action_versions WHERE entity_id = 1 ORDER BY version DESC LIMIT 1;
  IF live IS DISTINCT FROM dr.base THEN RETURN 'approval_rule_changed'; END IF;
  IF rule_first THEN PERFORM write_rule(dr.state, dr.rule); PERFORM pg_sleep(0.002); PERFORM write_workflow(k);
  ELSE PERFORM write_workflow(k); PERFORM pg_sleep(0.002); PERFORM write_rule(dr.state, dr.rule); END IF;
  IF late_error THEN RAISE EXCEPTION 'late problem'; END IF;
  DELETE FROM workflow_drafts WHERE key = k;
  RETURN 'published';
END $$;

-- What runs beside it today.
CREATE FUNCTION publish_actions() RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  PERFORM 1 FROM entity_definitions WHERE id = 1 FOR NO KEY UPDATE;
  PERFORM write_rule('other', to_jsonb((random() * 1000)::int));
END $$;
CREATE FUNCTION switch_workflow(k text) RETURNS void LANGUAGE plpgsql AS $$
BEGIN
  PERFORM 1 FROM workflow_definitions WHERE key = k FOR UPDATE;
  PERFORM pg_sleep(0.002);
  UPDATE workflow_definitions SET enabled = NOT enabled WHERE key = k;
  PERFORM audit('switch');
END $$;
-- Makes a fresh draft of k based on the rule in force, then publishes it.
CREATE PROCEDURE draft_and_publish(k text, rule_first bool) LANGUAGE plpgsql AS $$
BEGIN
  INSERT INTO workflow_drafts SELECT k, 1, 0, 'approved', doc #> '{approvals,approved}', to_jsonb((random() * 1000000)::int)
    FROM entity_action_versions WHERE entity_id = 1 ORDER BY version DESC LIMIT 1
    ON CONFLICT (key) DO UPDATE SET base = EXCLUDED.base, rule = EXCLUDED.rule, version = workflow_drafts.version + 1;
  COMMIT;
  PERFORM publish_both(k, rule_first);
END $$;
