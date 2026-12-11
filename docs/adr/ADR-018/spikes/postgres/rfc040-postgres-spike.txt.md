Archived verbatim: `rfc040-postgres-spike.txt`

~~~~txt
##### draft.sql
SET ROLE nava_migrator; BEGIN; SET LOCAL lock_timeout='5s';
ALTER TABLE tenants ADD state_version bigint NOT NULL DEFAULT 1;
ALTER TABLE tenants DROP CONSTRAINT tenants_state_check, ADD CONSTRAINT tenants_state_check CHECK (state IN ('provisioning','active','suspended','abandoned'));
CREATE FUNCTION tenants_state_transition() RETURNS trigger LANGUAGE plpgsql SET search_path=pg_catalog,public AS $$ BEGIN
 IF (OLD.state,NEW.state) NOT IN (('provisioning','active'),('active','suspended'),('suspended','active'),('provisioning','abandoned')) THEN
  RAISE EXCEPTION 'illegal % -> %',OLD.state,NEW.state USING ERRCODE='42501'; END IF;
 NEW.state_version := OLD.state_version+1; RETURN NEW; END $$;
CREATE TRIGGER tenants_state_transition BEFORE UPDATE OF state,state_version ON tenants FOR EACH ROW EXECUTE FUNCTION tenants_state_transition();
CREATE POLICY tenants_suspend ON tenants FOR UPDATE TO nava_onboard USING (id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND state='active') WITH CHECK (id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND state='suspended');
CREATE POLICY tenants_reactivate ON tenants FOR UPDATE TO nava_onboard USING (id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND state='suspended') WITH CHECK (id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND state='active');
CREATE POLICY tenants_abandon ON tenants FOR UPDATE TO nava_onboard USING (id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND state='provisioning') WITH CHECK (id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND state='abandoned');
GRANT SELECT(state_version) ON tenants TO nava_onboard;
DROP POLICY email_domain_release ON tenant_email_domain;
CREATE POLICY email_domain_release ON tenant_email_domain FOR DELETE TO nava_onboard USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state='abandoned'));
GRANT SELECT(domain) ON tenant_email_domain TO nava_onboard;
CREATE POLICY binding_release ON tenant_identity_binding FOR DELETE TO nava_onboard USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND tenant_id IN (SELECT id FROM tenants WHERE state='abandoned'));
CREATE POLICY binding_onboard_select ON tenant_identity_binding FOR SELECT TO nava_onboard USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT DELETE, SELECT(tenant_id) ON tenant_identity_binding TO nava_onboard;
CREATE CONSTRAINT TRIGGER tenant_identity_binding_platform_audit_commit_check_del AFTER DELETE ON tenant_identity_binding DEFERRABLE INITIALLY DEFERRED FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant','tenant_id');
COMMIT;
##### t.py  (usage: python t.py PORT)
import psycopg,uuid,threading,time,random,sys,collections
PORT=sys.argv[1]
def C(u): return psycopg.connect(host='127.0.0.1',port=PORT,user=u,password='x',dbname='nava',autocommit=False)
def begin(c,t): c.execute("select set_config('app.tenant_id',%s,true)",(t,))
def audit(c,t,a): c.execute("insert into platform_audit_log(id,action,subject_type,subject_key,actor_system,source) values(%s,%s,'tenant',%s,'t','system')",(str(uuid.uuid4()),a,t))
S=C('pgadmin');O=C('nava_onboard')
def mk(state='provisioning',dom=True,bind=False):
    t=str(uuid.uuid4()); d=f"{t}.test"
    begin(O,t); O.execute("insert into tenants(id,state) values(%s,'provisioning')",(t,))
    O.execute("insert into tenant_email_domain values(%s,%s)",(t,d)); audit(O,t,'create'); 
    if bind: O.execute("insert into tenant_identity_binding(tenant_id,issuer,org_id) values(%s,'i',%s)",(t,t))
    O.commit()
    for s in {'provisioning':[],'active':['active'],'suspended':['active','suspended'],'abandoned':['abandoned']}[state]:
        S.execute("update tenants set state=%s where id=%s",(s,t)); audit(S,t,'state_change'); S.commit()
    return t
def st(t): r=S.execute("select state from tenants where id=%s",(t,)).fetchone()[0]; S.commit(); return r
def code(f,c):
    try: r=f(); c.commit(); return r
    except psycopg.Error as e: c.rollback(); return e.sqlstate
print("== CI-1 pairs")
SS=['provisioning','active','suspended','abandoned']
for who,c in (('super',S),('onboard',O)):
    ok=[];bad=collections.Counter()
    for a in SS:
        for b in SS:
            t=mk(a)
            def f():
                begin(c,t); n=c.execute("update tenants set state=%s where id=%s",(b,t)).rowcount
                if n: audit(c,t,'state_change')
                return n
            r=code(f,c)
            if r==1: ok.append(a+'>'+b)
            else: bad[str(r)]+=1
    print(who,ok,dict(bad))
