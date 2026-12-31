\set ON_ERROR_STOP 1
SET session_replication_role=replica;
DELETE FROM external_customer_group_member; DELETE FROM external_customer_group_right; DELETE FROM external_customer_group; DELETE FROM external_unshare;
\set t '''00000000-0000-4000-8000-0000000000a1'''
-- 1,000 companies x 5 groups x 10 members, 20 types per group; three people in 0, 1 and 10 groups at one company
INSERT INTO entity_definitions (tenant_id,id,key,name,number_prefix,current_version) SELECT :t, md5('t'||n)::uuid,'type'||n,'T'||n,'T'||chr(64+n),1 FROM generate_series(1,20) n;
INSERT INTO external_customer (tenant_id,id,name) SELECT :t, md5('c'||n)::uuid,'c'||n FROM generate_series(1,1000) n;
INSERT INTO principals (tenant_id,id,enabled,synced_at,kind,email) SELECT :t, md5('p'||n)::uuid,true,now(),'external','p'||n||'@c.test' FROM generate_series(1,50000) n;
INSERT INTO external_identity (tenant_id,id,principal_id,method,subject,customer_id,email_domain,state) SELECT :t, md5('i'||n)::uuid,md5('p'||n)::uuid,'email','p'||n||'@c.test',md5('c'||(1+n%1000))::uuid,'c'||(1+n%1000)||'.test','active' FROM generate_series(1,50000) n;
INSERT INTO external_customer_domain(tenant_id,domain,customer_id) SELECT :t,'c'||n||'.test',md5('c'||n)::uuid FROM generate_series(1,1000) n;
INSERT INTO external_customer_group(tenant_id,id,customer_id,name) SELECT :t,md5('g'||c||'-'||g)::uuid,md5('c'||c)::uuid,'g'||g FROM generate_series(1,1000) c, generate_series(1,5) g;
INSERT INTO external_customer_group(tenant_id,id,customer_id,name) SELECT :t,md5('g1-'||g)::uuid,md5('c1')::uuid,'g'||g FROM generate_series(6,10) g;
INSERT INTO external_customer_group_right(tenant_id,group_id,entity_definition_id,can_reply,can_move) SELECT :t,g.id,md5('t'||n)::uuid,n%2=0,n%3=0 FROM external_customer_group g, generate_series(1,20) n;
INSERT INTO external_customer_group_member(tenant_id,group_id,principal_id,customer_id) SELECT :t,md5('g'||(1+n%1000)||'-'||(1+(n/1000)%5))::uuid,md5('p'||n)::uuid,md5('c'||(1+n%1000))::uuid FROM generate_series(1001,50000) n;
-- company 1: p2000 is in 1 group; p3000 in 10; p4000 in none
DELETE FROM external_customer_group_member WHERE principal_id IN (md5('p3000')::uuid,md5('p4000')::uuid);
INSERT INTO external_customer_group_member(tenant_id,group_id,principal_id,customer_id) SELECT :t,md5('g1-'||g)::uuid,md5('p3000')::uuid,md5('c1')::uuid FROM generate_series(1,10) g;
SET session_replication_role=origin;
VACUUM ANALYZE external_customer_group_member; VACUUM ANALYZE external_customer_group_right; VACUUM ANALYZE external_customer_group; VACUUM ANALYZE external_identity; VACUUM ANALYZE entity_definitions; VACUUM ANALYZE external_customer; VACUUM ANALYZE external_unshare;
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
