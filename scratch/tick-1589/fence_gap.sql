\set ON_ERROR_STOP on
\pset pager off
CREATE TABLE workflow_ref (id int PRIMARY KEY, closed_at timestamptz, step_id text, walk_step_id text, walk_scheduled_at int, walk_attempt int);
-- The fence of TICK-1589 / ADR-024 D6, unchanged, as the WHERE of a real UPDATE.
CREATE FUNCTION save(n int, f text, w text, s int, a int, dst text) RETURNS text LANGUAGE plpgsql AS $$
DECLARE c int; BEGIN
 UPDATE workflow_ref SET step_id=dst, walk_step_id=w, walk_scheduled_at=s, walk_attempt=a
 WHERE id=n AND closed_at IS NULL AND (
      step_id IS NULL
   OR (step_id = COALESCE(f, w) AND NOT (walk_step_id = w AND walk_scheduled_at = s AND walk_attempt > a))
   OR (walk_step_id = w AND (walk_scheduled_at, walk_attempt) <= (s, a)));
 GET DIAGNOSTICS c = ROW_COUNT; RETURN CASE c WHEN 1 THEN 'accepted' ELSE 'refused' END; END $$;
INSERT INTO workflow_ref SELECT g FROM generate_series(1,6) g;
\echo 1. first walk S->S; suspended; scheduled again (90,1) saves; then late (10,1). want: refused
SELECT save(1,NULL,'S',90,1,'S') AS real, save(1,NULL,'S',10,1,'S') AS late;
\echo 2. first walk S->S saves (10,2); continue-as-new walk S->S saves (50,1); then late (10,1). want: refused
SELECT save(2,NULL,'S',10,2,'S') AS real1, save(2,NULL,'S',50,1,'S') AS real2, save(2,NULL,'S',10,1,'S') AS late;
\echo 3. as 1, but the next walk S->T saves before the late one. want: refused
SELECT save(3,NULL,'S',90,1,'S') AS real1, save(3,'S','T',95,1,'T') AS real2, save(3,NULL,'S',10,1,'S') AS late;
\echo 4. control: walk with from, P->Q->Q; suspended; again (90,1); late (10,1). want: refused
SELECT save(4,NULL,'P',1,1,'P') AS real1, save(4,'P','Q',90,1,'Q') AS real2, save(4,'P','Q',10,1,'Q') AS late;
\echo 5. control: walk C->Q saves (10,2); continue-as-new Q->Q (50,1); late (10,1) of C. want: refused
SELECT save(5,NULL,'C',10,2,'Q') AS real1, save(5,NULL,'Q',50,1,'Q') AS real2, save(5,NULL,'C',10,1,'Q') AS late;
\echo 6. control: same schedule, S->S (10,2), late (10,1) = case 11 of the check. want: refused
SELECT save(6,NULL,'S',10,2,'S') AS real, save(6,NULL,'S',10,1,'S') AS late;
\echo rows afterwards
SELECT * FROM workflow_ref ORDER BY id;
