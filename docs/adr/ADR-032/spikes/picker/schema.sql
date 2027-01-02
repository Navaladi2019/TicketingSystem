-- Who gets asked: simplified tables. Correctness only.
CREATE TABLE approval_request (tenant_id int, id uuid DEFAULT gen_random_uuid(), record_id int, state text DEFAULT 'pending', current_stage int DEFAULT 1,
  current_group_id int, created_at timestamptz DEFAULT now(), expires_at timestamptz DEFAULT now() + interval '7 days', share_at timestamptz DEFAULT now(), PRIMARY KEY (tenant_id, id));
CREATE UNIQUE INDEX ON approval_request (tenant_id, record_id) WHERE state = 'pending';
CREATE INDEX ON approval_request (tenant_id, current_group_id, expires_at, id) WHERE state = 'pending';
CREATE TABLE approval_decision (tenant_id int, request_id uuid, principal_id uuid, PRIMARY KEY (tenant_id, request_id, principal_id));
CREATE TABLE approval_asked (tenant_id int, request_id uuid, stage int, principal_id uuid, asked_at timestamptz DEFAULT now(), expires_at timestamptz NOT NULL, ended_at timestamptz,
  PRIMARY KEY (tenant_id, request_id, stage, principal_id), FOREIGN KEY (tenant_id, request_id) REFERENCES approval_request);
CREATE INDEX approval_asked_open ON approval_asked (tenant_id, principal_id, expires_at, request_id) WHERE ended_at IS NULL;
CREATE TABLE approval_turn (tenant_id int, entity int, state text, stage int, group_id int, last_principal_id uuid, PRIMARY KEY (tenant_id, entity, state, stage, group_id));
CREATE TABLE person (tenant_id int, id uuid, grp int, PRIMARY KEY (tenant_id, id));
INSERT INTO person SELECT 1, md5('p' || i)::uuid, 1 FROM generate_series(1, 10) i;
CREATE SEQUENCE ticket;

-- Names the n people to ask, in order. Runs under the tenant's pick lock unless locked = false.
CREATE FUNCTION pick(req uuid, how text, n int, locked bool) RETURNS uuid[] LANGUAGE plpgsql AS $$
DECLARE c uuid[]; r uuid[]; last uuid; BEGIN
  SELECT array_agg(id) INTO c FROM person WHERE tenant_id = 1 AND grp = 1;
  -- The lock is a statement of its own, so the next one sees what the previous holder committed.
  IF locked THEN PERFORM pg_advisory_xact_lock(hashtextextended('approval_pick:1', 0)); END IF;
  IF how = 'least_busy' THEN
    SELECT array_agg(id ORDER BY waiting, tie) INTO r FROM (
      SELECT p.id, w.waiting, md5(p.id::text || req::text) tie FROM unnest(c) p(id), LATERAL (
        SELECT count(*) waiting FROM (SELECT 1 FROM approval_asked a WHERE a.tenant_id = 1 AND a.principal_id = p.id AND a.ended_at IS NULL AND a.expires_at > now() LIMIT 1000) x) w
      ORDER BY w.waiting, tie LIMIT n) s;
  ELSE
    SELECT last_principal_id INTO last FROM approval_turn WHERE tenant_id = 1 AND entity = 1 AND state = 'approved' AND stage = 1 AND group_id = 1;
    SELECT array_agg(id ORDER BY later, id) INTO r FROM (SELECT id, NOT COALESCE(id > last, true) later FROM unnest(c) p(id) ORDER BY 2, 1 LIMIT n) s;
    INSERT INTO approval_turn VALUES (1, 1, 'approved', 1, 1, r[array_length(r, 1)])
      ON CONFLICT (tenant_id, entity, state, stage, group_id) DO UPDATE SET last_principal_id = EXCLUDED.last_principal_id;
  END IF;
  RETURN r;
END $$;
CREATE FUNCTION ask(how text, n int, locked bool) RETURNS void LANGUAGE plpgsql AS $$
DECLARE q uuid; r uuid[]; BEGIN
  INSERT INTO approval_request (tenant_id, record_id, current_group_id) VALUES (1, nextval('ticket'), 1) RETURNING id INTO q;
  r := pick(q, how, n, locked);
  PERFORM pg_sleep(0.005);
  INSERT INTO approval_asked SELECT 1, q, 1, unnest(r), now(), now() + interval '7 days';
END $$;
-- A decision ends this person's ask, and the request ends the others'.
CREATE FUNCTION decide() RETURNS void LANGUAGE plpgsql AS $$
DECLARE q uuid; BEGIN
  SELECT id INTO q FROM approval_request WHERE tenant_id = 1 AND state = 'pending' ORDER BY random() LIMIT 1 FOR UPDATE SKIP LOCKED;
  IF q IS NULL THEN RETURN; END IF;
  UPDATE approval_request SET state = 'approved' WHERE tenant_id = 1 AND id = q;
  UPDATE approval_asked SET ended_at = now() WHERE tenant_id = 1 AND request_id = q AND ended_at IS NULL;
END $$;
