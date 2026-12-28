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
CREATE OR REPLACE FUNCTION spike_states(n int, len int, salt text) RETURNS text[] LANGUAGE sql IMMUTABLE AS $$
  SELECT array_agg(left(translate(encode(sha256((salt || g)::bytea), 'base64'), '+/=' || chr(10), 'abc') || md5(salt || g), len)) FROM generate_series(1, n) g $$;;
