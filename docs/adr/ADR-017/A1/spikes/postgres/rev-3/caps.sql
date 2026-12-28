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
CREATE FUNCTION names(n int, len int) RETURNS text[] LANGUAGE sql VOLATILE AS $$ SELECT array_agg(left(translate(encode(sha256((random()::text||g)::bytea),'base64'),'+/=','abc')||md5(random()::text),len)) FROM generate_series(1,n) g $$;
INSERT INTO external_customer_group_member(tenant_id,group_id,principal_id,customer_id) SELECT :t,md5('g'||(1+n%1000)||'-'||(1+(n/1000)%5))::uuid,md5('p'||n)::uuid,md5('c'||(1+n%1000))::uuid FROM generate_series(1001,50000) n;
DELETE FROM external_customer_group_member WHERE principal_id=md5('p3000')::uuid;
INSERT INTO external_customer_group_member(tenant_id,group_id,principal_id,customer_id) SELECT :t,md5('g1-'||g)::uuid,md5('p3000')::uuid,md5('c1')::uuid FROM generate_series(1,10) g;
ALTER TABLE external_customer_group_right DISABLE TRIGGER ALL;
PREPARE q(uuid) AS SELECT i.principal_id, k.a FROM external_identity i LEFT JOIN LATERAL (
 SELECT array_agg(r.entity_definition_id::text||r.can_reply||array_to_string(r.move_states,',')) a
 FROM external_customer_group_member m JOIN external_customer_group_right r ON r.tenant_id=m.tenant_id AND r.group_id=m.group_id
 WHERE m.tenant_id=i.tenant_id AND m.principal_id=i.principal_id AND m.customer_id=i.customer_id
 AND NOT EXISTS (SELECT 1 FROM external_unshare u WHERE u.tenant_id=i.tenant_id AND u.customer_id=i.customer_id)) k ON true
WHERE i.tenant_id='00000000-0000-4000-8000-0000000000a1' AND i.principal_id=$1;
CREATE FUNCTION pages(p uuid) RETURNS text LANGUAGE plpgsql AS $$ DECLARE j json; r text; f text; BEGIN
 EXECUTE format('EXPLAIN (ANALYZE,BUFFERS,FORMAT JSON) EXECUTE q(%L)',p) INTO j;
 EXECUTE format('EXPLAIN (ANALYZE,BUFFERS,FORMAT JSON) EXECUTE q(%L)',p) INTO j;
 RETURN 'total pages '||(j->0->'Plan'->>'Shared Hit Blocks')||'+'||(j->0->'Plan'->>'Shared Read Blocks')||', heap fetches '||coalesce(substring(j::text from '"external_customer_group_right_pkey".*?"Heap Fetches": (\d+)'),'n/a')||', scan '||coalesce(substring(j::text from '"Node Type": "([^"]+)"[^{]*?"external_customer_group_right'),'?'); END $$;
