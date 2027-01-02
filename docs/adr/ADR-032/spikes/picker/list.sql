-- The three views, on a small set made by hand. me = p1; teams = 1. Access and "same person" are left out: they don't change.
TRUNCATE approval_request CASCADE;
INSERT INTO approval_request (tenant_id, id, record_id, share_at, state, expires_at) SELECT 1, ('00000000-0000-0000-0000-00000000000' || n)::uuid, n, now() + s, st, now() + e
  FROM (VALUES (1, interval '0', 'pending', interval '5 days'), (2, interval '1 day', 'pending', interval '4 days'), (3, interval '1 day', 'pending', interval '3 days'),
               (4, interval '-1 hour', 'pending', interval '2 days'), (5, interval '1 day', 'pending', interval '-1 hour'), (6, interval '1 day', 'replaced', interval '3 days')) v(n, s, st, e);
UPDATE approval_request SET current_group_id = 1;
INSERT INTO approval_asked SELECT 1, q.id, 1, md5('p' || CASE q.record_id WHEN 3 THEN 2 WHEN 4 THEN 2 ELSE 1 END)::uuid, now(), q.expires_at, CASE WHEN q.state = 'replaced' THEN now() END
  FROM approval_request q WHERE q.record_id IN (2, 3, 4, 5, 6);
\echo '1 nobody picked | 2 me | 3 a colleague | 4 a colleague, shared since an hour | 5 me, expired | 6 me, replaced'
PREPARE cand(uuid, int[]) AS
SELECT c.* FROM (
  (SELECT q.id, q.record_id, q.expires_at FROM unnest($2) g(id), LATERAL (
     SELECT q.id, q.record_id, q.expires_at FROM approval_request q
      WHERE q.tenant_id = 1 AND q.state = 'pending' AND q.current_group_id = g.id AND q.expires_at > now() AND q.share_at <= now()
      ORDER BY q.expires_at, q.id LIMIT 500) q)
  UNION
  (SELECT q.id, q.record_id, q.expires_at FROM (
     SELECT a.request_id, a.stage FROM approval_asked a
      WHERE a.tenant_id = 1 AND a.principal_id = $1 AND a.ended_at IS NULL AND a.expires_at > now()
      ORDER BY a.expires_at, a.request_id LIMIT 500) a
     JOIN approval_request q ON q.tenant_id = 1 AND q.id = a.request_id AND q.state = 'pending' AND q.current_stage = a.stage AND q.current_group_id = ANY ($2))
) c ORDER BY c.expires_at, c.id LIMIT 500;
\echo 'to_decide, p1:'
EXECUTE cand(md5('p1')::uuid, '{1}');
\echo 'to_decide, p1 after leaving the team:'
EXECUTE cand(md5('p1')::uuid, '{}');
\echo 'my_teams, p1:'
SELECT record_id FROM approval_request WHERE tenant_id = 1 AND state = 'pending' AND current_group_id = 1 AND expires_at > now() ORDER BY expires_at, id;
