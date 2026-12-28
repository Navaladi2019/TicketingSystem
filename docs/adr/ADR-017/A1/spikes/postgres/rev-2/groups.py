import pathlib
src=pathlib.Path('locktest/final.py').read_text(encoding='utf8').split('# 1 create commits first')[0]
exec(src)
GA,GG=U('91'),U('92')
CO="SELECT 1 FROM external_customer WHERE tenant_id=%s AND id=%s FOR "
IDL="SELECT 1 FROM external_identity WHERE tenant_id=%s AND principal_id=%s FOR UPDATE"%(T,BOB)
DELM="DELETE FROM external_customer_group_member WHERE tenant_id=%s AND principal_id=%s"%(T,BOB)
UPD="UPDATE external_identity SET customer_id=%s WHERE tenant_id=%s AND principal_id=%s"%(GLOBEX,T,BOB)
UNS="INSERT INTO external_unshare(tenant_id,customer_id,principal_id) VALUES (%s,%s,%s)"%(T,ACME,BOB)
def addm(g=GA,c=ACME,p=BOB): return "INSERT INTO external_customer_group_member(tenant_id,group_id,principal_id,customer_id) VALUES (%s,%s,%s,%s)"%(T,g,p,c)
RT="INSERT INTO external_customer_group_right(tenant_id,group_id,entity_definition_id) VALUES (%s,%s,%s)"%(T,GA,TYPE)
DEF="SELECT id FROM entity_definitions WHERE key='incident' FOR UPDATE"
DEFK="SELECT id FROM entity_definitions WHERE key='incident' FOR KEY SHARE"
UC="UPDATE external_customer SET version=version+1 WHERE tenant_id=%s AND id=%s"%(T,ACME)
def reset2():
    one("DELETE FROM external_customer_group_member; DELETE FROM external_customer_group_right; DELETE FROM external_customer_group");reset()
    one("INSERT INTO external_customer_group(tenant_id,id,customer_id,name) VALUES (%s,%s,%s,'IT'),(%s,%s,%s,'IT')"%(T,GA,ACME,T,GG,GLOBEX))
def cnt(): return one("SELECT count(*) FROM external_customer_group_member m JOIN external_identity i USING (tenant_id,principal_id) WHERE m.customer_id IS DISTINCT FROM i.customer_id")[0]+' wrong of '+one("SELECT count(*) FROM external_customer_group_member")[0]
def drain(d):
    """d: name -> [session, [statements still to send]]; the first was already sent"""
    r={}
    for _ in range(24):
        for n,(s,rest) in d.items():
            if n in r: continue
            o=s.wait(.25)
            if o is None: continue
            e=err(o)
            if not e and rest: s.send(rest.pop(0)); continue
            r[n]=e or 'ok'; s('ROLLBACK' if e else 'COMMIT')
    return r
# A keys
reset2();a,=sess(A)
def tryit(q): a('SAVEPOINT x');e=err(a(q));a('ROLLBACK TO x');return e or 'ACCEPTED'
log('A1 member of Acme put in Globex group, customer Globex:',tryit(addm(GG,GLOBEX)))
log('A2 same, customer Acme:',tryit(addm(GG,ACME)))
log('A3 same, customer_id NULL (column nullable):',tryit(addm(GG,'NULL')))
a('ROLLBACK')
# B add against move
reset2();g,m=sess(A,A);g(CO%(T,ACME)+'NO KEY UPDATE');g(addm());m(X);m(EA);m.send(IDL);b=blocked(m);g('COMMIT');m.wait()
for q in(DELM,UPD,UNS): e=err(m(q))
m('COMMIT');log('B1 add first: move waited',b,err([e]) if e else 'ok','|',cnt())
reset2();g,m=sess(A,A);m(X);m(EA);m(IDL);m(DELM);m(UPD);g(CO%(T,ACME)+'NO KEY UPDATE');g.send(addm());b=blocked(g);m('COMMIT');e=err(g.wait());g('ROLLBACK');log('B2 move first: add waited',b,'|',e,'|',cnt())
# B3 mutant: move deletes memberships without locking the person first
reset2();g,m=sess(A,A);m(X);m(EA);m(DELM);g(CO%(T,ACME)+'NO KEY UPDATE');g(addm());g('COMMIT');e=err(m(UPD));m('COMMIT');log('B3 mutant, no person lock:',e or 'ok','|',cnt())
# C company-row lock strength: move holds the person, then writes the pause row (FK to the company)
for k in('UPDATE','NO KEY UPDATE'):
    res=[]
    for _ in range(3):
        reset2();g,m=sess(A,A);g(CO%(T,ACME)+k);m(X);m(EA);m(IDL);m(DELM);m(UPD);g.send(addm());time.sleep(.2);m.send(UNS);res.append(drain(dict(add=[g,[]],move=[m,[]])))
    log('C company row FOR',k,res)
