Archived verbatim: `rfc040-recheck-spikes.txt`

~~~~txt
##### up.sh
set -e
export MSYS_NO_PATHCONV=1
R="$(cd TicketingSystem && pwd -W)"
docker network create rfc040 >/dev/null
docker run -d --name rfc040-pg --network rfc040 -e POSTGRES_USER=keycloak -e POSTGRES_PASSWORD=spike -e POSTGRES_DB=keycloak postgres:16.10 >/dev/null
sleep 8
docker run -d --name rfc040-kc --network rfc040 -p 127.0.0.1:18081:8080 \
 -e KC_DB=postgres -e KC_DB_URL=jdbc:postgresql://rfc040-pg:5432/keycloak -e KC_DB_USERNAME=keycloak -e KC_DB_PASSWORD=spike \
 -e KC_CACHE=local -e KC_HTTP_ENABLED=true -e KC_HOSTNAME=http://localhost:18081 -e KC_BOOTSTRAP_ADMIN_USERNAME=admin -e KC_BOOTSTRAP_ADMIN_PASSWORD=spike \
 -v "$R/deploy/compose/keycloak/import:/opt/keycloak/data/import:ro" nava/keycloak:d984fe2dabd1 start --optimized --import-realm >/dev/null
for i in $(seq 60); do curl -sf http://localhost:18081/realms/standin-company >/dev/null && break; sleep 3; done
docker logs rfc040-kc 2>&1 | tail -5
##### fix.py
from lib import *
def A(m,p,**k): return requests.request(m,B+'/admin/realms'+p,headers={'Authorization':'Bearer '+adm.tok()},**k)
print(A('DELETE','/standin-company').status_code)
print(A('POST','',json={'realm':'standin-company','enabled':True,'sslRequired':'none','loginWithEmailAllowed':True}).status_code)
print(A('POST','/standin-company/clients',json={'clientId':'nava-broker','secret':'dev-only-broker-secret','publicClient':False,'standardFlowEnabled':True,'redirectUris':[B+'/realms/nava/broker/*']}).status_code)
##### lib.py
import socket
_g=socket.getaddrinfo
socket.getaddrinfo=lambda h,p,f=0,*a,**k:_g('127.0.0.1' if h=='localhost' else h,p,socket.AF_INET,*a,**k)
import requests,http.cookiejar,re,html,uuid,threading,time,json
from urllib.parse import urljoin,urlencode
B='http://localhost:18081'
class C:
    def __init__(s,realm,cid,secret=None,user=None,pw=None):
        s.d={'client_id':cid}; s.r=realm; s.t=0
        s.d.update({'grant_type':'password','username':user,'password':pw} if user else {'grant_type':'client_credentials','client_secret':secret})
    def tok(s):
        if time.time()-s.t>40:
            r=requests.post(f'{B}/realms/{s.r}/protocol/openid-connect/token',data=s.d); r.raise_for_status(); s.k=r.json()['access_token']; s.t=time.time()
        return s.k
    def __call__(s,m,p,realm='nava',**k):
        return requests.request(m,f'{B}/admin/realms/{realm}{p}',headers={'Authorization':'Bearer '+s.tok()},**k)
adm=C('master','admin-cli',user='admin',pw='spike')
onb=C('nava','nava-onboarding','dev-only-onboarding-secret')
def mkup(email):
    r=adm('POST','/users',realm='standin-company',json={'username':email,'email':email,'emailVerified':True,'enabled':True,'firstName':'A','lastName':'B','credentials':[{'type':'password','value':'pw','temporary':False}]})
    assert r.status_code in(201,409),r.text
def mkidp(t):
    return onb('POST','/identity-provider/instances',json={'alias':'idp-'+t,'displayName':'x','providerId':'oidc','enabled':True,'trustEmail':False,'storeToken':False,'linkOnly':False,'firstBrokerLoginFlowAlias':'nava-first-broker-login','config':{'clientId':'nava-broker','clientSecret':'dev-only-broker-secret','clientAuthMethod':'client_secret_post','authorizationUrl':B+'/realms/standin-company/protocol/openid-connect/auth','tokenUrl':'http://localhost:8080/realms/standin-company/protocol/openid-connect/token','useJwksUrl':'true','jwksUrl':'http://localhost:8080/realms/standin-company/protocol/openid-connect/certs','validateSignature':'true','defaultScope':'openid email profile','syncMode':'IMPORT'}})
