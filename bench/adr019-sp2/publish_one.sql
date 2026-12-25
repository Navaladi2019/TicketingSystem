-- One tenant's four publish statements (publish.sql sets :t). Rolled back.
\echo --- A: change cardinality (links in use: refused)
BEGIN; SET LOCAL ROLE nava_app; SELECT set_config('app.tenant_id', :'t', true) IS NOT NULL AS guard;
\timing on
UPDATE record_link_types SET single_source = true WHERE tenant_id = :'t' AND key = 'A';
\timing off
ROLLBACK;
\echo --- A: remove the type (links in use: refused)
BEGIN; SET LOCAL ROLE nava_app; SELECT set_config('app.tenant_id', :'t', true) IS NOT NULL AS guard;
\timing on
DELETE FROM record_link_types WHERE tenant_id = :'t' AND key = 'A';
\timing off
ROLLBACK;
\echo --- D: change cardinality (no links: succeeds)
BEGIN; SET LOCAL ROLE nava_app; SELECT set_config('app.tenant_id', :'t', true) IS NOT NULL AS guard;
\timing on
UPDATE record_link_types SET single_source = true WHERE tenant_id = :'t' AND key = 'D';
\timing off
SELECT * FROM my_locks;
ROLLBACK;
\echo --- D: remove the type (no links: succeeds)
BEGIN; SET LOCAL ROLE nava_app; SELECT set_config('app.tenant_id', :'t', true) IS NOT NULL AS guard;
\timing on
DELETE FROM record_link_types WHERE tenant_id = :'t' AND key = 'D';
\timing off
SELECT * FROM my_locks;
ROLLBACK;
