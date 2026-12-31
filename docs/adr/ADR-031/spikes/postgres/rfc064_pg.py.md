# `rfc064_pg.py`

````python
"""RFC-064 rules on the REAL migrated schema (main 88dade1e0f5, 211 goose rows), PostgreSQL 16.10.
Functions and triggers are copied from rfc064_rules.sql; only table definitions the platform already has are dropped.
Run: uv run --with 'psycopg[binary]' python rfc064_pg.py <dsn-base> <rfc064_rules.sql>"""
import sys, re, uuid, time, threading, psycopg
BASE, RULES = sys.argv[1], sys.argv[2]
def con(role=None, tenant=None):
    u = f"{role}:test-pw-{role}" if role else "pgadmin:pw"
    c = psycopg.connect(f"postgresql://{u}@{BASE}/nava", autocommit=True)
    if tenant: c.execute("select set_config('app.tenant_id',%s,false)", (str(tenant),))
    return c
S = con()
S.execute("""DROP TABLE IF EXISTS admin_restore, support_grant, clock CASCADE;
DROP FUNCTION IF EXISTS enabled_admins(uuid), admin_restore_insert(), admin_restore_guard(), support_wait(), two_person_wait(), clk(), t() CASCADE;
DO $$ BEGIN CREATE ROLE nava_directory LOGIN PASSWORD 'test-pw-nava_directory'; EXCEPTION WHEN duplicate_object THEN NULL; END $$;
GRANT CONNECT ON DATABASE nava TO nava_directory; GRANT USAGE ON SCHEMA public TO nava_directory;""")
src = open(RULES, encoding='utf8').read()
src = src[src.index('CREATE TABLE clock'):src.index("\\set A ")]
drop = ('CREATE TABLE tenants(', 'CREATE TABLE tenant_email_domain(', 'CREATE TABLE principals(', 'CREATE TABLE tenant_admin_group(',
        'CREATE TABLE group_members(', 'GRANT SELECT ON tenants,')
S.execute('\n'.join(l for l in src.split('\n') if not l.startswith(drop)))
S.execute("GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO nava_app,nava_onboard,nava_directory,nava_groupsync")
S.execute("""GRANT SELECT(id,state,state_version) ON tenants TO nava_directory, nava_groupsync;
GRANT SELECT(tenant_id,domain) ON tenant_email_domain TO nava_directory; GRANT SELECT ON tenant_admin_group,group_members TO nava_directory;
GRANT SELECT(tenant_id,id,kind,enabled,deleted_at) ON principals TO nava_directory;
GRANT SELECT ON admin_restore, tenant_admin_group, group_members TO nava_onboard;""")
def pol(name, tab, role, col='tenant_id'):
    S.execute(f"DROP POLICY IF EXISTS {name} ON {tab}")
    S.execute(f"CREATE POLICY {name} ON {tab} FOR SELECT TO {role} USING ({col}=NULLIF(current_setting('app.tenant_id',true),'')::uuid)")
def nopol(name, tab): S.execute(f"DROP POLICY IF EXISTS {name} ON {tab}")
def pols():
    pol('d_ten','tenants','nava_directory','id'); pol('d_dom','tenant_email_domain','nava_directory'); pol('d_ag','tenant_admin_group','nava_directory')
    pol('d_gm','group_members','nava_directory'); pol('d_pr','principals','nava_directory'); pol('g_ten','tenants','nava_groupsync','id')
def shift(d): S.execute("UPDATE clock SET off=%s::interval",(d,))
def seed(admin_enabled=True):
    T,G,ADM,X,Y=[uuid.uuid4() for _ in range(5)]
    with con() as r:
        r.execute("SET session_replication_role=replica")
        r.execute("INSERT INTO tenants(id,state) VALUES(%s,'active')",(T,)); r.execute("INSERT INTO tenant_email_domain VALUES(%s,%s)",(T,f"t{T.hex[:12]}.test"))
        r.execute("INSERT INTO groups(tenant_id,id,keycloak_group_id,path) VALUES(%s,%s,%s,%s)",(T,G,str(G),f"/t/{T}/admins")); r.execute("INSERT INTO tenant_admin_group VALUES(%s,%s)",(T,G))
        for p,e in((ADM,admin_enabled),(X,True),(Y,True)):
            r.execute("INSERT INTO principals(tenant_id,id,keycloak_user_id,enabled,synced_at) VALUES(%s,%s,%s,%s,now())",(T,p,str(p),e))
        r.execute("INSERT INTO group_members(tenant_id,group_id,principal_id,added_at) VALUES(%s,%s,%s,now()-interval '1 year')",(T,G,ADM))
    return T,G,ADM,X,Y
