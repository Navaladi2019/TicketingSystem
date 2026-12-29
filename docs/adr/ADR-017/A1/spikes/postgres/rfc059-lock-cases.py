import sys,subprocess,threading,queue,time,uuid
C='tick1877-locktest'
def U(x): return "'00000000-0000-4000-8000-0000000000%s'"%x
T,STAFF,BOB,CAROL,ACME,GLOBEX,TYPE=map(U,['a1','01','b0','c0','ac','eb','e1'])
class S:
    def __init__(s,name,role):
        s.name=name;s.p=subprocess.Popen(['docker','exec','-i',C,'psql','-U',role,'-d','nava','-XqAt','-v','VERBOSITY=verbose'],stdin=subprocess.PIPE,stdout=subprocess.PIPE,stderr=subprocess.STDOUT,text=True,encoding='utf8')
        s.q=queue.Queue();threading.Thread(target=lambda:[s.q.put(l.rstrip()) for l in s.p.stdout],daemon=True).start();s.n=0;s.buf=[]
    def send(s,sql):
        s.n+=1;s.t=time.time();s.p.stdin.write('\\set EV 00000\n'+sql+';\n\\echo @@%d :LAST_ERROR_SQLSTATE :LAST_ERROR_MESSAGE :ERROR\n'%s.n);s.p.stdin.flush()
    def wait(s,t=20):
        """output lines, or None if still blocked after t seconds"""
        end=time.time()+t
        while True:
            try:l=s.q.get(timeout=max(.01,end-time.time()))
            except queue.Empty:return None
            if l.startswith('@@%d '%s.n):
                b,s.buf=[x for x in s.buf if 'ERROR' not in x],[]
                if l.endswith(' true'): b.append('ERROR '+l.split(' ',1)[1][:-5])
                s.dt=time.time()-s.t;return b
            s.buf.append(l)
    def __call__(s,sql,t=20): 
        o=[]
        for x in sql.split('; '):
            s.send(x);o=s.wait(t)
            if o is None or err(o): return o
        return o
    def begin(s): return s("BEGIN; SELECT set_config('app.tenant_id',%s,true)"%T)
adm=S('adm','postgres')
def one(q): return adm(q)
def blocked(s): return s.wait(1.6) is None   # longer than deadlock_timeout (1 s)
X="SELECT pg_advisory_xact_lock(hashtextextended('external_sharing:'||%s::uuid::text,0))"%T
Sh=X.replace('xact_lock(','xact_lock_shared(')
EA="SELECT pg_advisory_xact_lock(hashtextextended('external_access:'||%s::uuid::text,0))"%T
COMP="SELECT customer_id FROM external_identity WHERE tenant_id=%s AND principal_id=%s"%(T,BOB)
def ins(i,stamp,req=BOB,by=BOB): return ("INSERT INTO records (tenant_id,id,version,entity_definition_id,schema_version,number,state,requester_id,created_by,data,shared_customer_id) VALUES (%s,'%s',1,%s,1,'N'||left('%s',8),'new',%s,%s,'{}',%s)"%(T,i,TYPE,i,req,by,stamp))
def mv(to): return "UPDATE external_identity SET customer_id=%s WHERE tenant_id=%s AND principal_id=%s; INSERT INTO external_unshare(tenant_id,customer_id,principal_id) SELECT %s,%s,%s"%(to,T,BOB,T,ACME,BOB)
def reset(): one("UPDATE external_identity SET customer_id=%s; DELETE FROM external_unshare; SET session_replication_role=replica; DELETE FROM records; SET session_replication_role=origin"%ACME)
def stamp(i): r=one("SELECT coalesce(right(shared_customer_id::text,2),'empty') FROM records WHERE id='%s'"%i); return {'ac':'Acme','eb':'Globex','empty':'empty'}.get(r[0],r[0]) if r else 'no row'
def err(b): return ' '.join(x for x in (b or []) if 'ERROR' in x)[:150]
def clean():
    w=S('w','nava_worker');w.begin();w("UPDATE records r SET shared_customer_id=NULL FROM external_unshare u WHERE u.tenant_id=r.tenant_id AND r.requester_id=u.principal_id AND r.shared_customer_id=u.customer_id");w('COMMIT')
    w.begin();w(X);w("DELETE FROM external_unshare u WHERE NOT EXISTS (SELECT 1 FROM records r WHERE r.tenant_id=u.tenant_id AND r.requester_id=u.principal_id AND r.shared_customer_id=u.customer_id)");w('COMMIT')
def sess(*roles):
    r=[S(str(i),x) for i,x in enumerate(roles)]
    for s in r:s.begin()
    return r
def new(): return str(uuid.uuid4())
A='nava_app';W='nava_worker'
def log(*a): print(*a,flush=True)

# 1 create commits first
reset();i=new();c,m=sess(A,A);c(Sh);c(COMP);c(ins(i,ACME));m.send(X);b=blocked(m);c('COMMIT');m.wait();m(mv(GLOBEX));m('COMMIT');s1=stamp(i);clean()
log('1 create first: move waited',b,'| stamp after move',s1,'(pause row exists) | after worker',stamp(i),'| pause rows',one('select count(*) from external_unshare')[0])
# 2 move first, code reads company after its lock
reset();i=new();c,m=sess(A,A);m(X);m(mv(GLOBEX));c.send(Sh);b=blocked(c);m('COMMIT');c.wait();co=c(COMP);e=c(ins(i,"'%s'"%co[0]));c('COMMIT');log('2 move first: create waited',b,'| company read',co[0][-2:],'| stamp',stamp(i),err(e))
# 3 move first, code has a stale company and takes no lock: the trigger alone
for role in(A,W):
    reset();i=new();c,m=sess(role,A);m(X);m(mv(GLOBEX));c.send(ins(i,ACME));b=blocked(c);m('COMMIT');e=c.wait();c('COMMIT');log('3 stale code,',role,': trigger waited',b,'|',err(e),'|',stamp(i))
