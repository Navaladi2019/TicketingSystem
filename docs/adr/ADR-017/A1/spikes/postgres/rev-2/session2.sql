SELECT pg_relation_size('external_customer_group_right_pkey') AS plain, count(*) FROM external_customer_group_right;
ALTER TABLE external_customer_group_right DROP CONSTRAINT external_customer_group_right_pkey, ADD PRIMARY KEY (tenant_id,group_id,entity_definition_id) INCLUDE (can_reply,can_move);
VACUUM ANALYZE external_customer_group_right;
SELECT pg_relation_size('external_customer_group_right_pkey') AS incl;
\set t '''00000000-0000-4000-8000-0000000000a1'''
SET ROLE nava_app; SELECT set_config('app.tenant_id',:t,false);
PREPARE q(uuid) AS SELECT i.principal_id, k.see, k.reply, k.move
FROM external_identity i LEFT JOIN LATERAL (
 SELECT array_agg(DISTINCT e.key) see, array_agg(DISTINCT e.key) FILTER (WHERE r.can_reply) reply, array_agg(DISTINCT e.key) FILTER (WHERE r.can_move) AS move
 FROM external_customer_group_member m JOIN external_customer_group_right r ON r.tenant_id=m.tenant_id AND r.group_id=m.group_id
 JOIN entity_definitions e ON e.tenant_id=r.tenant_id AND e.id=r.entity_definition_id
 WHERE m.tenant_id=i.tenant_id AND m.principal_id=i.principal_id AND m.customer_id=i.customer_id
 AND NOT EXISTS (SELECT 1 FROM external_unshare u WHERE u.tenant_id=i.tenant_id AND u.customer_id=i.customer_id)) k ON true
WHERE i.tenant_id=:t AND i.principal_id=$1;
PREPARE b(uuid) AS SELECT i.principal_id FROM external_identity i WHERE i.tenant_id=:t AND i.principal_id=$1;
PREPARE j(uuid) AS SELECT count(*) FROM external_identity i LEFT JOIN external_customer_group_member m ON m.tenant_id=i.tenant_id AND m.principal_id=i.principal_id LEFT JOIN external_customer_group_right r ON r.tenant_id=m.tenant_id AND r.group_id=m.group_id WHERE i.tenant_id=:t AND i.principal_id=$1;
\echo rows of a plain join, 0 / 1 / 10 groups
EXECUTE j(md5('p4000')::uuid); EXECUTE j(md5('p2000')::uuid); EXECUTE j(md5('p3000')::uuid);
\echo cardinality
EXECUTE q(md5('p3000')::uuid);
\echo BASE
EXECUTE b(md5('p3000')::uuid); EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) EXECUTE b(md5('p3000')::uuid);
\echo ZERO
EXECUTE q(md5('p4000')::uuid); EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) EXECUTE q(md5('p4000')::uuid);
\echo ONE
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) EXECUTE q(md5('p2000')::uuid);
\echo TEN
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF,TIMING OFF) EXECUTE q(md5('p3000')::uuid);
