\set t '''11111111-1111-7111-8111-111111111111'''
CREATE TABLE ref (tenant_id uuid, outbox_id uuid, definition_version_id uuid, starter_version_ids uuid[], starter_step_ids uuid[], PRIMARY KEY (tenant_id, outbox_id));
CREATE TABLE wk (tenant_id uuid NOT NULL, key text NOT NULL, run_id uuid, run_step_id uuid, run_version_id uuid, starter_version_ids uuid[], starter_step_ids uuid[]);
ALTER TABLE wk ADD CONSTRAINT wk_run_check CHECK (
  num_nulls(run_id, run_step_id) IN (0, 2)
  AND (run_id IS NOT NULL OR num_nulls(run_version_id, starter_version_ids, starter_step_ids) = 3)
  AND CASE WHEN starter_version_ids IS NULL OR starter_step_ids IS NULL
           THEN starter_version_ids IS NULL AND starter_step_ids IS NULL
           ELSE cardinality(starter_version_ids) = cardinality(starter_step_ids)
                AND coalesce(array_ndims(starter_version_ids), 1) = 1 AND coalesce(array_ndims(starter_step_ids), 1) = 1
                AND num_nulls(VARIADIC starter_version_ids) = 0 AND num_nulls(VARIADIC starter_step_ids) = 0 END) NOT VALID;
ALTER TABLE wk VALIDATE CONSTRAINT wk_run_check;
INSERT INTO ref VALUES (:t, '00000000-0000-0000-0000-000000000001', '00000000-0000-0000-0000-0000000000aa', '{}', '{}'),
 (:t, '00000000-0000-0000-0000-000000000002', NULL, NULL, NULL),
 ('22222222-2222-7222-8222-222222222222', '00000000-0000-0000-0000-000000000003', '00000000-0000-0000-0000-0000000000bb', '{}', '{}');
PREPARE ins(uuid, text, uuid, uuid) AS INSERT INTO wk SELECT k.tenant_id, k.key, k.run_id, k.step_id, r.definition_version_id, r.starter_version_ids, r.starter_step_ids
 FROM (VALUES ($1, $2, $3, $4)) k (tenant_id, key, run_id, step_id)
 LEFT JOIN ref r ON r.tenant_id = k.tenant_id AND r.outbox_id = k.run_id;
\echo 1 normal, 2 no version, 3 another tenants run, 4 unknown run, 5 no run: each must insert one row
EXECUTE ins(:t,'1 normal','00000000-0000-0000-0000-000000000001','00000000-0000-0000-0000-000000000009');
EXECUTE ins(:t,'2 run without version','00000000-0000-0000-0000-000000000002','00000000-0000-0000-0000-000000000009');
EXECUTE ins(:t,'3 other tenant run','00000000-0000-0000-0000-000000000003','00000000-0000-0000-0000-000000000009');
EXECUTE ins(:t,'4 unknown run','00000000-0000-0000-0000-000000000004','00000000-0000-0000-0000-000000000009');
EXECUTE ins(:t,'5 no run',NULL,NULL);
SELECT key, run_id IS NOT NULL run, run_version_id IS NOT NULL version, starter_version_ids IS NOT NULL starters FROM wk ORDER BY key;
\echo the CHECK must refuse each of these
INSERT INTO wk VALUES (:t,'run without step',gen_random_uuid(),NULL,NULL,NULL,NULL);
INSERT INTO wk VALUES (:t,'version without run',NULL,NULL,gen_random_uuid(),NULL,NULL);
INSERT INTO wk VALUES (:t,'starters without run',NULL,NULL,NULL,'{}','{}');
INSERT INTO wk VALUES (:t,'one starter list',gen_random_uuid(),gen_random_uuid(),NULL,'{}',NULL);
INSERT INTO wk VALUES (:t,'null in list',gen_random_uuid(),gen_random_uuid(),NULL,ARRAY[NULL]::uuid[],ARRAY[gen_random_uuid()]);
INSERT INTO wk VALUES (:t,'two dimensions',gen_random_uuid(),gen_random_uuid(),NULL,ARRAY[ARRAY[gen_random_uuid()]],ARRAY[ARRAY[gen_random_uuid()]]);