# 3m mutant: STABLE trigger
one("ALTER FUNCTION records_stamp_check() STABLE");reset();i=new();c,m=sess(A,A);m(X);m(mv(GLOBEX));c.send(ins(i,ACME));b=blocked(c);m('COMMIT');e=c.wait();c('COMMIT');log('3m mutant STABLE function: waited',b,'|',err(e),'| stamp',stamp(i));one("ALTER FUNCTION records_stamp_check() VOLATILE")
# 4 requester change Carol->Bob on a stamped ticket, against the move, both orders
def carol(i): adm("SET session_replication_role=replica; "+ins(i,ACME,CAROL,CAROL)+"; SET session_replication_role=origin")
CH="UPDATE records SET requester_id=%s, version=version+1 WHERE tenant_id=%s AND id='%s'"
for role in(A,W):
    reset();i=new();carol(i);u,m=sess(role,A);u(CH%(BOB,T,i));m.send(X);b=blocked(m);u('COMMIT');m.wait();m(mv(GLOBEX));m('COMMIT');s1=stamp(i);clean();log('4a',role,'requester change first: move waited',b,'|',s1,'->',stamp(i))
    reset();i=new();carol(i);u,m=sess(role,A);m(X);m(mv(GLOBEX));u.send(CH%(BOB,T,i));b=blocked(u);m('COMMIT');e=u.wait();u('COMMIT');log('4b',role,'move first: change waited',b,'|',stamp(i),err(e))
# 5 code holds the shared lock, a move queues, the trigger takes it again
reset();i=new();c,m=sess(A,A);c(Sh);m.send(X);blocked(m);e=c(ins(i,ACME),5);log('5 second shared lock with a move queued: blocked',e is None,'%.2fs'%c.dt,err(e));c('COMMIT');m.wait();m('ROLLBACK')
def drain(d,then={}):
    r={}
    for _ in range(12):
        for n,s in d.items():
            if n in r: continue
            o=s.wait(.4)
            if o is None: continue
            e=err(o)
            if not e and n in then: s.send(then.pop(n)); continue
            r[n]=(e or 'ok'); s('ROLLBACK' if e else 'COMMIT')
    return r
DEF="SELECT id FROM entity_definitions WHERE key='incident' FOR UPDATE"
# 6a external_access then new lock (UpdateCustomer's first statement today is Lock)
for k in range(3):
    reset();i=new();c,p,m=sess(A,A,A);c(Sh);p(DEF);m(EA);p.send(EA);m.send(X);c.send(ins(i,ACME));log('6a external_access, then new lock:',drain(dict(create=c,publish=p,move=m)))
# 6b create first, then publish, then move
reset();i=new();c,p,m=sess(A,A,A);c(Sh);p(DEF);m.send(X);c.send(ins(i,ACME));p.send(EA);log('6b new lock, then external_access; create first:',drain(dict(create=c,publish=p,move=m),{'move':EA}),stamp(i))
# 6c move first, publish holds the type row and external_access
reset();i=new();c,p,m=sess(A,A,A);m(X);p(DEF);p(EA);c.send(Sh);m.send(EA);p.send('SELECT 1');log('6c new lock, then external_access; move first:',drain(dict(create=c,publish=p,move=m),{'create':ins(i,ACME)}),stamp(i))
# 7 step 4 holds the exclusive lock and touches a record row held by a requester change
reset();i=new();carol(i);u,w=sess(A,W);u("SELECT 1 FROM records WHERE tenant_id=%s AND id='%s' FOR NO KEY UPDATE"%(T,i));w(X);w.send("UPDATE records SET shared_customer_id=NULL WHERE tenant_id=%s AND id='%s'"%(T,i));w.wait(.3);u.send(CH%(BOB,T,i))
r={}
for _ in range(6):
    for n,s in(('change',u),('worker',w)):
        if n not in r:
            o=s.wait(.5)
            if o is not None:r[n]=err(o) or 'ok';s('ROLLBACK' if err(o) else 'COMMIT')
log('7 mutant: last batch and step 4 in one transaction:',r,stamp(i))
# 8 unique-value lock taken before / after the new lock, with a move queued
reset();a,b_,m=sess(A,A,A);V="SELECT pg_advisory_xact_lock(4242)";b_(V);a(Sh);m.send(X);m.wait(.3);b_.send(Sh);b_.wait(.2);a.send(V);r={}
t0=time.time()
for _ in range(10):
    for n,s in(('holds value',b_),('holds shared',a),('move',m)):
        if n not in r:
            o=s.wait(.2)
            if o is not None:r[n]=(err(o) or 'ok')+' %.1fs'%s.dt;s('ROLLBACK' if err(o) else 'COMMIT')
log('8 opposite order of value lock and shared lock, move queued:',r)