def run(c,sql,a=()):
    try: cur=c.execute(sql,a); return cur.statusmessage if cur.description is None else cur.fetchall()
    except psycopg.Error as e:
        return f"{e.sqlstate} {str(e).splitlines()[0]}"
def file(T): return run(con('nava_directory',T),"INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by) VALUES(t(),gen_random_uuid(),%s,'left','op1')",(f"x@t{T.hex[:12]}.test",))
CONF="UPDATE admin_restore SET state='open',confirmed_by='op2',contact_reference='c' WHERE state='filed'"
PLACE="UPDATE admin_restore SET state='placed',keycloak_user_id='kx' WHERE state='open'"
STOP="UPDATE admin_restore SET state='stopped',stopped_by=%s,stop_reason='objection' WHERE state='open'"
APPR="UPDATE support_grant SET state='approved',decided_by=%s WHERE id=%s"
def confirm(T): return run(con('nava_directory',T),CONF)
def place(T): return run(con('nava_groupsync',T),PLACE)
def member(T,G,P,at="clk()"): S.execute(f"INSERT INTO group_members(tenant_id,group_id,principal_id,added_at) VALUES(%s,%s,%s,{at})",(T,G,P))
def req(T): 
    i=uuid.uuid4(); con('nava_app',T).execute("INSERT INTO support_grant(tenant_id,id) VALUES(t(),%s)",(i,)); return i
def approve(T,P): return run(con('nava_app',T),APPR,(P,req(T)))
def st(T): return S.execute("SELECT state FROM admin_restore WHERE tenant_id=%s ORDER BY filed_at",(T,)).fetchall()
def suspend(c,T):
    c.execute("UPDATE tenants SET state='suspended' WHERE id=%s",(T,))
    c.execute("INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) VALUES(gen_random_uuid(),'state_change','tenant',%s,'op','onboarding')",(str(T),))
def race(first, second, hold=0.6):
    """first runs its statement and holds its transaction; second starts meanwhile; first commits."""
    out={}
    c1,f1=first; c1.execute("BEGIN"); out['1']=f1(c1)
    def two():
        t0=time.time(); out['2']=second[1](second[0]); out['2 waited s']=round(time.time()-t0,1)
    th=threading.Thread(target=two); th.start(); time.sleep(hold); out['1 commit']=run(c1,"COMMIT"); th.join(); return out
def p(n,*a): print(f"{n:5}",*a,flush=True)
print(S.execute("select version()").fetchone()[0])

shift('0')
print("\n-- Missing row policy: what the trigger does when it cannot see a row")
pols(); nopol('g_ten','tenants')
T,G,ADM,X,Y=seed(False); file(T); confirm(T); o=con('nava_onboard',T); o.execute("BEGIN"); suspend(o,T); o.execute("COMMIT"); shift('8 days')
p("P1","groupsync has the column grant on tenants but no policy; tenant is",S.execute("select state,state_version from tenants where id=%s",(T,)).fetchone(),"place ->",place(T))
pol('g_ten','tenants','nava_groupsync','id'); shift('0')
T,G,ADM,X,Y=seed(False); file(T); confirm(T); o=con('nava_onboard',T); o.execute("BEGIN"); suspend(o,T); o.execute("COMMIT"); shift('8 days')
p("P2","same with the policy: place ->",place(T)); shift('0')
nopol('d_pr','principals'); T,*_=seed(True); file(T); r=confirm(T)
p("P3","directory without a policy on principals, one ENABLED admin: confirm ->",r,S.execute("select listed_admins,(not_before-notice_at)::text from admin_restore where tenant_id=%s",(T,)).fetchall())
pols(); T,*_=seed(True); file(T); r=confirm(T)
p("P4","with it ->",r,S.execute("select cardinality(listed_admins),(not_before-notice_at)::text from admin_restore where tenant_id=%s",(T,)).fetchall())

def opened(en=False):
    shift('0'); s=seed(en); file(s[0]); confirm(s[0]); shift('8 days'); return s