def mkorg(t,doms):
    r=onb('POST','/organizations',json={'name':'t-'+t,'alias':'t-'+t,'enabled':True,'domains':[{'name':d,'verified':False} for d in doms]})
    return r,(r.headers.get('Location','').rsplit('/',1)[-1] if r.status_code==201 else None)
def tenant(doms):
    t=str(uuid.uuid4()); r,o=mkorg(t,doms); assert o,r.text
    r=mkidp(t); assert r.status_code==201,r.text
    r=onb('POST',f'/organizations/{o}/identity-providers',json='idp-'+t); assert r.status_code==204,r.text
    return t,o
def disable(t):
    i=onb('GET',f'/identity-provider/instances/idp-{t}').json(); i['enabled']=False
    r=onb('PUT',f'/identity-provider/instances/idp-{t}',json=i); return r.status_code
def users(**q): return onb('GET','/users',params=q).json()
def byemail(e): return users(email=e,exact='true')
class L:
    "browser login; stops when stop(url) is true, before requesting it"
    def __init__(s):
        s.s=requests.Session(); s.ck={}; s.trace=[]
    def go(s,url,stop=lambda u:False,email=None,method='GET',data=None):
        s.email=email or getattr(s,'email',None)
        while True:
            if url.startswith('http://localhost:5000'):
                return ('CODE' if 'code=' in url else 'REDIR-ERR '+url)
            if stop(url): s.paused=url; return 'PAUSED'
            s.s.cookies.clear(); rl='x' if '/realms/nava' in url else 'y'
            r=s.s.request(method,url,data=data,allow_redirects=False,headers={'Cookie':'; '.join(f'{k[1]}={v}' for k,v in s.ck.items() if k[0]==rl)}); method,data='GET',None
            for sc in r.raw.headers.getlist('Set-Cookie'):
                k,v=sc.split(';')[0].split('=',1)
                if 'Max-Age=0' in sc or not v: s.ck.pop((rl,k),None)
                else: s.ck[(rl,k)]=v
            s.trace.append((r.status_code,re.sub(r'\?.*','',url)))
            if r.status_code in(301,302,303): url=urljoin(url,r.headers['Location']); continue
            m=re.search(r'<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"',r.text) or re.search(r'action="([^"]+)"[^>]*id="kc-form-login"',r.text)
            if m and '/realms/standin-company' in url:
                url,method,data=html.unescape(m[1]),'POST',{'username':s.email,'password':'pw'}; continue
            s.last=r; err=re.search(r'kc-error-message">\s*<p[^>]*>([^<]*)',r.text) or re.search(r'instruction">([^<]*)',r.text) or re.search(r'input-error[^>]*>\s*([^<]+)',r.text)
            return f'PAGE {r.status_code} {re.sub(chr(63)+".*","",url) if 0 else url.split("?")[0][len(B):]} {err[1].strip() if err else (re.search("<title>([^<]*)",r.text,re.I) or [0,"?"])[1].strip()}'
    def start(s,t,email,stop=lambda u:False):
        import base64,hashlib
        q={'client_id':'nava-web','response_type':'code','redirect_uri':'http://localhost:5000/cb','scope':'openid','state':'x','code_challenge':base64.urlsafe_b64encode(hashlib.sha256(b'v'*50).digest()).decode().rstrip('='),'code_challenge_method':'S256'}
        if t:q['kc_idp_hint']='idp-'+t
        return s.go(f'{B}/realms/nava/protocol/openid-connect/auth?'+urlencode(q),stop,email)
def login(t,email): 
    mkup(email); l=L(); return l.start(t,email),l
