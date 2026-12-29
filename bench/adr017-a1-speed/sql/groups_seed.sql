-- Case 6's groups: 5 in every company with 10 members each, and 10 in company
-- 25. Person 0 of company 23 is in none, of 24 in one, of 25 in ten; so are
-- persons 0 of the companies the lists use (1, 2 and 22), in one.
UPDATE external_customer SET share_tickets = true;;
INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version)
  SELECT tenant_id, spike_id('type' || n), 'type' || n, 'Type ' || n, 'Q' || chr(64 + n), 1 FROM spike_def, generate_series(2, 20) n WHERE tn = 0;;
INSERT INTO external_customer_group (tenant_id, id, customer_id, name)
  SELECT d.tenant_id, spike_id('cgroup' || c.c || '/' || g), c.id, 'Group ' || g FROM spike_company c, generate_series(1, CASE WHEN c.c = 25 THEN 10 ELSE 5 END) g, spike_def d WHERE d.tn = 0;;
INSERT INTO external_customer_group_member (tenant_id, group_id, principal_id, customer_id)
  SELECT d.tenant_id, spike_id('cgroup' || c.c || '/' || 1 + k % 5), spike_id('person' || c.c || '/' || k), c.id FROM spike_company c, generate_series(1, 49) k, spike_def d WHERE d.tn = 0
  UNION ALL SELECT d.tenant_id, spike_id('cgroup' || c.c || '/1'), spike_id('person' || c.c || '/0'), c.id FROM spike_company c, spike_def d WHERE d.tn = 0 AND c.c IN (1, 2, 22, 24)
  UNION ALL SELECT d.tenant_id, spike_id('cgroup25/' || g), spike_id('person25/0'), c.id FROM spike_company c, generate_series(1, 10) g, spike_def d WHERE d.tn = 0 AND c.c = 25;;
-- Company 26 doesn't share.
UPDATE external_customer SET share_tickets = false WHERE id = spike_id('company26');;
-- A small tenant: number 1, with one company of 5 people that shares. Its
-- person 0 is in the company's only group.
INSERT INTO external_customer (tenant_id, id, name, share_tickets) SELECT tenant_id, spike_id('small'), 'Small', true FROM spike_def WHERE tn = 1;;
INSERT INTO external_customer_domain (tenant_id, domain, customer_id) SELECT tenant_id, 'small.test', spike_id('small') FROM spike_def WHERE tn = 1;;
INSERT INTO principals (tenant_id, id, enabled, synced_at, kind, email)
  SELECT tenant_id, spike_id('smallperson' || k), true, now(), 'external', 'p' || k || '@small.test' FROM spike_def, generate_series(0, 4) k WHERE tn = 1;;
INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, customer_id, email_domain, state)
  SELECT tenant_id, spike_id('smallidentity' || k), spike_id('smallperson' || k), 'email', 'p' || k || '@small.test', spike_id('small'), 'small.test', 'active' FROM spike_def, generate_series(0, 4) k WHERE tn = 1;;
INSERT INTO external_customer_group (tenant_id, id, customer_id, name) SELECT tenant_id, spike_id('smallgroup'), spike_id('small'), 'Group' FROM spike_def WHERE tn = 1;;
INSERT INTO external_customer_group_member (tenant_id, group_id, principal_id, customer_id) SELECT tenant_id, spike_id('smallgroup'), spike_id('smallperson0'), spike_id('small') FROM spike_def WHERE tn = 1;;
INSERT INTO external_access_settings (tenant_id, doc) SELECT s.tenant_id, x.doc FROM spike_def s, external_access_settings x, spike_def b WHERE s.tn = 1 AND b.tn = 0 AND x.tenant_id = b.tenant_id;;
INSERT INTO portal_address (host, tenant_id) SELECT 'small.portal.example', tenant_id FROM spike_def WHERE tn = 1;;
-- One session for every outside user, so the check finds its own by the index.
INSERT INTO external_session (tenant_id, token_hash, identity_id, created_at, expires_at, idle_at)
  SELECT tenant_id, sha256(('seed' || id)::bytea), id, now(), now() + interval '100 hours', now() FROM external_identity;;
CREATE OR REPLACE FUNCTION spike_states(n int, len int, salt text) RETURNS text[] LANGUAGE sql IMMUTABLE AS $$
  SELECT array_agg(left(translate(encode(sha256((salt || g)::bytea), 'base64'), '+/=' || chr(10), 'abc') || md5(salt || g), len)) FROM generate_series(1, n) g $$;;