print("\n-- Rights as listed in section 3")
p("N0","columns of tenants nava_app may read:",S.execute("select string_agg(column_name,',') from information_schema.column_privileges where table_name='tenants' and grantee='nava_app' and privilege_type='SELECT'").fetchone()[0])
T,G,ADM,X,Y=opened(); p("N1","staff press Stop ->",run(con('nava_app',T),STOP,(Y,)),st(T))
d=S.execute("select pg_get_functiondef('admin_restore_guard'::regproc)").fetchone()[0]
line=[l for l in d.split('\n') if 'FROM tenants WHERE id=OLD.tenant_id' in l][0]
S.execute(d.replace(line,"IF current_user IN ('nava_directory','nava_groupsync') THEN "+line.strip()+" END IF;"))
p("N2","guard reads tenants only for nava_directory and nava_groupsync: Stop ->",run(con('nava_app',T),STOP,(Y,)),st(T))
print("\n-- Same row: stop, complete, repeat")
T,G,ADM,X,Y=opened(); p("C1","stop first, place waits:",race((con('nava_app',T),lambda c:run(c,STOP,(Y,))),(con('nava_groupsync',T),lambda c:run(c,PLACE))),st(T))
T,G,ADM,X,Y=opened(); p("C2","place first, stop waits:",race((con('nava_groupsync',T),lambda c:run(c,PLACE)),(con('nava_app',T),lambda c:run(c,STOP,(Y,)))),st(T))
T,G,ADM,X,Y=opened(); p("C3","two places:",race((con('nava_groupsync',T),lambda c:run(c,PLACE)),(con('nava_groupsync',T),lambda c:run(c,PLACE))),st(T))
shift('0'); T,*_=seed(False); ins="INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by) VALUES(t(),gen_random_uuid(),%s,'left','op1')"; e=(f"x@t{T.hex[:12]}.test",)
p("C4","two filings:",race((con('nava_directory',T),lambda c:run(c,ins,e)),(con('nava_directory',T),lambda c:run(c,ins,e))),st(T))
p("C5","two confirms:",race((con('nava_directory',T),lambda c:run(c,CONF)),(con('nava_directory',T),lambda c:run(c,CONF))),st(T))
i=S.execute("select id from admin_restore where tenant_id=%s",(T,)).fetchone()[0]; con('nava_app',T).execute(STOP,(Y,))
p("C6","repeat a stop by id ->",run(con('nava_app',T),"UPDATE admin_restore SET state='stopped',stopped_by=%s,stop_reason='objection' WHERE id=%s",(Y,i)))
p("C7","stop, then file again ->",file(T),st(T))

print("\n-- Against an approval")
T,G,ADM,X,Y=opened(); g=req(T)
member(T,G,X); S.execute("UPDATE principals SET enabled=false WHERE tenant_id=%s AND id=%s",(T,X))
p("A1","place in progress, X (joined after the notice) approves:",race((con('nava_groupsync',T),lambda c:run(c,PLACE)),(con('nava_app',T),lambda c:run(c,APPR,(X,g)))))
T,G,ADM,X,Y=opened(); member(T,G,X); g=req(T)
p("A2","stop in progress, X approves:",race((con('nava_app',T),lambda c:run(c,STOP,(Y,))),(con('nava_app',T),lambda c:run(c,APPR,(X,g)))),"; after the stop X approves ->",approve(T,X))
shift('0'); T,G,ADM,X,Y=seed(False); file(T); member(T,G,X); g=req(T)
p("A3","confirm in progress, X (joined before the notice) approves:",race((con('nava_directory',T),lambda c:run(c,CONF)),(con('nava_app',T),lambda c:run(c,APPR,(X,g)))))

print("\n-- The wait counts from placed_at, not from the group change")
T,G,ADM,X,Y=opened(); p("W1","place at day 8 ->",place(T)); shift('15 days 1 hour'); member(T,G,X)
p("W1","Keycloak change only succeeds at day 15 (written_at still null:",S.execute("select written_at is null from admin_restore where tenant_id=%s",(T,)).fetchone()[0],"); X approves in the same minute ->",approve(T,X))
p("W2","that row can be stopped by an operator ->",run(con('nava_directory',T),"UPDATE admin_restore SET state='stopped',stopped_by_operator='op3' WHERE state='placed'"),"| a second restore can be filed beside it ->",file(T),st(T))

print("\n-- added_at is the start of the sync transaction")
shift('0'); T,G,ADM,X,Y=seed(False); file(T); s=con('nava_groupsync',T); s.execute("BEGIN"); s.execute("SELECT now()"); time.sleep(.3); r=confirm(T); time.sleep(.3)
s.execute("INSERT INTO group_members(tenant_id,group_id,principal_id) VALUES(%s,%s,%s)",(T,G,X)); s.execute("COMMIT")
p("S1","sync began before the confirm, wrote X after it:",S.execute("select added_at<notice_at from group_members m join admin_restore r using(tenant_id) where principal_id=%s",(X,)).fetchone()[0],"= counts as older; X approves during the notice ->",approve(T,X))

