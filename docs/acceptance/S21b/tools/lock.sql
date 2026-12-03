-- S21b criterion 2 (TICK-1010): force one slow filtered list.
-- Takes ACCESS EXCLUSIVE on rfv_text, the side table of the kit's flagged
-- text field (s21b_site_code), waits until a client backend queues behind it
-- (the list statement reads rfv_text), holds it 500 ms more, then commits.
-- run.sh starts this in the background, waits until the lock is granted,
-- then sends the list. Fails if no list queues within 30 s, or if the
-- statement that queued does not read rfv_text.
\set ON_ERROR_STOP on
BEGIN;
LOCK TABLE rfv_text IN ACCESS EXCLUSIVE MODE;
DO $$
DECLARE
  t0 timestamptz := clock_timestamp();
  queued timestamptz;
  who text;
BEGIN
  LOOP
    PERFORM pg_stat_clear_snapshot();
    SELECT a.usename || ' (' || a.backend_type || '), reads rfv_text: ' || (a.query LIKE '%rfv_text%')
      INTO who
      FROM pg_locks l JOIN pg_stat_activity a ON a.pid = l.pid
     WHERE l.relation = 'rfv_text'::regclass AND NOT l.granted
       AND a.pid <> pg_backend_pid() AND a.backend_type = 'client backend'
     LIMIT 1;
    EXIT WHEN who IS NOT NULL;
    IF clock_timestamp() - t0 > interval '30 seconds' THEN
      RAISE EXCEPTION 's21b lock: no list queued behind the lock on rfv_text in 30 s';
    END IF;
    PERFORM pg_sleep(0.005);
  END LOOP;
  queued := clock_timestamp();
  IF who NOT LIKE '%reads rfv_text: true' THEN
    RAISE EXCEPTION 's21b lock: the backend queued behind the lock is not running a statement that reads rfv_text: %', who;
  END IF;
  PERFORM pg_sleep(0.5);
  RAISE NOTICE 's21b lock: % queued behind ACCESS EXCLUSIVE on rfv_text % ms after it was taken; held % ms more, then released',
    who, round(extract(epoch FROM queued - t0) * 1000), round(extract(epoch FROM clock_timestamp() - queued) * 1000);
END $$;
COMMIT;
