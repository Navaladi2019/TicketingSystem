# schema.sql

Archived spike file for ADR-012-A3 (TICK-1876). Kept as Markdown so the docs-only CI rule applies.

~~~~sql
-- Simplified tables: only what the way out needs. No RLS (E1/E6 tested it).
CREATE TABLE workflow_ref(id int PRIMARY KEY, closed_at timestamptz, outcome text, signal_seq int NOT NULL DEFAULT 0);
CREATE TABLE agent_run(id int PRIMARY KEY REFERENCES workflow_ref, status text NOT NULL DEFAULT 'running',
  exit text, closed_at timestamptz,
  CHECK ((closed_at IS NOT NULL) = (status IN ('succeeded','failed','cancelled'))),
  CONSTRAINT agent_run_exit CHECK (CASE status
    WHEN 'succeeded' THEN exit IS NOT NULL AND exit IN ('next','on_rejected','on_timeout')
    WHEN 'failed'    THEN exit IS NOT NULL AND exit = 'on_error'
    ELSE exit IS NULL END));
CREATE TABLE agent_action(run_id int, call_no int, status text NOT NULL DEFAULT 'staged', PRIMARY KEY(run_id,call_no));
CREATE TABLE ai_suggestion(run_id int, call_no int, status text NOT NULL DEFAULT 'pending', expires_at timestamptz NOT NULL, PRIMARY KEY(run_id,call_no));
CREATE UNIQUE INDEX one_open_suggestion ON ai_suggestion(run_id) WHERE status='pending';
CREATE TABLE outbox(id serial PRIMARY KEY, run_id int);

-- finish: the only place that works out the way out. p_failed is a fixed code, not AI content.
CREATE FUNCTION finish(r int, p_failed bool) RETURNS text LANGUAGE plpgsql AS $$
DECLARE x text; n int;
BEGIN
  PERFORM 1 FROM workflow_ref WHERE id=r FOR UPDATE;
  PERFORM 1 FROM agent_run WHERE id=r FOR UPDATE;
  SELECT exit INTO x FROM agent_run WHERE id=r AND closed_at IS NOT NULL;
  IF FOUND THEN RETURN COALESCE(x,'closed, no way out'); END IF;
  -- separate statement: sees what committed while we waited for the lock
  SELECT CASE
    WHEN p_failed THEN 'on_error'
    WHEN EXISTS(SELECT 1 FROM ai_suggestion s WHERE s.run_id=r AND s.status='timed_out') THEN 'on_timeout'
    WHEN EXISTS(SELECT 1 FROM ai_suggestion s WHERE s.run_id=r AND s.status='pending')
      OR EXISTS(SELECT 1 FROM ai_suggestion s JOIN agent_action a USING(run_id,call_no) WHERE s.run_id=r AND s.status='accepted' AND a.status<>'applied')
      THEN NULL
    WHEN EXISTS(SELECT 1 FROM agent_action a WHERE a.run_id=r AND a.status='applied') THEN 'next'
    WHEN EXISTS(SELECT 1 FROM ai_suggestion s WHERE s.run_id=r AND s.status='rejected') THEN 'on_rejected'
    ELSE 'next' END INTO x;
  IF x IS NULL THEN RETURN 'refused: undecided'; END IF;
  UPDATE workflow_ref SET closed_at=now(), outcome=CASE WHEN p_failed THEN 'failed' ELSE 'completed' END WHERE id=r AND closed_at IS NULL;
  UPDATE agent_run SET closed_at=now(), status=CASE WHEN p_failed THEN 'failed' ELSE 'succeeded' END, exit=x WHERE id=r;
  RETURN x;
END $$;
-- decide: accept or reject by a person
CREATE FUNCTION decide(r int, c int, d text) RETURNS text LANGUAGE plpgsql AS $$
DECLARE n int;
BEGIN
  PERFORM 1 FROM workflow_ref WHERE id=r AND closed_at IS NULL FOR UPDATE;
  IF NOT FOUND THEN RETURN '409'; END IF;
  PERFORM 1 FROM agent_run WHERE id=r AND closed_at IS NULL FOR SHARE;
  IF NOT FOUND THEN RETURN '409'; END IF;
  UPDATE ai_suggestion SET status=d WHERE run_id=r AND call_no=c AND status='pending' AND expires_at>clock_timestamp();
  GET DIAGNOSTICS n=ROW_COUNT;
  IF n=0 THEN RETURN '409'; END IF;
  INSERT INTO outbox(run_id) VALUES(r);
  RETURN '200';
END $$;
CREATE FUNCTION expire(r int) RETURNS int LANGUAGE plpgsql AS $$
DECLARE n int;
BEGIN
  UPDATE ai_suggestion SET status='timed_out' WHERE run_id=r AND status='pending' AND expires_at<=clock_timestamp();
  GET DIAGNOSTICS n=ROW_COUNT; RETURN n;
END $$;
~~~~
