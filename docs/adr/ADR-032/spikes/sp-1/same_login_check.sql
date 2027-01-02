-- Is fastLogin the same rule as sharedLogin (runner/main.go)? Every pair of
-- these link lists, both ways round. Must print 0 differences.
WITH l(x) AS (SELECT jsonb_agg(v) FROM (VALUES ('{"identityProvider":"a","userId":"1"}'::jsonb), ('{"identityProvider":"a","userId":"2"}'), ('{"identityProvider":"a","userId":""}'),
    ('{"identityProvider":"a"}'), ('{"identityProvider":"a","userId":null}'), ('{"identityProvider":"b","userId":"1"}'), ('{"identityProvider":"b"}'), ('{"identityProvider":"","userId":"1"}')) one(v) GROUP BY v
  UNION SELECT jsonb_build_array(p, q) FROM (VALUES ('{"identityProvider":"a","userId":"1"}'::jsonb), ('{"identityProvider":"a"}'), ('{"identityProvider":"b","userId":"1"}')) a(p), (VALUES ('{"identityProvider":"b","userId":"2"}'::jsonb), ('{"identityProvider":"c","userId":""}'), ('{"identityProvider":"a","userId":"2"}')) b(q)
  UNION SELECT '[]'),
pair AS (SELECT e.x AS federated_links, m.x AS mine, ARRAY(SELECT b ->> 'identityProvider' FROM jsonb_array_elements(m.x) b WHERE COALESCE(b ->> 'userId', '') = '') AS blank FROM l e, l m),
both_rules AS (SELECT e.*, EXISTS (SELECT 1 FROM jsonb_array_elements(e.federated_links) a JOIN jsonb_array_elements(e.mine) b
               ON a ->> 'identityProvider' = b ->> 'identityProvider'
              AND (a ->> 'userId' = b ->> 'userId' OR COALESCE(a ->> 'userId', '') = '' OR COALESCE(b ->> 'userId', '') = '')) AS old,
       EXISTS (SELECT 1 FROM jsonb_array_elements(e.federated_links) a
               WHERE e.mine @> jsonb_build_array(jsonb_build_object('identityProvider', a -> 'identityProvider', 'userId', a -> 'userId'))
                  OR a ->> 'identityProvider' = ANY (e.blank)
                  OR COALESCE(a ->> 'userId', '') = '' AND e.mine @> jsonb_build_array(jsonb_build_object('identityProvider', a -> 'identityProvider'))) AS new FROM pair e)
SELECT count(*) AS pairs, count(*) FILTER (WHERE old) AS same_login, count(*) FILTER (WHERE old IS DISTINCT FROM new) AS differences FROM both_rules;
