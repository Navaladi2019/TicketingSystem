-- ADR-017-A2: two facts about a statement that keeps its plan (PostgreSQL 16).
-- 1. A migration that changes the type of a returned column breaks a kept
--    statement (0A000), unless the statement casts that column itself.
-- 2. ANALYZE alone, without VACUUM, makes PostgreSQL drop a kept plan.
-- Run: psql -X -f kept-plan.sql on an empty database. Nothing here is timed.
\pset tuples_only on
\pset format unaligned
SELECT version();
SET plan_cache_mode = force_generic_plan;

CREATE TABLE t (id int PRIMARY KEY, method varchar(10));
INSERT INTO t VALUES (1, 'email');
PREPARE bare(int) AS SELECT method FROM t WHERE id = $1;
PREPARE casted(int) AS SELECT method::text FROM t WHERE id = $1;
EXECUTE bare(1);
EXECUTE casted(1);
ALTER TABLE t ALTER COLUMN method TYPE text;
\echo == after varchar(10) became text: without the cast, then with it
EXECUTE bare(1);
\echo SQLSTATE :LAST_ERROR_SQLSTATE
EXECUTE casted(1);

CREATE TABLE g (id int PRIMARY KEY, grp int) WITH (autovacuum_enabled = false);
CREATE INDEX g_grp ON g (grp);
ANALYZE g;
PREPARE look(int) AS SELECT id FROM g WHERE grp = $1;
EXECUTE look(1);
INSERT INTO g SELECT i, i FROM generate_series(1, 50000) i;
\echo == plan made on the empty table, 50,000 rows later
EXPLAIN (COSTS OFF) EXECUTE look(1);
ANALYZE g;
\echo == after ANALYZE
EXPLAIN (COSTS OFF) EXECUTE look(1);
SELECT 'plans made: generic ' || generic_plans || ', custom ' || custom_plans FROM pg_prepared_statements WHERE name = 'look';
