-- S12 acceptance (TICK-907): the database behind criteria 1, 3 and 4, after
-- the Bruno folder, for this run's two incidents (short_description starts
-- with :run, "S12 <run id> "). run-kit.sh checks each `check|...` line: the
-- last column must be `ok`. Run as the superuser (RLS does not apply).
--
--   C1  incident A has exactly three public comments (S12.7, S12.9, S12.15)
--       and one internal work note (S12.8); the refused writes (S12.10,
--       S12.11, S12.16, Bob's S12.14 and S12.48) wrote none.
--   C3  exactly one record_links row joins the two incidents (the reverse,
--       S12.25, was refused).
--   C4  each comment and the link has exactly one audit entry, domain record,
--       action create, source user, under subject types comment and
--       record_link (D-3-24); neither incident has a version past 1.
--   Isolation: tenant B has no comment and no link naming either incident.
\set ON_ERROR_STOP on
\pset format unaligned
\pset tuples_only on
CREATE TEMP TABLE s12_i AS
SELECT tenant_id, id, version, data->>'short_description' AS name FROM records
 WHERE tenant_id = '00000000-0000-4000-8000-0000000000a1'
   AND data->>'short_description' IN (:'run' || 'A', :'run' || 'B');

SELECT 'check|this run''s incidents (2)|' || count(*) || '|' || CASE WHEN count(*) = 2 THEN 'ok' ELSE 'FAIL' END FROM s12_i;

SELECT 'check|incidents still at version 1 (D-3-24)|' || coalesce(string_agg(name || '=' || version, ', ' ORDER BY name), '-') || '|'
       || CASE WHEN count(*) = 2 AND bool_and(version = 1) THEN 'ok' ELSE 'FAIL' END FROM s12_i;

CREATE TEMP TABLE s12_c AS
SELECT c.* FROM comments c JOIN s12_i i ON i.tenant_id = c.tenant_id AND i.id = c.record_id;

SELECT 'check|C1 comments on incident A (public internal: 3 1)|'
       || count(*) FILTER (WHERE visibility = 'public') || ' ' || count(*) FILTER (WHERE visibility = 'internal') || '|'
       || CASE WHEN count(*) FILTER (WHERE visibility = 'public') = 3 AND count(*) FILTER (WHERE visibility = 'internal') = 1
                AND count(*) = 4 THEN 'ok' ELSE 'FAIL' END FROM s12_c;

CREATE TEMP TABLE s12_l AS
SELECT l.* FROM record_links l
 WHERE l.tenant_id = '00000000-0000-4000-8000-0000000000a1'
   AND l.source_record_id IN (SELECT id FROM s12_i) AND l.target_record_id IN (SELECT id FROM s12_i);

SELECT 'check|C3 links between the two incidents (1, relates_to)|' || count(*) || ' ' || coalesce(string_agg(link_type, ','), '-') || '|'
       || CASE WHEN count(*) = 1 AND bool_and(link_type = 'relates_to') THEN 'ok' ELSE 'FAIL' END FROM s12_l;

WITH subj AS (
  SELECT 'comment' AS t, id FROM s12_c UNION ALL SELECT 'record_link', id FROM s12_l),
n AS (
  SELECT s.t, s.id, count(a.*) AS entries,
         bool_and(a.domain = 'record' AND a.action = 'create' AND a.source = 'user') AS shape
    FROM subj s LEFT JOIN audit_log a
      ON a.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND a.subject_type = s.t AND a.subject_id = s.id
   GROUP BY s.t, s.id)
SELECT 'check|C4 audit entries per comment and link (each 1, record/create/user)|'
       || coalesce(string_agg(t || '=' || entries, ', ' ORDER BY t, entries), '-') || '|'
       || CASE WHEN count(*) = 5 AND bool_and(entries = 1) AND bool_and(shape) THEN 'ok' ELSE 'FAIL' END FROM n;

SELECT 'check|C4 no record update entry for either incident|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM audit_log a JOIN s12_i i ON a.tenant_id = i.tenant_id AND a.subject_type = 'record' AND a.subject_id = i.id
 WHERE a.action = 'update';

SELECT 'check|isolation: tenant B comments or links naming the incidents|'
       || ((SELECT count(*) FROM comments WHERE tenant_id <> '00000000-0000-4000-8000-0000000000a1' AND record_id IN (SELECT id FROM s12_i))
         + (SELECT count(*) FROM record_links WHERE tenant_id <> '00000000-0000-4000-8000-0000000000a1'
              AND (source_record_id IN (SELECT id FROM s12_i) OR target_record_id IN (SELECT id FROM s12_i)))) || '|'
       || CASE WHEN (SELECT count(*) FROM comments WHERE tenant_id <> '00000000-0000-4000-8000-0000000000a1' AND record_id IN (SELECT id FROM s12_i)) = 0
                AND (SELECT count(*) FROM record_links WHERE tenant_id <> '00000000-0000-4000-8000-0000000000a1'
                       AND (source_record_id IN (SELECT id FROM s12_i) OR target_record_id IN (SELECT id FROM s12_i))) = 0
               THEN 'ok' ELSE 'FAIL' END;
