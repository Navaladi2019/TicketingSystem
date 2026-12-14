<!-- Output of rfc043-rev2.sql.txt on a throwaway postgres:16.10 container, 1 CPU, 2026-12-14. Simplified tables (integer ids, no RLS): it checks logic, not speed. -->
```text
\set ON_ERROR_STOP off
\pset pager off
Pager usage is off.
SELECT version();
                                                       version                                                        
----------------------------------------------------------------------------------------------------------------------
 PostgreSQL 16.10 (Debian 16.10-1.pgdg13+1) on x86_64-pc-linux-gnu, compiled by gcc (Debian 14.2.0-19) 14.2.0, 64-bit
(1 row)

\echo === SP-1: one_to_many with ONE static partial unique index, no per-type DDL
=== SP-1: one_to_many with ONE static partial unique index, no per-type DDL
CREATE TABLE records(tenant_id int, id int, PRIMARY KEY(tenant_id,id));
CREATE TABLE
INSERT INTO records SELECT t,i FROM generate_series(1,2) t, generate_series(1,9) i;
INSERT 0 18
CREATE TABLE record_links(tenant_id int NOT NULL, link_type text NOT NULL, from_id int NOT NULL, to_id int NOT NULL,
 single_from boolean NOT NULL, single_to boolean NOT NULL,
 PRIMARY KEY(tenant_id,link_type,from_id,to_id),
 FOREIGN KEY(tenant_id,from_id) REFERENCES records, FOREIGN KEY(tenant_id,to_id) REFERENCES records);
CREATE TABLE
CREATE UNIQUE INDEX record_links_single_from ON record_links(tenant_id,link_type,to_id) WHERE single_from;
CREATE INDEX
CREATE UNIQUE INDEX record_links_single_to ON record_links(tenant_id,link_type,from_id) WHERE single_to;
CREATE INDEX
\echo -- many_to_many: both inserts succeed
-- many_to_many: both inserts succeed
INSERT INTO record_links VALUES (1,'affects',1,5,false,false),(1,'affects',2,5,false,false);
INSERT 0 2
\echo -- one_to_many: second parent for the same child must FAIL (record_links_single_from)
-- one_to_many: second parent for the same child must FAIL (record_links_single_from)
INSERT INTO record_links VALUES (1,'covers',1,5,true,false);
INSERT 0 1
INSERT INTO record_links VALUES (1,'covers',2,5,true,false);
psql:<stdin>:17: ERROR:  duplicate key value violates unique constraint "record_links_single_from"
DETAIL:  Key (tenant_id, link_type, to_id)=(1, covers, 5) already exists.
\echo -- same ids in another tenant succeed
-- same ids in another tenant succeed
INSERT INTO record_links VALUES (2,'covers',2,5,true,false);
INSERT 0 1
\echo -- duplicate is an idempotent no-op
-- duplicate is an idempotent no-op
INSERT INTO record_links VALUES (1,'covers',1,5,true,false) ON CONFLICT (tenant_id,link_type,from_id,to_id) DO NOTHING;
INSERT 0 0
\echo === SP-4: date sweep, offset -30 days, dedupe by (definition, record, date value)
=== SP-4: date sweep, offset -30 days, dedupe by (definition, record, date value)
CREATE TABLE rfv_ts(tenant_id int, field_id int, record_id int, value timestamptz, PRIMARY KEY(tenant_id,record_id,field_id));
CREATE TABLE
CREATE INDEX ON rfv_ts(tenant_id,field_id,value,record_id);
CREATE INDEX
CREATE TABLE outbox(tenant_id int, dedupe_key text, UNIQUE(tenant_id,dedupe_key));
CREATE TABLE
-- sweep(today, swept_through): fire dates in (swept_through - 2, today]
CREATE FUNCTION sweep(today date, swept date) RETURNS bigint LANGUAGE sql AS $$
 WITH due AS (SELECT record_id, (value AT TIME ZONE 'UTC')::date d FROM rfv_ts WHERE tenant_id=1 AND field_id=7
   AND value >  ((swept - 2 + 30)::timestamp AT TIME ZONE 'UTC') AND value <= ((today + 30)::timestamp AT TIME ZONE 'UTC')),
 ins AS (INSERT INTO outbox SELECT 1, 'date.due:def1:'||record_id||':'||d FROM due ON CONFLICT DO NOTHING RETURNING 1)
 SELECT count(*) FROM ins $$;
CREATE FUNCTION
INSERT INTO rfv_ts VALUES (1,7,1,'2027-01-31Z'),(1,7,2,'2027-02-01Z'),(1,7,3,'2027-06-01Z'),(2,7,4,'2027-01-31Z');
INSERT 0 4
\echo -- day 2027-01-01 (30 days before 01-31): expect 1
-- day 2027-01-01 (30 days before 01-31): expect 1
SELECT sweep('2027-01-01','2026-12-31');
 sweep 
-------
     1
(1 row)

\echo -- same day again (retry / next hour): expect 0
-- same day again (retry / next hour): expect 0
SELECT sweep('2027-01-01','2027-01-01');
 sweep 
-------
     0
(1 row)

\echo -- worker down 5 days, then 01-06: record 2 was due 01-02, expect 1
-- worker down 5 days, then 01-06: record 2 was due 01-02, expect 1
SELECT sweep('2027-01-06','2027-01-01');
 sweep 
-------
     1
(1 row)

\echo -- contract 1 renewed to 2027-03-01: fires again on 01-30, expect 1
-- contract 1 renewed to 2027-03-01: fires again on 01-30, expect 1
UPDATE rfv_ts SET value='2027-03-01Z' WHERE tenant_id=1 AND record_id=1;
UPDATE 1
SELECT sweep('2027-01-29','2027-01-28'), sweep('2027-01-30','2027-01-29');
 sweep | sweep 
-------+-------
     0 |     1
(1 row)

\echo -- midnight race: row due 01-30 commits only after the sweep moved to 01-31; overlap catches it, expect 1
-- midnight race: row due 01-30 commits only after the sweep moved to 01-31; overlap catches it, expect 1
INSERT INTO rfv_ts VALUES (1,7,5,'2027-03-01Z');
INSERT 0 1
SELECT sweep('2027-01-31','2027-01-31');
 sweep 
-------
     1
(1 row)

\echo -- without the overlap (swept_through + 0) it would be missed: expect 0 rows selected
-- without the overlap (swept_through + 0) it would be missed: expect 0 rows selected
SELECT count(*) FROM rfv_ts WHERE tenant_id=1 AND record_id=5 AND value > ('2027-01-31'::date+30)::timestamp AT TIME ZONE 'UTC' AND value <= ('2027-01-31'::date+30)::timestamp AT TIME ZONE 'UTC';
 count 
-------
     0
(1 row)

TABLE outbox ORDER BY 1,2;
 tenant_id |         dedupe_key         
-----------+----------------------------
         1 | date.due:def1:1:2027-01-31
         1 | date.due:def1:1:2027-03-01
         1 | date.due:def1:2:2027-02-01
         1 | date.due:def1:5:2027-03-01
(4 rows)

```
