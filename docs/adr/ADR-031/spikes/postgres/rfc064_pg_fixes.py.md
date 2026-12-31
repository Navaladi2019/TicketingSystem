# `rfc064_pg_fixes.py`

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


def opened(en=False):
    shift('0'); s=seed(en); file(s[0]); confirm(s[0]); shift('8 days'); return s
def off(c,T):
    r=run(c,"UPDATE tenants SET access_two_person=false WHERE id=%s",(T,))
    if r.startswith('UPDATE'): c.execute("INSERT INTO platform_audit_log(id,action,subject_type,subject_key,actor_system,source) VALUES(gen_random_uuid(),'update','tenant',%s,'op','onboarding')",(str(T),))
    return r
def sub(fn,pairs):
    d=S.execute(f"select pg_get_functiondef('{fn}'::regproc)").fetchone()[0]
    for a,b in pairs:
        assert a in d,(fn,a); d=d.replace(a,b)
    S.execute(d)
print("\n== PROPOSED FIXES")
sub('admin_restore_guard',[("SELECT id,state,state_version INTO ten.id,ten.state,ten.state_version FROM tenants WHERE id=OLD.tenant_id;","IF current_user IN ('nava_directory','nava_groupsync') THEN SELECT id,state,state_version INTO ten.id,ten.state,ten.state_version FROM tenants WHERE id=OLD.tenant_id; END IF;"),
 ("ten.state<>'active' OR ten.state_version<>OLD.state_version","ten.state IS DISTINCT FROM 'active' OR ten.state_version IS DISTINCT FROM OLD.state_version"),
 ("OR ten.state<>'active' OR OLD.filed_at","OR ten.state IS DISTINCT FROM 'active' OR OLD.filed_at")])
S.execute("""CREATE OR REPLACE FUNCTION enabled_admins(uuid) RETURNS uuid[] LANGUAGE plpgsql STABLE AS $$ DECLARE a uuid[]; BEGIN
 IF NOT EXISTS(SELECT 1 FROM tenant_admin_group WHERE tenant_id=$1) THEN RAISE EXCEPTION 'administrators group not visible' USING ERRCODE='42501'; END IF;
 IF EXISTS(SELECT 1 FROM tenant_admin_group ag JOIN group_members gm USING(tenant_id,group_id) LEFT JOIN principals p ON p.tenant_id=gm.tenant_id AND p.id=gm.principal_id WHERE ag.tenant_id=$1 AND p.id IS NULL)
 THEN RAISE EXCEPTION 'a member is not visible' USING ERRCODE='42501'; END IF;
 SELECT coalesce(array_agg(p.id ORDER BY p.id),'{}') INTO a FROM tenant_admin_group ag JOIN group_members gm USING(tenant_id,group_id)
 JOIN principals p ON p.tenant_id=gm.tenant_id AND p.id=gm.principal_id WHERE ag.tenant_id=$1 AND p.kind='user' AND p.enabled AND p.deleted_at IS NULL; RETURN a; END $$;
CREATE FUNCTION admin_restore_waiting(admin_restore) RETURNS boolean LANGUAGE sql STABLE AS $$ SELECT $1.state='open' AND $1.lapses_at>clk() OR $1.state='placed' AND ($1.written_at IS NULL OR $1.written_at>clk()-interval '7 days') $$;
CREATE OR REPLACE FUNCTION support_wait() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.state='approved' AND EXISTS(SELECT 1 FROM admin_restore r WHERE r.tenant_id=NEW.tenant_id AND admin_restore_waiting(r) AND (NEW.decided_by=ANY(r.listed_admins)) IS NOT TRUE)
 THEN RAISE EXCEPTION 'admin_restore_wait' USING ERRCODE='42501'; END IF; RETURN NEW; END $$;
DROP INDEX admin_restore_one; CREATE UNIQUE INDEX admin_restore_one ON admin_restore(tenant_id) WHERE state IN('filed','open') OR state='placed' AND written_at IS NULL;""")
S.execute("GRANT EXECUTE ON FUNCTION admin_restore_waiting(admin_restore) TO PUBLIC; GRANT EXECUTE ON FUNCTION enabled_admins(uuid) TO PUBLIC")
pols(); nopol('g_ten','tenants'); T,*_=opened(); p("F1","no policy on tenants: place ->",place(T)); pol('g_ten','tenants','nava_groupsync','id'); p("F1","with it ->",place(T))
nopol('d_pr','principals'); shift('0'); T,*_=seed(True); file(T); p("F2","no policy on principals: confirm ->",confirm(T)); pols(); p("F2","with it ->",confirm(T))
T,G,ADM,X,Y=opened(); S.execute("DELETE FROM tenant_admin_group WHERE tenant_id=%s",(T,)); p("F3","admins group gone: place ->",place(T))
T,G,ADM,X,Y=opened(); place(T); shift('15 days 1 hour'); member(T,G,X); p("F4","Keycloak change 7 days late: X approves ->",approve(T,X),"| second restore beside it ->",file(T))
run(con('nava_groupsync',T),"UPDATE admin_restore SET written_at=now() WHERE state='placed'"); shift('22 days'); p("F4","6 d 23 h after written_at ->",approve(T,X)); shift('22 days 2 hours'); p("F4","7 d 1 h after ->",approve(T,X))
shift('0'); T,G,ADM,X,Y=seed(False); file(T); s=con('nava_groupsync',T); s.execute("BEGIN"); s.execute("SELECT now()"); time.sleep(.2); confirm(T); time.sleep(.2)
s.execute("INSERT INTO group_members(tenant_id,group_id,principal_id) VALUES(%s,%s,%s)",(T,G,X)); s.execute("COMMIT"); p("F5","sync overlapping the confirm: X approves ->",approve(T,X))
shift('0'); T,G,ADM,X,Y=seed(True); file(T); confirm(T); p("F5","listed administrator approves during the notice ->",approve(T,ADM))
T,G,ADM,X,Y=opened(); place(T); run(con('nava_groupsync',T),"UPDATE admin_restore SET written_at=now() WHERE state='placed'"); member(T,G,X); shift('9 days'); r1=file(T),confirm(T)
p("F6","repeat: second restore opened 1 day after the first was placed",r1,"; X (listed in the second, new in the first) approves ->",approve(T,X))
EFF="SELECT t.access_two_person OR EXISTS(SELECT 1 FROM admin_restore r WHERE r.tenant_id=t.id AND admin_restore_waiting(r)) FROM tenants t WHERE t.id=%s"
shift('0'); T,G,ADM,X,Y=seed(False); c=con('nava_onboard',T); c.execute("BEGIN"); off(c,T); c.execute("COMMIT"); a=con('nava_app',T)
b=a.execute(EFF,(T,)).fetchone()[0]; file(T); confirm(T); p("F7","two-person rule in effect, switched off before filing: before",b,"| during the notice",a.execute(EFF,(T,)).fetchone()[0])
shift('0'); T,*_=seed(False); file(T); shift('80 hours'); d=con('nava_directory',T); d.execute("BEGIN")
r=run(d,"UPDATE admin_restore SET state='stopped',stopped_by_operator='op1' WHERE state='filed' AND filed_at<clk()-interval '72 hours' OR state='open' AND lapses_at<=clk()"); r2=run(d,"INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by) VALUES(t(),gen_random_uuid(),%s,'left','op1')",(f"x@t{T.hex[:12]}.test",)); d.execute("COMMIT")
p("F8","filing first closes an expired row, same transaction ->",r,r2,st(T))
````
