# `real_schema.py`

````python
"""ADR-031's final rules on the REAL migrated schema (main 88dade1e0f5, 211 goose rows), PostgreSQL 16.10.
Table, functions, triggers, policies and rights come verbatim from adr031_rules.sql; only the stand-in tables and roles are dropped.
Rights outside admin_restore are those of RFC section 3. Run: uv run --with 'psycopg[binary]' python rfc064_rev1_pg.py <host:port> <adr031_rules.sql>"""
import sys, uuid, time, threading, psycopg
BASE, RULES = sys.argv[1], sys.argv[2]
OWN="=NULLIF(current_setting('app.tenant_id',true),'')::uuid"
def con(role=None, tenant=None):
    c = psycopg.connect(f"postgresql://{role+':test-pw-'+role if role else 'pgadmin:pw'}@{BASE}/nava", autocommit=True)
    if tenant: c.execute("select set_config('app.tenant_id',%s,false)", (str(tenant),))
    return c
S = con()
S.execute("""DROP TABLE IF EXISTS admin_restore, support_grant, clock CASCADE;
DROP FUNCTION IF EXISTS enabled_admins(uuid), admin_restore_insert(), admin_restore_guard(), support_wait(), waiting(text,timestamptz,timestamptz,text,timestamptz), clk(), t(), ar_plat() CASCADE;
DO $$ BEGIN CREATE ROLE nava_directory LOGIN PASSWORD 'test-pw-nava_directory'; EXCEPTION WHEN duplicate_object THEN NULL; END $$;
GRANT CONNECT ON DATABASE nava TO nava_directory; GRANT USAGE ON SCHEMA public TO nava_directory;""")
src=open(RULES,encoding='utf8').read(); src=src[src.index('CREATE TABLE clock'):src.index('CREATE FUNCTION u(n int')]
skip=('CREATE TABLE tenants(','CREATE TABLE tenant_email_domain(','CREATE TABLE principals(','CREATE TABLE tenant_admin_group(','CREATE TABLE group_members(','GRANT SELECT(id,state,state_version) ON tenants','GRANT SELECT ON tenant_email_domain')
S.execute('\n'.join(l for l in src.split('\n') if not l.startswith(skip)))
S.execute("GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO nava_app,nava_directory,nava_groupsync")
S.execute("""GRANT SELECT(id,state,state_version) ON tenants TO nava_directory,nava_groupsync; GRANT SELECT ON tenant_email_domain,tenant_admin_group,group_members TO nava_directory;
GRANT SELECT(tenant_id,id,kind,enabled,deleted_at,email,keycloak_user_id) ON principals TO nava_directory;""")
POL={'d_ten':('tenants','nava_directory','id'),'d_dom':('tenant_email_domain','nava_directory','tenant_id'),'d_ag':('tenant_admin_group','nava_directory','tenant_id'),
     'd_gm':('group_members','nava_directory','tenant_id'),'d_pr':('principals','nava_directory','tenant_id'),'g_ten':('tenants','nava_groupsync','id')}
def drop(n): S.execute(f"DROP POLICY IF EXISTS {n} ON {POL[n][0]}")
def pols():
    for n,(tab,role,col) in POL.items(): drop(n); S.execute(f"CREATE POLICY {n} ON {tab} FOR SELECT TO {role} USING ({col}{OWN})")
pols()
S.execute("DROP TRIGGER IF EXISTS w ON access_change_request; CREATE TRIGGER w BEFORE UPDATE ON access_change_request FOR EACH ROW EXECUTE FUNCTION support_wait()")
def p(n,*a): print(f"{n:4}",*a,flush=True)
def shift(d): S.execute("UPDATE clock SET off=%s::interval",(d,))
def run(c,sql,a=()):
    try: cur=c.execute(sql,a); return cur.statusmessage
    except psycopg.Error as e: return f"{e.sqlstate} {str(e).splitlines()[0]}"
