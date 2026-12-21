-- SP-2: row counts and on-disk sizes of the tables and indexes the spike reads.
\pset pager off
SELECT k, n AS records_seeded FROM sp2_tenant ORDER BY k;
SELECT link_type, count(*) AS links FROM record_links GROUP BY 1 ORDER BY 1;
SELECT count(*) FILTER (WHERE state = 'open') AS open, count(*) AS records FROM records;
SELECT c.relname, c.relkind, pg_size_pretty(pg_relation_size(c.oid)) AS size, pg_relation_size(c.oid) AS bytes
  FROM pg_class c
 WHERE c.relname IN ('records', 'record_links', 'rfv_ts', 'record_links_pkey', 'record_links_source_type',
                     'record_links_target_type', 'record_links_relates_to_pair', 'record_links_single_source',
                     'record_links_single_target', 'records_pkey', 'records_list_assignee', 'records_list_group_state',
                     'records_assignee_state', 'rfv_ts_value', 'records_px_ts_1_plain', 'date_trigger_fired_pkey')
 ORDER BY c.relname;
