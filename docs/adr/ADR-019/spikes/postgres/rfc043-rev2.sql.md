# rfc043-rev2.sql

Archived spike file for ADR-019 (TICK-1558). Kept as Markdown so the docs-only CI rule applies.

~~~~sql
\set ON_ERROR_STOP off
\pset pager off
SELECT version();
\echo === SP-1: one_to_many with ONE static partial unique index, no per-type DDL
CREATE TABLE records(tenant_id int, id int, PRIMARY KEY(tenant_id,id));
INSERT INTO records SELECT t,i FROM generate_series(1,2) t, generate_series(1,9) i;
CREATE TABLE record_links(tenant_id int NOT NULL, link_type text NOT NULL, from_id int NOT NULL, to_id int NOT NULL,
 single_from boolean NOT NULL, single_to boolean NOT NULL,
 PRIMARY KEY(tenant_id,link_type,from_id,to_id),
 FOREIGN KEY(tenant_id,from_id) REFERENCES records, FOREIGN KEY(tenant_id,to_id) REFERENCES records);
CREATE UNIQUE INDEX record_links_single_from ON record_links(tenant_id,link_type,to_id) WHERE single_from;
CREATE UNIQUE INDEX record_links_single_to ON record_links(tenant_id,link_type,from_id) WHERE single_to;
\echo -- many_to_many: both inserts succeed
INSERT INTO record_links VALUES (1,'affects',1,5,false,false),(1,'affects',2,5,false,false);
\echo -- one_to_many: second parent for the same child must FAIL (record_links_single_from)
INSERT INTO record_links VALUES (1,'covers',1,5,true,false);
INSERT INTO record_links VALUES (1,'covers',2,5,true,false);
\echo -- same ids in another tenant succeed
INSERT INTO record_links VALUES (2,'covers',2,5,true,false);
\echo -- duplicate is an idempotent no-op
INSERT INTO record_links VALUES (1,'covers',1,5,true,false) ON CONFLICT (tenant_id,link_type,from_id,to_id) DO NOTHING;

\echo === SP-4: date sweep, offset -30 days, dedupe by (definition, record, date value)
CREATE TABLE rfv_ts(tenant_id int, field_id int, record_id int, value timestamptz, PRIMARY KEY(tenant_id,record_id,field_id));
CREATE INDEX ON rfv_ts(tenant_id,field_id,value,record_id);
CREATE TABLE outbox(tenant_id int, dedupe_key text, UNIQUE(tenant_id,dedupe_key));
-- sweep(today, swept_through): fire dates in (swept_through - 2, today]
CREATE FUNCTION sweep(today date, swept date) RETURNS bigint LANGUAGE sql AS $$
 WITH due AS (SELECT record_id, (value AT TIME ZONE 'UTC')::date d FROM rfv_ts WHERE tenant_id=1 AND field_id=7
   AND value >  ((swept - 2 + 30)::timestamp AT TIME ZONE 'UTC') AND value <= ((today + 30)::timestamp AT TIME ZONE 'UTC')),
 ins AS (INSERT INTO outbox SELECT 1, 'date.due:def1:'||record_id||':'||d FROM due ON CONFLICT DO NOTHING RETURNING 1)
 SELECT count(*) FROM ins $$;
INSERT INTO rfv_ts VALUES (1,7,1,'2027-01-31Z'),(1,7,2,'2027-02-01Z'),(1,7,3,'2027-06-01Z'),(2,7,4,'2027-01-31Z');
\echo -- day 2027-01-01 (30 days before 01-31): expect 1
SELECT sweep('2027-01-01','2026-12-31');
\echo -- same day again (retry / next hour): expect 0
SELECT sweep('2027-01-01','2027-01-01');
\echo -- worker down 5 days, then 01-06: record 2 was due 01-02, expect 1
SELECT sweep('2027-01-06','2027-01-01');
\echo -- contract 1 renewed to 2027-03-01: fires again on 01-30, expect 1
UPDATE rfv_ts SET value='2027-03-01Z' WHERE tenant_id=1 AND record_id=1;
SELECT sweep('2027-01-29','2027-01-28'), sweep('2027-01-30','2027-01-29');
\echo -- midnight race: row due 01-30 commits only after the sweep moved to 01-31; overlap catches it, expect 1
INSERT INTO rfv_ts VALUES (1,7,5,'2027-03-01Z');
SELECT sweep('2027-01-31','2027-01-31');
\echo -- without the overlap (swept_through + 0) it would be missed: expect 0 rows selected
SELECT count(*) FROM rfv_ts WHERE tenant_id=1 AND record_id=5 AND value > ('2027-01-31'::date+30)::timestamp AT TIME ZONE 'UTC' AND value <= ('2027-01-31'::date+30)::timestamp AT TIME ZONE 'UTC';
TABLE outbox ORDER BY 1,2;

~~~~
