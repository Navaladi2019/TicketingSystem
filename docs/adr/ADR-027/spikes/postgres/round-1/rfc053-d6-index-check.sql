\set ON_ERROR_STOP 1
create role nava_relay;
create table outbox(id uuid not null, tenant_id uuid not null, kind text not null, kind_version smallint not null default 1, dedupe_key text not null, target_key text not null, target_seq bigint not null, causation_id uuid, causation_depth smallint not null default 0, payload jsonb not null default '{}', trace_context text, created_at timestamptz not null default now(), available_at timestamptz not null default now(), attempts int not null default 0, last_error text, dispatched_at timestamptz, dead_at timestamptz, primary key(tenant_id,id), unique(tenant_id,dedupe_key));
create index outbox_pending_available on outbox(tenant_id,available_at) where dispatched_at is null and dead_at is null;
create index outbox_pending_target on outbox(tenant_id,target_key,target_seq) where dispatched_at is null and dead_at is null;
create index outbox_purge_dispatched on outbox(dispatched_at) where dispatched_at is not null;
create index outbox_purge_dead on outbox(dead_at) where dead_at is not null;
alter table outbox enable row level security; alter table outbox force row level security;
create policy s on outbox for select to nava_relay using(true);
create policy u on outbox for update to nava_relay using(dispatched_at is null and dead_at is null) with check(true);
grant select, update on outbox to nava_relay;
-- 200 tenants, tenant 0 has half the rows. 200k dispatched
create function t(i int) returns uuid language sql immutable as $$ select md5('t'||case when i%2=0 then 0 else i%200 end)::uuid $$;
insert into outbox(id,tenant_id,kind,dedupe_key,target_key,target_seq,payload,created_at,available_at,attempts,dispatched_at)
select gen_random_uuid(),t(i),'audit.seal','d'||i,'k:'||i,i,'{"record_id":"0190a000-0000-7000-8000-000000000000"}',now()-interval '6 days'+i*interval '2 s',now()-interval '6 days'+i*interval '2 s',1,now()-interval '6 days'+i*interval '2 s' from generate_series(1,200000) i;
vacuum analyze outbox;
\set q 'explain (analyze,buffers,costs off,summary on) select tenant_id,id,created_at from outbox where dispatched_at is null and dead_at is null and attempts>=2 order by created_at limit 1'
\set o 'explain (analyze,buffers,costs off,summary on) with recursive t as ((select tenant_id from outbox where dispatched_at is null and dead_at is null order by tenant_id limit 1) union all select (select o.tenant_id from outbox o where o.tenant_id>t.tenant_id and o.dispatched_at is null and o.dead_at is null order by o.tenant_id limit 1) from t where t.tenant_id is not null) select min(a.available_at) from t cross join lateral (select available_at from outbox o where o.tenant_id=t.tenant_id and o.dispatched_at is null and o.dead_at is null order by available_at limit 1) a where t.tenant_id is not null'
\echo ==== NORMAL, no index
set role nava_relay; :q; reset role;
\echo ==== OUTAGE 150k pending, no index
insert into outbox(id,tenant_id,kind,dedupe_key,target_key,target_seq,payload,created_at,available_at,attempts)
select gen_random_uuid(),t(i),'audit.seal','e'||i,'j:'||i,i,'{"record_id":"0190a000-0000-7000-8000-000000000000"}',now()-interval '20 h'+i*interval '0.4 s',now()+(i%300)*interval '1 s',5 from generate_series(1,150000) i;
vacuum analyze outbox;
set role nava_relay; :q; :q; :o; :o; reset role;
\echo ==== WAL of one claim+backoff round, 20k rows, no index
checkpoint; select pg_stat_reset(); 
begin; explain (analyze,wal,buffers,costs off) update outbox set available_at=now()+interval '30 s',attempts=attempts+1 where dedupe_key like 'e1____'; rollback; vacuum outbox;
create index outbox_retrying_created on outbox(created_at) where dispatched_at is null and dead_at is null and attempts>=2;
\echo ==== with index
checkpoint;
begin; explain (analyze,wal,buffers,costs off) update outbox set available_at=now()+interval '30 s',attempts=attempts+1 where dedupe_key like 'e1____'; rollback; vacuum outbox;
select relname,pg_size_pretty(pg_relation_size(indexrelid)) sz from pg_stat_user_indexes order by 1,2;
select indexrelid::regclass,pg_size_pretty(pg_relation_size(indexrelid)) from pg_index where indrelid='outbox'::regclass;
set role nava_relay; :q; :q;
\echo ==== generic plan, attempts as parameter vs literal
set plan_cache_mode=force_generic_plan;
prepare p(int) as select tenant_id,id,created_at from outbox where dispatched_at is null and dead_at is null and attempts>=$1 order by created_at limit 1;
explain (analyze,buffers,costs off) execute p(2);
reset plan_cache_mode;
\echo ==== first attempt in normal running: dispatch does not touch new index
\echo ==== DRAIN: all dispatched, before vacuum
reset role; alter table outbox set (autovacuum_enabled=off);
update outbox set dispatched_at=now() where dispatched_at is null and dead_at is null;
set role nava_relay; :q; :q; reset role;
vacuum outbox; set role nava_relay; :q; reset role;
select pg_size_pretty(pg_relation_size('outbox_retrying_created'));
