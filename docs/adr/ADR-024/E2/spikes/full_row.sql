-- RFC-060 check 1: the whole position write of TICK-1589 (every column it sets),
-- on PostgreSQL 16.10. Does an accepted late attempt change anything but the
-- two walk columns? Built from the text of TICK-1589: its SavePosition isn't
-- written yet, so this is a copy of the rule, not the product's code.
\set ON_ERROR_STOP on
\pset pager off
SELECT version();
CREATE TABLE workflow_ref (id text PRIMARY KEY, closed_at timestamptz, step_id text, cause text,
  record_changed_signal_id text, definition_version_id text, definition_id text, wait_until timestamptz,
  walk_step_id text, walk_scheduled_at int, walk_attempt int, signal_taken_seq bigint NOT NULL DEFAULT 0);

CREATE FUNCTION save(n text, f text, w text, s int, a int, dst text, c text, sig text, wait int, taken bigint DEFAULT NULL)
RETURNS text LANGUAGE plpgsql AS $$
DECLARE k int; BEGIN
 UPDATE workflow_ref SET step_id = dst, cause = c, record_changed_signal_id = sig,
   definition_version_id = 'v1', definition_id = COALESCE(definition_id, 'd1'),
   wait_until = CASE WHEN step_id IS DISTINCT FROM dst THEN clock_timestamp() + make_interval(secs => wait) ELSE wait_until END,
   walk_step_id = w, walk_scheduled_at = s, walk_attempt = a,
   signal_taken_seq = greatest(signal_taken_seq, taken)
 WHERE id = n AND closed_at IS NULL AND (
      step_id IS NULL
   OR (step_id = COALESCE(f, w) AND NOT (walk_step_id = w AND walk_scheduled_at = s AND walk_attempt > a))
   OR (walk_step_id = w AND (walk_scheduled_at, walk_attempt) <= (s, a)));
 GET DIAGNOSTICS k = ROW_COUNT; RETURN CASE k WHEN 1 THEN 'accepted' ELSE 'refused' END; END $$;
-- The row without the two columns that may go back.
CREATE FUNCTION meaning(n text) RETURNS jsonb LANGUAGE sql AS
 $$ SELECT to_jsonb(r) - 'walk_scheduled_at' - 'walk_attempt' FROM workflow_ref r WHERE id = n $$;
CREATE TABLE snap (id text, m jsonb);

\echo
\echo A. first walk S>S, suspended, scheduled again (90,1); late (10,1); then the real next walk S>T
INSERT INTO workflow_ref(id) VALUES ('A');
SELECT save('A',NULL,'S',90,1,'S','c0','sig',3600) AS real;
INSERT INTO snap SELECT 'A', meaning('A');
SELECT pg_sleep(0.05), save('A',NULL,'S',10,1,'S','c0','sig',3600) AS late;
SELECT meaning('A') = m AS only_walk_columns_changed FROM snap WHERE id = 'A';
SELECT save('A','S','T',95,1,'T','c1',NULL,60,7) AS next_walk;

\echo
\echo B. P>S took signal 5 (10,2); continue-as-new S>S (50,1), again (60,1); late (50,1); next walk
INSERT INTO workflow_ref(id) VALUES ('B');
SELECT save('B',NULL,'P',1,1,'P','c0',NULL,60) AS p, save('B','P','S',10,2,'S','c1','sig',3600,5) AS s,
       save('B',NULL,'S',50,1,'S','c1','sig',3600) AS can1, save('B',NULL,'S',60,1,'S','c1','sig',3600) AS can2;
INSERT INTO snap SELECT 'B', meaning('B');
SELECT pg_sleep(0.05), save('B',NULL,'S',50,1,'S','c1','sig',3600) AS late;
SELECT meaning('B') = m AS only_walk_columns_changed FROM snap WHERE id = 'B';
SELECT save('B','S','T',5,1,'T','c1',NULL,60) AS next_walk_clock_set_back;

\echo
\echo C. the late one has from_step_id: P>S (50,2); continue-as-new S>S with the clock set back (20,1); late P>S (50,1)
INSERT INTO workflow_ref(id) VALUES ('C');
SELECT save('C',NULL,'P',1,1,'P','c0',NULL,60) AS p, save('C','P','S',50,2,'S','c1','sig',3600,5) AS s,
       save('C',NULL,'S',20,1,'S','c1','sig',3600) AS can;
INSERT INTO snap SELECT 'C', meaning('C');
SELECT pg_sleep(0.05), save('C','P','S',50,1,'S','c1','sig',3600,5) AS late;
SELECT meaning('C') = m AS only_walk_columns_changed FROM snap WHERE id = 'C';
SELECT save('C','S','T',21,1,'T','c2',NULL,60) AS next_walk;

\echo
\echo D. a walk through a condition, C>Q1 or C>Q2 as the record says. Suspended; scheduled again with the
\echo '   clock set back by more than the suspension lasted (10,1) and takes Q2; late (90,1) saw Q1'
INSERT INTO workflow_ref(id) VALUES ('D');
SELECT save('D',NULL,'P',1,1,'P','c0',NULL,60) AS p, save('D','P','C',10,1,'Q2','c0',NULL,60) AS real,
       save('D','P','C',90,1,'Q1','c0',NULL,60) AS late;
SELECT step_id AS saved_step_run_is_at_q2 FROM workflow_ref WHERE id = 'D';
SELECT save('D','Q2','T',20,1,'T','c0',NULL,60) AS real_next_walk;

\echo
\echo E. no late attempt: P>S (90,1) commits but its answer is lost; attempt 2 is refused as suspended;
\echo '   scheduled again with the clock set back by more than the suspension lasted (10,1)'
INSERT INTO workflow_ref(id) VALUES ('E');
SELECT save('E',NULL,'P',1,1,'P','c0',NULL,60) AS p, save('E','P','S',90,1,'S','c0',NULL,60) AS committed,
       save('E','P','S',10,1,'S','c0',NULL,60) AS real_again;