# policy only
S.execute("alter table tenants disable trigger tenants_state_transition");S.commit()
res=[]
for a in SS:
    for b in SS:
        S.execute("select 1"); 
        t=mk(a)
        def f():
            begin(O,t); n=O.execute("update tenants set state=%s where id=%s",(b,t)).rowcount
            if n and a!=b: audit(O,t,'state_change')
            return n
        if code(f,O)==1: res.append(a+'>'+b)
S.execute("alter table tenants enable trigger tenants_state_transition");S.commit()
print("trigger off, onboard:",res)
t=mk('active')
def f(): 
    S.execute("set local session_replication_role=replica"); n=S.execute("update tenants set state='abandoned' where id=%s",(t,)).rowcount; return n
print("superuser replica role active>abandoned:",code(f,S),st(t))
print("== CI-2 release")
for tb,own in (('tenant_email_domain',1),('tenant_identity_binding',1)):
    T={s:mk(s,bind=True) for s in SS}; out={}
    for s in SS:
        def f():
            begin(O,T[s]); n=O.execute(f"delete from {tb} where tenant_id=%s",(T[s],)).rowcount
            if n: audit(O,T[s],'update')
            return n
        out['own '+s]=code(f,O)
    v=mk('abandoned',bind=True)
    def f(): begin(O,T['active']); return O.execute(f"delete from {tb} where tenant_id=%s",(v,)).rowcount
    out['other abandoned']=code(f,O)
    def f(): begin(O,T['abandoned']); return O.execute(f"delete from {tb} where tenant_id=any(%s::uuid[])",([v,T['active']],)).rowcount
    out['many']=code(f,O)
    print(tb,out)
t=mk('abandoned')
def f(): begin(O,t); r=[x[0] for x in O.execute("delete from tenant_email_domain where tenant_id=%s returning domain",(t,))]; audit(O,t,'update'); return len(r)
print("returning domain:",code(f,O))
print("== race activate/abandon")
def run(n,A,B,mkf):
    res=collections.Counter(); ca,cb=C('nava_onboard'),C('nava_onboard')
    for i in range(n):
        t=mkf(); bar=threading.Barrier(2); r={}
        def w(k,fn,c):
            bar.wait(); time.sleep(random.random()*0.004)
            try: r[k]=fn(c,t)
            except psycopg.Error as e: c.rollback(); r[k]=e.sqlstate
        ts=[threading.Thread(target=w,args=a) for a in (('a',A,ca),('b',B,cb))]
        [x.start() for x in ts];[x.join() for x in ts]
        b=S.execute("select count(*) from tenant_identity_binding where tenant_id=%s",(t,)).fetchone()[0];S.commit()
        res[(r['a'],r['b'],st(t),'binding' if b else 'none')]+=1
    print(dict(res))
def upd(to):
    def f(c,t):
        begin(c,t); n=c.execute("update tenants set state=%s where id=%s and state='provisioning'",(to,t)).rowcount
        if n: audit(c,t,'state_change')
        time.sleep(random.random()*0.003)
        c.commit(); return n
    return f
run(500,upd('active'),upd('abandoned'),mk)
def abandon(c,t):
    begin(c,t); n=c.execute("update tenants set state='abandoned' where id=%s and state='provisioning'",(t,)).rowcount
    c.execute("delete from tenant_identity_binding where tenant_id=%s",(t,)); audit(c,t,'state_change')
    c.commit(); return n
def bind(lock):
    def f(c,t):
        begin(c,t)
        if lock:
            if not c.execute("select state from tenants where id=%s and state='provisioning' for share",(t,)).fetchone(): c.rollback(); return 'refused'
        c.execute("insert into tenant_identity_binding(tenant_id,issuer,org_id) values(%s,'i',%s)",(t,t)); audit(c,t,'update')
        time.sleep(random.random()*0.003); c.commit(); return 1
    return f
