# RFC-053: two functional checks on PostgreSQL 16.10

Run 2026-12-26 in a throwaway container limited to one CPU. Correctness only: nothing here measures speed.

## Setup

```sql
CREATE TABLE app(id int primary key);
CREATE TABLE tenant(app_id int not null, id int primary key, ref text not null, unique(app_id,ref));
CREATE TABLE digest_batch(tenant_id int not null, id bigint generated always as identity, subscriber_id int, topic text, dkey text, state text not null default 'open', due_at timestamptz not null, primary key(tenant_id,id));
CREATE UNIQUE INDEX digest_open ON digest_batch(tenant_id,subscriber_id,topic,dkey) WHERE state='open';
CREATE TABLE notification(tenant_id int not null, id text, batch_id bigint, primary key(tenant_id,id));
INSERT INTO app VALUES(1),(2); INSERT INTO tenant VALUES(1,11,'acme'),(2,22,'acme');
ALTER TABLE tenant ENABLE ROW LEVEL SECURITY; ALTER TABLE tenant FORCE ROW LEVEL SECURITY;
ALTER TABLE notification ENABLE ROW LEVEL SECURITY; ALTER TABLE notification FORCE ROW LEVEL SECURITY;
CREATE POLICY t_app ON tenant USING (app_id = NULLIF(current_setting('notify.app_id',true),'')::int);
CREATE POLICY n_t ON notification USING (tenant_id = NULLIF(current_setting('notify.tenant_id',true),'')::int);
CREATE ROLE notify_api LOGIN; GRANT SELECT ON tenant TO notify_api; GRANT SELECT,INSERT ON notification TO notify_api;
```

**Add** (one transaction): `INSERT INTO digest_batch … ON CONFLICT (tenant_id, subscriber_id, topic, dkey) WHERE state='open' DO UPDATE SET due_at = digest_batch.due_at RETURNING id`, then insert the notification with that batch id.
**Close** (one transaction, READ COMMITTED): `UPDATE digest_batch SET state='closed' WHERE id=… `, then, **in a second statement**, read the notifications of that batch.

## Results

| Test | Order | Result |
|---|---|---|
| T1 | Add `n2` holds its transaction for 2 s; close starts meanwhile | Close waits, then reads `n1,n2` |
| T2 | Close holds its transaction for 2 s; add `n4` starts meanwhile | Close reads `n3`. `n4` lands in a new open batch (id 4) |
| T3 | Two applications each have a tenant called `acme` | No context: 0 tenants. Application 1 finds only its own (11) and 0 rows for tenant 22. Tenant 22 sees 0 notifications, tenant 11 sees its 4 |
| T4 | Tenant 11 inserts a row for tenant 22 | `ERROR: new row violates row-level security policy for table "notification"` |

**Limits:** one run of each fixed order, not a stress test. T3 and T4 used two tables. The second statement in Close matters: a single statement would use a snapshot from before the wait.