class T:
    def __init__(s, adm=False, colleague=True, members=True):
        shift('0'); s.t,s.g,s.adm,s.x,s.c=[uuid.uuid4() for _ in range(5)]; s.dom=f"t{s.t.hex[:12]}.test"
        with con() as r:
            r.execute("SET session_replication_role=replica"); r.execute("INSERT INTO tenants(id,state) VALUES(%s,'active')",(s.t,)); r.execute("INSERT INTO tenant_email_domain VALUES(%s,%s)",(s.t,s.dom))
            r.execute("INSERT INTO groups(tenant_id,id,keycloak_group_id,path) VALUES(%s,%s,%s,%s)",(s.t,s.g,str(s.g),f"/t/{s.t}/admins")); r.execute("INSERT INTO tenant_admin_group VALUES(%s,%s)",(s.t,s.g))
            for i,e,n in ((s.adm,adm,'old'),(s.x,True,'x'))+(((s.c,True,'c'),) if colleague else ()):
                r.execute("INSERT INTO principals(tenant_id,id,keycloak_user_id,enabled,synced_at,email) VALUES(%s,%s,%s,%s,now(),%s)",(s.t,i,str(i),e,f"{n}@{s.dom}"))
            if members: r.execute("INSERT INTO group_members(tenant_id,group_id,principal_id) VALUES(%s,%s,%s)",(s.t,s.g,s.adm))
    def r(s,role): return con(role,s.t)
    def file(s,c=None): return run(c or s.r('nava_directory'),"INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),%s,'left','op1','op1@nava.test')",(f"x@{s.dom}",))
    def confirm(s,c=None): return run(c or s.r('nava_directory'),"UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed'")
    def seen(s,c=None): return run(c or s.r('nava_groupsync'),"UPDATE admin_restore SET keycloak_user_id=%s WHERE state='open'",(str(s.x),))
    def agree(s,c=None,who=None): return run(c or s.r('nava_app'),"UPDATE admin_restore SET agreed_by=%s WHERE state='open'",(who or s.c,))
    def stop(s,c=None): return run(c or s.r('nava_app'),"UPDATE admin_restore SET state='stopped',stop_reason='objection',stopped_by=%s WHERE state='open'",(s.c,))
    def place(s,c=None): return run(c or s.r('nava_groupsync'),"UPDATE admin_restore SET state='placed' WHERE state='open'")
    def close(s,why,c=None): return run(c or s.r('nava_groupsync'),"UPDATE admin_restore SET state='stopped',stop_reason=%s WHERE state<>'stopped' AND admin_since IS NULL",(why,))
    def since(s,c=None): return run(c or s.r('nava_groupsync'),"UPDATE admin_restore SET state='placed' WHERE state='placed' AND admin_since IS NULL")
    def join(s,c=None,who=None): return run(c or s.r('nava_groupsync'),"INSERT INTO group_members(tenant_id,group_id,principal_id) VALUES(%s,%s,%s)",(s.t,s.g,who or s.x))
    def req(s): i=uuid.uuid4(); s.r('nava_app').execute("INSERT INTO support_grant(tenant_id,id) VALUES(t(),%s)",(i,)); return i
    def approve(s,who,i=None,c=None): i=i or s.req(); return run(c or s.r('nava_app'),"UPDATE support_grant SET state='approved',decided_by=%s WHERE id=%s",(who,i))
    def st(s): return S.execute("SELECT state,stop_reason,admin_since IS NOT NULL FROM admin_restore WHERE tenant_id=%s ORDER BY filed_at",(s.t,)).fetchall()
    def opened(s): return s.file(),s.confirm(),s.seen()
def placed(**k): 
    t=T(colleague=False,**k); t.opened(); shift('8 days'); assert t.place()=='UPDATE 1'; return t
def race(t,r1,f1,r2,f2,hold=.5,end='COMMIT'):
    out={}; c=t.r(r1); c.execute("BEGIN"); out['first']=f1(c)
    def two(): t0=time.time(); out['second']=f2(t.r(r2)); out['waited']=time.time()-t0>.3
    th=threading.Thread(target=two); th.start(); time.sleep(hold); out[end.lower()]=run(c,end); th.join(); return out,t.st()
print(S.execute("select version()").fetchone()[0])
if __name__=='__main__':
    exec(open('cases.py',encoding='utf8').read())
````