VACUUM ANALYZE external_customer_group_member; VACUUM ANALYZE external_customer_group; VACUUM ANALYZE external_identity; VACUUM ANALYZE entity_definitions; VACUUM ANALYZE external_customer; VACUUM ANALYZE external_unshare;
\set ON_ERROR_STOP 0
TRUNCATE external_customer_group_right;
INSERT INTO external_customer_group_right SELECT g.tenant_id,g.id,md5('t'||n)::uuid,true,CASE WHEN g.customer_id=md5('c1')::uuid THEN names(5,9) ELSE names(5,9) END FROM (SELECT * FROM external_customer_group ORDER BY random() OFFSET 0) g, LATERAL (SELECT n FROM generate_series(1,20) n WHERE g.id IS NOT NULL) x;
VACUUM ANALYZE external_customer_group_right;
SELECT 'person: 5 states x 9 bytes; others: 5 x 9; rows '||(SELECT count(*) FROM external_customer_group_right)||', index MB '||pg_relation_size('external_customer_group_right_pkey')/1048576;
SET ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-0000000000a1',false) \g /dev/null
SELECT '  after vacuum: '||pages(md5('p3000')::uuid);
RESET ROLE; UPDATE external_customer_group_right SET can_reply=NOT can_reply WHERE group_id IN (SELECT group_id FROM external_customer_group_member WHERE principal_id=md5('p3000')::uuid);
SET ROLE nava_app; SELECT '  just edited, no vacuum: '||pages(md5('p3000')::uuid); SELECT '  third read: '||pages(md5('p3000')::uuid); RESET ROLE;
TRUNCATE external_customer_group_right;
INSERT INTO external_customer_group_right SELECT g.tenant_id,g.id,md5('t'||n)::uuid,true,CASE WHEN g.customer_id=md5('c1')::uuid THEN names(5,9) ELSE names(5,9) END FROM (SELECT * FROM external_customer_group ORDER BY random() OFFSET 0) g, LATERAL (SELECT n FROM generate_series(1,20) n WHERE g.id IS NOT NULL) x;
VACUUM ANALYZE external_customer_group_right;
SELECT 'person: 5 states x 9 bytes; others: 5 x 9; rows '||(SELECT count(*) FROM external_customer_group_right)||', index MB '||pg_relation_size('external_customer_group_right_pkey')/1048576;
SET ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-0000000000a1',false) \g /dev/null
SELECT '  after vacuum: '||pages(md5('p3000')::uuid);
RESET ROLE; UPDATE external_customer_group_right SET can_reply=NOT can_reply WHERE group_id IN (SELECT group_id FROM external_customer_group_member WHERE principal_id=md5('p3000')::uuid);
SET ROLE nava_app; SELECT '  just edited, no vacuum: '||pages(md5('p3000')::uuid); SELECT '  third read: '||pages(md5('p3000')::uuid); RESET ROLE;
TRUNCATE external_customer_group_right;
INSERT INTO external_customer_group_right SELECT g.tenant_id,g.id,md5('t'||n)::uuid,true,CASE WHEN g.customer_id=md5('c1')::uuid THEN names(10,30) ELSE names(5,9) END FROM (SELECT * FROM external_customer_group ORDER BY random() OFFSET 0) g, LATERAL (SELECT n FROM generate_series(1,20) n WHERE g.id IS NOT NULL) x;
VACUUM ANALYZE external_customer_group_right;
SELECT 'person: 10 states x 30 bytes; others: 5 x 9; rows '||(SELECT count(*) FROM external_customer_group_right)||', index MB '||pg_relation_size('external_customer_group_right_pkey')/1048576;
SET ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-0000000000a1',false) \g /dev/null
SELECT '  after vacuum: '||pages(md5('p3000')::uuid);
RESET ROLE; UPDATE external_customer_group_right SET can_reply=NOT can_reply WHERE group_id IN (SELECT group_id FROM external_customer_group_member WHERE principal_id=md5('p3000')::uuid);
SET ROLE nava_app; SELECT '  just edited, no vacuum: '||pages(md5('p3000')::uuid); SELECT '  third read: '||pages(md5('p3000')::uuid); RESET ROLE;
TRUNCATE external_customer_group_right;
INSERT INTO external_customer_group_right SELECT g.tenant_id,g.id,md5('t'||n)::uuid,true,CASE WHEN g.customer_id=md5('c1')::uuid THEN names(10,30) ELSE names(10,30) END FROM (SELECT * FROM external_customer_group ORDER BY random() OFFSET 0) g, LATERAL (SELECT n FROM generate_series(1,20) n WHERE g.id IS NOT NULL) x;
VACUUM ANALYZE external_customer_group_right;
SELECT 'person: 10 states x 30 bytes; others: 10 x 30; rows '||(SELECT count(*) FROM external_customer_group_right)||', index MB '||pg_relation_size('external_customer_group_right_pkey')/1048576;
SET ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-0000000000a1',false) \g /dev/null
SELECT '  after vacuum: '||pages(md5('p3000')::uuid);
RESET ROLE; UPDATE external_customer_group_right SET can_reply=NOT can_reply WHERE group_id IN (SELECT group_id FROM external_customer_group_member WHERE principal_id=md5('p3000')::uuid);
SET ROLE nava_app; SELECT '  just edited, no vacuum: '||pages(md5('p3000')::uuid); SELECT '  third read: '||pages(md5('p3000')::uuid); RESET ROLE;
TRUNCATE external_customer_group_right;
INSERT INTO external_customer_group_right SELECT g.tenant_id,g.id,md5('t'||n)::uuid,true,CASE WHEN g.customer_id=md5('c1')::uuid THEN names(20,16) ELSE names(5,9) END FROM (SELECT * FROM external_customer_group ORDER BY random() OFFSET 0) g, LATERAL (SELECT n FROM generate_series(1,20) n WHERE g.id IS NOT NULL) x;
VACUUM ANALYZE external_customer_group_right;
SELECT 'person: 20 states x 16 bytes; others: 5 x 9; rows '||(SELECT count(*) FROM external_customer_group_right)||', index MB '||pg_relation_size('external_customer_group_right_pkey')/1048576;
SET ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-0000000000a1',false) \g /dev/null
SELECT '  after vacuum: '||pages(md5('p3000')::uuid);
RESET ROLE; UPDATE external_customer_group_right SET can_reply=NOT can_reply WHERE group_id IN (SELECT group_id FROM external_customer_group_member WHERE principal_id=md5('p3000')::uuid);
SET ROLE nava_app; SELECT '  just edited, no vacuum: '||pages(md5('p3000')::uuid); SELECT '  third read: '||pages(md5('p3000')::uuid); RESET ROLE;
TRUNCATE external_customer_group_right;
INSERT INTO external_customer_group_right SELECT g.tenant_id,g.id,md5('t'||n)::uuid,true,CASE WHEN g.customer_id=md5('c1')::uuid THEN names(20,16) ELSE names(20,16) END FROM (SELECT * FROM external_customer_group ORDER BY random() OFFSET 0) g, LATERAL (SELECT n FROM generate_series(1,20) n WHERE g.id IS NOT NULL) x;
VACUUM ANALYZE external_customer_group_right;
SELECT 'person: 20 states x 16 bytes; others: 20 x 16; rows '||(SELECT count(*) FROM external_customer_group_right)||', index MB '||pg_relation_size('external_customer_group_right_pkey')/1048576;
SET ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-0000000000a1',false) \g /dev/null
SELECT '  after vacuum: '||pages(md5('p3000')::uuid);
RESET ROLE; UPDATE external_customer_group_right SET can_reply=NOT can_reply WHERE group_id IN (SELECT group_id FROM external_customer_group_member WHERE principal_id=md5('p3000')::uuid);
SET ROLE nava_app; SELECT '  just edited, no vacuum: '||pages(md5('p3000')::uuid); SELECT '  third read: '||pages(md5('p3000')::uuid); RESET ROLE;
TRUNCATE external_customer_group_right;
INSERT INTO external_customer_group_right SELECT g.tenant_id,g.id,md5('t'||n)::uuid,true,CASE WHEN g.customer_id=md5('c1')::uuid THEN names(20,50) ELSE names(5,9) END FROM (SELECT * FROM external_customer_group ORDER BY random() OFFSET 0) g, LATERAL (SELECT n FROM generate_series(1,20) n WHERE g.id IS NOT NULL) x;
VACUUM ANALYZE external_customer_group_right;
SELECT 'person: 20 states x 50 bytes; others: 5 x 9; rows '||(SELECT count(*) FROM external_customer_group_right)||', index MB '||pg_relation_size('external_customer_group_right_pkey')/1048576;
SET ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-0000000000a1',false) \g /dev/null
SELECT '  after vacuum: '||pages(md5('p3000')::uuid);
RESET ROLE; UPDATE external_customer_group_right SET can_reply=NOT can_reply WHERE group_id IN (SELECT group_id FROM external_customer_group_member WHERE principal_id=md5('p3000')::uuid);
SET ROLE nava_app; SELECT '  just edited, no vacuum: '||pages(md5('p3000')::uuid); SELECT '  third read: '||pages(md5('p3000')::uuid); RESET ROLE;
TRUNCATE external_customer_group_right;
INSERT INTO external_customer_group_right SELECT g.tenant_id,g.id,md5('t'||n)::uuid,true,CASE WHEN g.customer_id=md5('c1')::uuid THEN names(20,50) ELSE names(20,50) END FROM (SELECT * FROM external_customer_group ORDER BY random() OFFSET 0) g, LATERAL (SELECT n FROM generate_series(1,20) n WHERE g.id IS NOT NULL) x;
VACUUM ANALYZE external_customer_group_right;
SELECT 'person: 20 states x 50 bytes; others: 20 x 50; rows '||(SELECT count(*) FROM external_customer_group_right)||', index MB '||pg_relation_size('external_customer_group_right_pkey')/1048576;
SET ROLE nava_app; SELECT set_config('app.tenant_id','00000000-0000-4000-8000-0000000000a1',false) \g /dev/null
SELECT '  after vacuum: '||pages(md5('p3000')::uuid);
RESET ROLE; UPDATE external_customer_group_right SET can_reply=NOT can_reply WHERE group_id IN (SELECT group_id FROM external_customer_group_member WHERE principal_id=md5('p3000')::uuid);
SET ROLE nava_app; SELECT '  just edited, no vacuum: '||pages(md5('p3000')::uuid); SELECT '  third read: '||pages(md5('p3000')::uuid); RESET ROLE;
SELECT '1 group, none: '; SET ROLE nava_app; SELECT pages(md5('p2000')::uuid); SELECT pages(md5('p1')::uuid);