##### clean.py
from lib import *
for o in onb('GET','/organizations',params={'max':500}).json():
    if o['alias'].startswith('t-'): onb('DELETE','/organizations/'+o['id'])
for i in onb('GET','/identity-provider/instances').json():
    if len(i['alias'])==40: onb('DELETE','/identity-provider/instances/'+i['alias'])
for u in adm('GET','/users',params={'max':2000}).json():
    if u['username'].startswith('bulk') or 'example.com' in u['username']: adm('DELETE','/users/'+u['id'])
##### b1.py
from lib import *
import random,collections
P=lambda *a:print(*a,flush=True)
fb=lambda u:'/login-actions/first-broker-login' in u
af=lambda u:'after-first-broker-login' in u
def facts(u,t,o):
    i=u['id']; g=lambda p:onb('GET',p).json()
    links=[x['identityProvider'] for x in g(f'/users/{i}/federated-identity')]
    cred=g(f'/users/{i}/credentials'); rm=g(f'/users/{i}/role-mappings'); grp=[x['path'] for x in g(f'/users/{i}/groups')]; org=[x['id'] for x in g(f'/organizations/members/{i}/organizations')]
    roles=[x['name'] for x in rm.get('realmMappings',[])]+[str(k) for k in rm.get('clientMappings',{})]
    return dict(links=links,cred=len(cred),roles=roles,grp=grp,org=org,svc=u.get('serviceAccountClientId'))
def rule(u,t,o,d,born):
    f=facts(u,t,o)
    ties=f['svc'] or f['cred'] or [r for r in f['roles'] if r!='default-roles-nava'] or [p for p in f['grp'] if not p.startswith('/t/'+t)] or [x for x in f['org'] if x!=o]
    p1=f['links'] and all(l=='idp-'+t for l in f['links'])
    full=onb('GET','/users/'+u['id']).json()
    p2=not f['links'] and (u.get('email') or '').rsplit('@',1)[-1]==d and full['createdTimestamp']>born
    return bool((p1 or p2) and not ties),f
def accts(t,o):
    s={u['id']:u for u in users(idpAlias='idp-'+t,max=500)}
    r=onb('GET',f'/organizations/{o}/members',params={'max':500})
    if r.ok: s.update({m['id']:m for m in r.json()})
    return list(s.values())
def rev1(t,o,d,born):
    disable(t); conf=0
    for u in accts(t,o): conf+= not rule(u,t,o,d,born)[0]
    if conf: return 'CONFLICT'
    for _ in range(20):
        a=accts(t,o)
        if not a: break
        for u in a:
            ok,f=rule(u,t,o,d,born)
            if not ok: 
                if onb('GET','/users/'+u['id']).status_code==404: continue
                return 'CONFLICT '+str(f)
            onb('DELETE','/users/'+u['id'])
    onb('DELETE','/organizations/'+o); onb('DELETE','/identity-provider/instances/idp-'+t)
    time.sleep(1); n=0
    for u in users(email='@'+d,max=500):
        ok,f=rule(u,t,None,d,born)
        if ok: onb('DELETE','/users/'+u['id']); n+=1
    return f'ok sweep={n}'
P('== account facts after a normal sign-in'); d='f1.example.com'; t,o=tenant([d]); login(t,'a@'+d); P(facts(byemail('a@'+d)[0],t,o))
P('== deterministic half-done sign-in: account made, link not; org and IdP removed under it')
for k in range(5):
    d=f'h{uuid.uuid4().hex[:6]}.example.com'; born=int(time.time()*1000)-5000; t,o=tenant([d]); e='p@'+d; mkup(e); l=L(); assert l.start(t,e,af)=='PAUSED'
    onb('DELETE','/organizations/'+o); onb('DELETE','/identity-provider/instances/idp-'+t); u=byemail(e)[0]
    f=facts(u,t,None); r=l.go(l.paused); 
    out=rev1(t,o,d,born); t2,o2=tenant([d]); P(f,'|',r[:60],'|',out,'| corrected sign-in',L().start(t2,e)[:20])