print("== bind(a) vs abandon(b), today's Bind"); run(500,bind(False),abandon,mk)
print("== bind with FOR SHARE"); run(500,bind(True),abandon,mk)
print("== repeat cancel with late binding, no audit entry")
t=mk(bind=False)
# force interleave
c1=C('nava_onboard'); begin(c1,t); c1.execute("insert into tenant_identity_binding(tenant_id,issuer,org_id) values(%s,'i',%s)",(t,t)); audit(c1,t,'update')
c2=C('nava_onboard'); print("abandon while bind open:",abandon(c2,t)); c1.commit(); print("bind commit ok; state",st(t))
def f(): begin(O,t); return O.execute("delete from tenant_identity_binding where tenant_id=%s",(t,)).rowcount
print("repeat delete, no entry:",code(f,O))
def f(): begin(O,t); n=O.execute("delete from tenant_identity_binding where tenant_id=%s",(t,)).rowcount; audit(O,t,'update'); return n
print("repeat delete, with entry:",code(f,O))
##### t2.py (usage: python t2.py PORT)
import psycopg,uuid,threading,time,random,sys,collections
PORT=sys.argv[1]
def C(u): return psycopg.connect(host='127.0.0.1',port=PORT,user=u,password='x',dbname='nava',autocommit=False)
def begin(c,t): c.execute("select set_config('app.tenant_id',%s,true)",(t,))
def audit(c,t,a): c.execute("insert into platform_audit_log(id,action,subject_type,subject_key,actor_system,source) values(%s,%s,'tenant',%s,'t','system')",(str(uuid.uuid4()),a,t))
S=C('pgadmin');O=C('nava_onboard')
def mk(state='provisioning',dom=True,bind=False):
    t=str(uuid.uuid4()); d=f"{t}.test"
    begin(O,t); O.execute("insert into tenants(id,state) values(%s,'provisioning')",(t,))
    O.execute("insert into tenant_email_domain values(%s,%s)",(t,d)); audit(O,t,'create'); 
    if bind: O.execute("insert into tenant_identity_binding(tenant_id,issuer,org_id) values(%s,'i',%s)",(t,t))
    O.commit()
    for s in {'provisioning':[],'active':['active'],'suspended':['active','suspended'],'abandoned':['abandoned']}[state]:
        S.execute("update tenants set state=%s where id=%s",(s,t)); audit(S,t,'state_change'); S.commit()
    return t
def st(t): r=S.execute("select state from tenants where id=%s",(t,)).fetchone()[0]; S.commit(); return r
def code(f,c):
    try: r=f(); c.commit(); return r
    except psycopg.Error as e: c.rollback(); return e.sqlstate
print("== race activate/abandon")
def run(n,A,B,mkf):
    res=collections.Counter(); ca,cb=C('nava_onboard'),C('nava_onboard')
    for i in range(n):
        t=mkf(); bar=threading.Barrier(2); r={}
        def w(k,fn,c):
            bar.wait(); time.sleep(random.random()*0.004)
            try: r[k]=fn(c,t)
            except psycopg.Error as e: c.rollback(); r[k]=e.sqlstate
        ts=[threading.Thread(target=w,args=a) for a in (('a',A,ca),('b',B,cb))]
        [x.start() for x in ts];[x.join() for x in ts]
        b=S.execute("select count(*) from tenant_identity_binding where tenant_id=%s",(t,)).fetchone()[0];S.commit()
        res[(r['a'],r['b'],st(t),'binding' if b else 'none')]+=1
    print(dict(res))
def upd(to):
    def f(c,t):
        begin(c,t); n=c.execute("update tenants set state=%s where id=%s and state='provisioning'",(to,t)).rowcount
        if n: audit(c,t,'state_change')
        time.sleep(random.random()*0.003)
        c.commit(); return n
    return f
def abandon(c,t):
    begin(c,t); n=c.execute("update tenants set state='abandoned' where id=%s and state='provisioning'",(t,)).rowcount
    c.execute("delete from tenant_identity_binding where tenant_id=%s",(t,)); audit(c,t,'state_change')
    c.commit(); return n
def bind(lock):
    def f(c,t):
        begin(c,t)
        if lock:
            if not c.execute("select state from tenants where id=%s and state='provisioning' for share",(t,)).fetchone(): c.rollback(); return 'refused'
        c.execute("insert into tenant_identity_binding(tenant_id,issuer,org_id) values(%s,'i',%s)",(t,t)); audit(c,t,'update')
        time.sleep(random.random()*0.003); c.commit(); return 1
    return f

t=mk(); abandon(O,t); print('bind after abandon commit:',code(lambda: bind(False)(O,t),O))
def runj(lock):
    global time
    run(150,bind(lock),abandon,mk)
t=mk(); bind(False)(O,t); print('abandon after bind:',abandon(O,t), S.execute("select count(*) from tenant_identity_binding where tenant_id=%s",(t,)).fetchone())
S.commit()
for lock in (False,True):
    # forced interleave: bind inserted and open, abandon starts, bind commits
    t=mk(); c1=C('nava_onboard'); begin(c1,t)
    if lock: print('share row:',c1.execute("select state from tenants where id=%s and state='provisioning' for share",(t,)).fetchone())
    c1.execute("insert into tenant_identity_binding(tenant_id,issuer,org_id) values(%s,'i',%s)",(t,t)); audit(c1,t,'update')
    c2=C('nava_onboard'); th=threading.Thread(target=abandon,args=(c2,t)); th.start(); time.sleep(.5); print('lock',lock,'abandon waiting:',th.is_alive()); c1.commit(); th.join()
    print(st(t),S.execute("select count(*) from tenant_identity_binding where tenant_id=%s",(t,)).fetchone()); S.commit()
~~~~
