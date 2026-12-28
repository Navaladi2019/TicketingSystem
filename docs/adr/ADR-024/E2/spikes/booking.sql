-- RFC-060 rev 1: a booking walk as ADR-024-A1 and RFC-056 S4/S6 describe it, with rev 1's condition.
-- A model of the design on PostgreSQL 16.10: nothing of A1 is built.
\set ON_ERROR_STOP on
\pset pager off
CREATE TABLE workflow_ref (id text PRIMARY KEY, closed_at timestamptz, step_id text, walk_step_id text, walk_scheduled_at int, walk_attempt int);
CREATE TABLE app_execution (run_id text, step_id text, state text, code text, booked_by text, UNIQUE (run_id, step_id));
CREATE FUNCTION book(n text, f text, w text, s int, a int, can_start boolean, dst text DEFAULT NULL) RETURNS text LANGUAGE plpgsql AS $$
DECLARE old text; k int; e app_execution; BEGIN
 dst := COALESCE(dst, w);
 SELECT step_id INTO old FROM workflow_ref WHERE id = n FOR UPDATE;
 UPDATE workflow_ref SET step_id = dst, walk_step_id = w, walk_scheduled_at = s, walk_attempt = a
 WHERE id = n AND closed_at IS NULL AND dst = w AND (step_id IS NULL OR (
       step_id IN (f, w)
       AND NOT (walk_step_id = w AND walk_scheduled_at = s AND walk_attempt > a)));
 GET DIAGNOSTICS k = ROW_COUNT;
 IF k = 0 THEN RETURN 'refused'; END IF;
 IF old IS DISTINCT FROM w THEN  -- only a move books
   INSERT INTO app_execution VALUES (n, w, CASE WHEN can_start THEN 'open' ELSE 'closed' END,
     CASE WHEN can_start THEN NULL ELSE 'choice_hidden_from_app' END, s || '.' || a);
 END IF;
 SELECT * INTO STRICT e FROM app_execution WHERE run_id = n AND step_id = w;
 RETURN 'accepted, execution ' || e.state || COALESCE(' ' || e.code, '') || ', booked by ' || e.booked_by; END $$;
CREATE FUNCTION leave(n text, w text, s int, a int, dst text) RETURNS text LANGUAGE plpgsql AS $$
DECLARE k int; BEGIN
 UPDATE workflow_ref SET step_id = dst, walk_step_id = w, walk_scheduled_at = s, walk_attempt = a
 WHERE id = n AND closed_at IS NULL AND (
      (step_id = w AND NOT (walk_step_id = w AND walk_scheduled_at = s AND walk_attempt > a))
   OR (walk_step_id = w AND (walk_scheduled_at, walk_attempt) <= (s, a)));
 GET DIAGNOSTICS k = ROW_COUNT; RETURN CASE k WHEN 1 THEN 'accepted' ELSE 'refused' END; END $$;
INSERT INTO workflow_ref (id, step_id, walk_step_id, walk_scheduled_at, walk_attempt)
 SELECT k || x, CASE x WHEN 'P' THEN 'P' END, CASE x WHEN 'P' THEN 'P' END, CASE x WHEN 'P' THEN 1 END, CASE x WHEN 'P' THEN 1 END
 FROM unnest(ARRAY['1','2','3','4']) k, unnest(ARRAY['-','P']) x;
-- runs named n- start at S; runs named nP reach S from P
CREATE VIEW r AS SELECT x, NULLIF(x,'-') AS f FROM unnest(ARRAY['-','P']) x;
\echo 1. cannot start: booked closed (10,1), answer lost, repeat (10,2), then the leaving walk takes on_failed, and its repeat
SELECT x, book('1'||x, f, 'S', 10, 1, false) first FROM r;
SELECT x, book('1'||x, f, 'S', 10, 2, false) repeat FROM r;
SELECT x, leave('1'||x, 'S', 20, 1, 'F') leaves FROM r;
SELECT x, leave('1'||x, 'S', 20, 2, 'F') repeat FROM r;
\echo 2. the critique T1: Y (90,1) books an open one; late X (10,1) had found that the app cannot start; X again after the run left
SELECT x, book('2'||x, f, 'S', 90, 1, true) y FROM r;
SELECT x, book('2'||x, f, 'S', 10, 1, false) late_x FROM r;
SELECT x, leave('2'||x, 'S', 95, 1, 'T') leaves FROM r;
SELECT x, book('2'||x, f, 'S', 10, 1, false) late_x_after_leaving FROM r;
\echo 3. X (10,1) lands first and stores a closed one; then Y (90,1) finds that the app can start: the row decides
SELECT x, book('3'||x, f, 'S', 10, 1, false) x_first FROM r;
SELECT x, book('3'||x, f, 'S', 90, 1, true) y FROM r;
\echo 4. a wrongly built booking walk that saves F itself: refused from the first try
SELECT x, book('4'||x, f, 'S', 10, 1, false, 'F') wrong FROM r;
SELECT w.id, w.step_id, count(e.*) executions FROM workflow_ref w LEFT JOIN app_execution e ON e.run_id = w.id GROUP BY 1, 2 ORDER BY 1;