P('== control: domain search leaves others alone')
d='ctl.example.com'; old=int(time.time()*1000)+9e8; t,o=tenant([d]); 
for nm,js in (('password',{'credentials':[{'type':'password','value':'x','temporary':False}]}),('subdomain',{})):
    em=f'{nm}@'+('sub.' if nm=='subdomain' else '')+d; adm('POST','/users',json={'username':em,'email':em,'enabled':True,**js})
P('rev1',rev1(t,o,d,0),'left:',[u['email'] for u in users(email=d,max=100)])
P('== race'); N=120; left=0; c=collections.Counter(); sw=0
for k in range(N):
    d=f'q{uuid.uuid4().hex[:6]}.example.com'; born=int(time.time()*1000)-5000; t,o=tenant([d]); e='p@'+d; mkup(e); l=L(); assert l.start(t,e,fb)=='PAUSED'
    out={}; th=threading.Thread(target=lambda:out.update(r=l.go(l.paused))); x=threading.Thread(target=lambda:out.update(c=rev1(t,o,d,born))); dl=random.uniform(0,.06); onb.tok()
    a,b=(th,x) if k%2 else (x,th); a.start(); time.sleep(dl); b.start(); th.join(); x.join()
    left+=bool(byemail(e)); c[out['c'][:60]]+=1
P(f'N={N} left={left} cancels={dict(c)}')
##### s2.py
from lib import *
import sys,json,collections
P=lambda *a:print(*a,flush=True)
def mkdup(d):
    ids=[str(uuid.uuid4()) for _ in'ab']; b=threading.Barrier(2); res={}; onb.tok()
    def w(i): b.wait(); res[i]=mkorg(i,[d])
    ts=[threading.Thread(target=w,args=(i,)) for i in ids]; [x.start() for x in ts]; [x.join() for x in ts]
    if all(res[i][1] for i in ids): return {i:res[i][1] for i in ids}
    for i in ids:
        if res[i][1]: onb('DELETE','/organizations/'+res[i][1])
def pick(e):
    l=L(); l.start(None,e); u=re.search(r'action="([^"]+)"',l.last.text)
    l.go(html.unescape(u[1]),lambda x:'/realms/standin-company' in x,e,'POST',{'username':e})
    return sorted(set(re.findall(r'broker/idp-([0-9a-f-]{36})',l.last.text)))
def S(d,**q):
    r=onb('GET','/organizations',params=q); return [x['alias'][2:] for x in r.json() if x['alias'].startswith('t-')] if r.ok else r.status_code
def full(): # list everything, page by page, filter by domain
    pass
def observe(x):
    d,o=x['d'],x['o']; n=lambda a:sorted(x['n'].get(i,'OTHER:'+i) for i in a) if isinstance(a,list) else a
    al=[];f=0
    while True:
        r=onb('GET','/organizations',params={'first':f,'max':100,'briefRepresentation':'false'}).json(); al+=r; f+=100
        if len(r)<100: break
    return {'exact':n(S(d,search=d,exact='true')),'substr':n(S(d,search=d)),'list+filter':n([a['alias'][2:] for a in al if any(q['name']==d for q in a.get('domains',[]))]),'own by id':[x['n'][i] for i in o if any(q['name']==d for q in onb('GET','/organizations/'+o[i]).json().get('domains',[]))],'signin':n(pick('a@'+d))}
if sys.argv[1]=='make':
    out=[];tries=0
    t0=time.time()
    while len(out)<12 and time.time()-t0<240:
        tries+=1; d=f's2{uuid.uuid4().hex[:6]}.example.com'; o=mkdup(d)
        if o:
            for i in o:
                assert mkidp(i).status_code==201; assert onb('POST',f'/organizations/{o[i]}/identity-providers',json='idp-'+i).status_code==204
            out.append({'d':d,'o':o,'n':dict(zip(o,'AB'))})
    P('dups',len(out),'of',tries); json.dump(out,open('dups.json','w'))