# C2 does a company-row lock hold up a stamped create?
for k in('UPDATE','NO KEY UPDATE'):
    reset2();g,c=sess(A,A);g(CO%(T,ACME)+k);c(Sh);c.send(ins(new(),ACME));b=blocked(c);g('COMMIT');e=err(c.wait()) if b else '';c('COMMIT');log('C2 company row FOR',k,': stamped create waited',b,e)
# D rights against publish
for nm,first in(('external_access first, as the package does today',[EA,CO%(T,ACME)+'NO KEY UPDATE']),('type row, then external_access',[DEFK,EA,CO%(T,ACME)+'NO KEY UPDATE'])):
    res=[]
    for _ in range(3):
        reset2();g,p=sess(A,A)
        if first[0]==EA:
            for q in first: g(q)
            p(DEF);g.send(RT);time.sleep(.2);p.send(EA);res.append(drain(dict(rights=[g,[]],publish=[p,[]])))
        else:
            g(first[0]);p.send(DEF);time.sleep(.2);g.send(first[1]);res.append(drain(dict(rights=[g,[first[2],RT]],publish=[p,[EA]])))
    log('D',nm,res)
# E three sessions: rights hold the company row, company edit holds external_access, publish holds the type
res=[]
for _ in range(3):
    reset2();g,p,u=sess(A,A,A);g(CO%(T,ACME)+'NO KEY UPDATE');p(DEF);u(EA);u.send(UC);p.send(EA);g.send(RT);res.append(drain(dict(rights=[g,[]],publish=[p,[]],company=[u,[]])))
log('E no external_access, company row then rights',res)
res=[]
for _ in range(3):
    reset2();g,p,u=sess(A,A,A);g(DEFK);p.send(DEF);u(EA);u(UC);g.send(CO%(T,ACME)+'NO KEY UPDATE');time.sleep(.2);r=drain(dict(company=[u,[]])) if False else None
    u('COMMIT');res.append(drain(dict(rights=[g,[RT]],publish=[p,[EA]])))
log('E2 type row, then company row',res)
# F limit: two adds at once for a person with 9 of 10
for lock in(False,True):
    reset2();one("INSERT INTO external_customer_group(tenant_id,id,customer_id,name) SELECT %s,('00000000-0000-4000-9000-0000000000'||n)::uuid,%s,'g'||n FROM generate_series(10,20) n"%(T,ACME))
    one("INSERT INTO external_customer_group_member(tenant_id,group_id,principal_id,customer_id) SELECT tenant_id,id,%s,%s FROM external_customer_group WHERE name BETWEEN 'g10' AND 'g18'"%(BOB,ACME))
    ss=sess(A,A);L=CO%(T,ACME)+'NO KEY UPDATE';N="SELECT count(*) FROM external_customer_group_member WHERE tenant_id=%s AND principal_id=%s"%(T,BOB);seen=[]
    G=["'00000000-0000-4000-9000-000000000019'","'00000000-0000-4000-9000-000000000020'"]
    if lock:
        ss[0](L);ss[1].send(L);seen.append(ss[0](N)[0]);ss[0](addm(G[0]));ss[0]('COMMIT');ss[1].wait();seen.append(ss[1](N)[0])
        if int(seen[1])<10: ss[1](addm(G[1]))
        ss[1]('COMMIT')
    else:
        for s in ss: seen.append(s(N)[0])
        for s,x in zip(ss,G): s(addm(x));
        for s in ss: s('COMMIT')
    log('F limit 10, company lock',lock,': counts seen',seen,'| groups now',one(N)[0])