print("\n-- Against suspension and the two-person switch (different rows)")
T,G,ADM,X,Y=opened()
def sus(c): suspend(c,T); return 'suspended'
p("X1","suspend in progress, place:",race((con('nava_onboard',T),sus),(con('nava_groupsync',T),lambda c:run(c,PLACE))),st(T),S.execute("select state from tenants where id=%s",(T,)).fetchone())
def off(c):
    r=run(c,"UPDATE tenants SET access_two_person=false WHERE id=%s",(T,))
    if r.startswith('UPDATE'): c.execute("INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) VALUES(gen_random_uuid(),'update','tenant',%s,'op','onboarding')",(str(T),))
    return r
shift('0'); T,G,ADM,X,Y=seed(False); c=con('nava_onboard',T); c.execute("BEGIN"); r=off(c); c.execute("COMMIT")
p("X2","switch the two-person rule off BEFORE filing ->",r,"; file, confirm ->",file(T),confirm(T),"; setting during the notice:",S.execute("select access_two_person from tenants where id=%s",(T,)).fetchone()[0])
T,G,ADM,X,Y=seed(False); file(T); confirm(T); c=con('nava_onboard',T); c.execute("BEGIN"); p("X3","during the notice ->",off(c)); c.execute("ROLLBACK")

print("\n-- Left-over rows")
shift('0'); T,*_=seed(False); file(T); shift('80 hours'); p("L1","filed, never confirmed, 80 h later: confirm ->",confirm(T),"| file again ->",file(T))
T,G,ADM,X,Y=opened(); shift('40 days'); p("L2","open and lapsed: file again ->",file(T))
T,G,ADM,X,Y=opened(); S.execute("DELETE FROM tenant_admin_group WHERE tenant_id=%s",(T,)); p("L3","admins group deleted during the notice: place ->",place(T))

print("\n-- Who may stop")
S.execute("INSERT INTO principals(tenant_id,id,enabled,synced_at,kind) VALUES(%s,%s,true,now(),'external')",(T,(E:=uuid.uuid4())))
T2,G,ADM,X,Y=opened(); 
p("Q1","nava_app stops with an id that is no person of the tenant ->",run(con('nava_app',T2),STOP,(uuid.uuid4(),)))

print("\n-- Commit checks")
shift('0')
S.execute("ALTER TABLE platform_audit_log DROP CONSTRAINT platform_audit_log_subject_type_check; CREATE CONSTRAINT TRIGGER ar_plat AFTER INSERT OR UPDATE ON admin_restore DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('admin_restore','id')")
S.execute("ALTER TABLE admin_restore DISABLE TRIGGER ar_plat"); T,G,ADM,X,Y=opened(); S.execute("ALTER TABLE admin_restore ENABLE TRIGGER ar_plat")
p("K1","platform commit check on the whole table: staff press Stop ->",run(con('nava_app',T),STOP,(Y,)),st(T)); S.execute("DROP TRIGGER ar_plat ON admin_restore")
S.execute("CREATE CONSTRAINT TRIGGER ar_aud AFTER INSERT OR UPDATE ON admin_restore DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION audit_commit_check('admin_restore','id')")
p("K2","tenant commit check, groupsync has no right to read audit_log: place ->",place(T),st(T)); S.execute("DROP TRIGGER ar_aud ON admin_restore")

print("\n-- Plans, 2,000 tenants with 5 restores each, as nava_app under RLS")
S.execute("ALTER TABLE admin_restore DISABLE TRIGGER USER; SET session_replication_role=replica")
S.execute("INSERT INTO tenants(id,state) SELECT gen_random_uuid(),'active' FROM generate_series(1,2000)")
S.execute("""INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_at,state,confirmed_by,notice_at,lapses_at,placed_at)
 SELECT id,gen_random_uuid(),'a@b.test',repeat('r',200),'op1',now(),CASE WHEN n=1 THEN 'placed' ELSE 'stopped' END,'op2',now()-interval '300 d',now()-interval '280 d',now()-interval '290 d' FROM tenants, generate_series(1,5) n""")
S.execute("SET session_replication_role=origin; ALTER TABLE admin_restore ENABLE TRIGGER USER; ANALYZE admin_restore; ANALYZE tenants")
print("rows",S.execute("select count(*) from admin_restore").fetchone()[0],"heap",S.execute("select pg_size_pretty(pg_relation_size('admin_restore')),pg_size_pretty(pg_relation_size('admin_restore_pkey')),pg_size_pretty(pg_relation_size('admin_restore_one'))").fetchone())
c=con('nava_app',T)
q="EXPLAIN (ANALYZE,BUFFERS) SELECT id,state,not_before,placed_at FROM admin_restore r WHERE r.tenant_id=%s AND (r.state='open' AND r.lapses_at>clk() OR r.state='placed' AND r.placed_at>clk()-interval '7 days')"
for _ in range(3): rows=run(c,q,(T,))
print('\n'.join(x[0] for x in rows))
````