for k,x in enumerate(json.load(open('dups.json'))): P(k,x['d'],observe(x))
##### s2b.py
from lib import *
import json,subprocess,collections
P=lambda *a:print(*a,flush=True)
def sql(q): return subprocess.run(['docker','exec','rfc040-pg','psql','-U','keycloak','-Atc',q],capture_output=True,text=True).stdout.split()
D=json.load(open('dups.json')); rn=sql("select id from realm where name='nava'")[0]
P('realm',rn,'| rows per domain, orgs alive:',[(len(sql(f"select org_id from org_domain where name='{x['d']}'")),len(sql("select id from org where id in ('"+"','".join(x['o'].values())+"')"))) for x in D])
P('rows with a duplicate name:',sql('select count(*) from (select name from org_domain group by realm_id,name having count(*)>1) q'))
P('== recovery as the RFC says it: late org removed, corrected setup resumed')
for x in D[:6]:
    d=x['d']; own=[i for i in x['o'] if any(q['name']==d for q in onb('GET','/organizations/'+x['o'][i]).json().get('domains',[]))][0]; lose=[i for i in x['o'] if i!=own][0]; o=x['o'][lose]
    before=L(); mkup('m1@'+d); r=before.start(lose,'m1@'+d); m=onb('GET','/organizations/members/'+byemail('m1@'+d)[0]['id']+'/organizations').json()
    w=login(own,'w@'+d)[0]; wm=[z['alias'][2:]==own for z in onb('GET','/organizations/members/'+byemail('w@'+d)[0]['id']+'/organizations').json()]
    onb('DELETE','/organizations/'+x['o'][own]); onb('DELETE','/identity-provider/instances/idp-'+own)
    alias=onb('GET','/organizations',params={'search':'t-'+lose,'exact':'true'}).json(); s=onb('GET','/organizations',params={'search':d,'exact':'true'}).json()
    links=onb('GET','/identity-provider/instances/idp-'+lose).json().get('organizationLinks')
    rep=onb('GET','/organizations/'+o).json(); rep['domains']=[{'name':d,'verified':False}]; pu=onb('PUT','/organizations/'+o,json=rep)
    s2=[z['alias'][2:]==lose for z in onb('GET','/organizations',params={'search':d,'exact':'true'}).json()]
    r2=login(lose,'m2@'+d)[0]; m2=onb('GET','/organizations/members/'+byemail('m2@'+d)[0]['id']+'/organizations').json()
    P(f'loser sign-in={r} orgs={len(m)} | winner sign-in={w} in own org={wm} | after removing winner: FindTenantOrg finds loser={len(alias)} links={len(links or [])}, domain search={len(s)} | PUT domain {pu.status_code} search-own={s2} new sign-in={r2} orgs={len(m2)}')
P('== who wins: first or last to get its 201? could the owner change after a 201?')
onb.tok(); c=collections.Counter(); t0=time.time(); n=0
while time.time()-t0<150:
    n+=1; d=f'w{uuid.uuid4().hex[:6]}.example.com'; b=threading.Barrier(2); done=[]; onb.tok(); seen={}
    def w(i):
        b.wait(); s0=time.time(); r,o=mkorg(i,[d])
        if o:
            t1=time.time()-s0; has=any(q['name']==d for q in onb('GET','/organizations/'+o).json().get('domains',[])); done.append((time.time(),o,has,t1))
    ts=[threading.Thread(target=w,args=(str(uuid.uuid4()),)) for _ in'ab']; [x.start() for x in ts]; [x.join() for x in ts]
    if len(done)==2:
        fin=[any(q['name']==d for q in onb('GET','/organizations/'+z[1]).json().get('domains',[])) for z in done]
        c[('first201 owns',fin[0],'second owns',fin[1],'read right after own 201',done[0][2],done[1][2])]+=1
    for z in done: onb('DELETE','/organizations/'+z[1])
P('pairs',n,dict(c))
P(subprocess.run('docker logs rfc040-pg 2>&1 | grep -c uk_org_domain_realm_name',shell=True,capture_output=True,text=True).stdout)
~~~~
