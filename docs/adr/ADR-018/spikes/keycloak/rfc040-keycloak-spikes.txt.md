Archived verbatim: `rfc040-keycloak-spikes.txt`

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
 -v "$R/deploy/compose/keycloak/import:/opt/keycloak/data/import:ro" quay.io/keycloak/keycloak:26.8.1 start --import-realm >/dev/null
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
##### v124.py
from lib import *
import sys
P=lambda *a:print(*a,flush=True)
P('== V1'); t,o=tenant(['v1.example.com']); n,no=tenant(['v1n.example.com'])
for i in range(2): P('login',login(t,f'u{i}@v1.example.com')[0])
P('neighbour',login(n,'n@v1n.example.com')[0])
ids=[]
for i in range(118):
    r=adm('POST','/users',json={'username':f'bulk{i}-{t[:6]}','enabled':i%2==0}); uid=r.headers['Location'].rsplit('/',1)[-1]; ids.append(uid)
    r=adm('POST',f'/users/{uid}/federated-identity/idp-{t}',json={'userId':f'e{i}','userName':'x'}); assert r.status_code==204,r.text
P('default page',len(users(idpAlias='idp-'+t)))
a=users(idpAlias='idp-'+t,first=0,max=100); b=users(idpAlias='idp-'+t,first=100,max=100)
P('paged',len(a),len(b),'distinct',len({u['id'] for u in a+b}),'(expect 120)')
P('prefix idp-',len(users(idpAlias='idp-')),'wildcard',len(users(idpAlias='idp-%')),'neighbour',[u['username'] for u in users(idpAlias='idp-'+n)])
P('org members',[(m['username'],m.get('membershipType')) for m in onb('GET',f'/organizations/{o}/members').json()])
P('org members, count all', len(onb('GET',f'/organizations/{o}/members',params={'max':500}).json()))
P('== V4 (nava-onboarding)')
u=byemail('u0@v1.example.com')[0]['id']; op=byemail('operator@nava.test')[0]['id']
def c(m,p,**k):
    r=onb(m,p,**k); P(m,p.replace(t,'<t>').replace(o,'<org>').replace(u,'<u>'),r.status_code,r.text[:110] if r.status_code>=400 else ''); return r
Z=str(uuid.uuid4())
c('GET','/organizations',params={'search':'t-'+t,'exact':'true'}); c('GET',f'/organizations/{o}'); c('GET',f'/organizations/{o}/members'); c('GET',f'/identity-provider/instances/idp-{t}')
c('GET','/users',params={'idpAlias':'idp-'+t}); c('GET',f'/users/{u}'); c('GET',f'/users/{u}/groups'); c('GET',f'/users/{u}/federated-identity'); c('GET',f'/organizations/members/{u}/organizations'); c('GET',f'/users/{u}/credentials'); c('GET',f'/users/{u}/role-mappings'); c('GET','/group-by-path/t')
top=adm('GET','/group-by-path/t').json()['id']; r=adm('POST',f'/groups/{top}/children',json={'name':t}); g=r.json()['id']; adm('POST',f'/groups/{g}/children',json={'name':'admins'})
c('GET',f'/group-by-path/t/{t}'); P('disable idp',disable(t)); c('DELETE',f'/users/{u}'); c('DELETE',f'/users/{u}'); 
P('-- V2: delete org: who survives')
x,xl=login(t,'u0@v1.example.com'); P('login with IdP disabled',x)
u1=byemail('u1@v1.example.com')[0]['id']
adm('POST',f'/users/{u1}/federated-identity/idp-{n}',json={'userId':'zz','userName':'zz'})
adm('POST',f'/organizations/{no}/members',json=u1); 
r=adm('POST',f'/organizations/{o}/members',json=op); P('add operator@nava.test as unmanaged member',r.status_code)
P('members',[(m['username'],m.get('membershipType')) for m in onb('GET',f'/organizations/{o}/members').json()])
c('DELETE',f'/organizations/{o}')
P('u1 (managed here; also linked to and member of neighbour) survives:',bool(byemail('u1@v1.example.com')),'| operator (unmanaged) survives:',bool(byemail('operator@nava.test')),'| bulk linked non-members left:',len(users(idpAlias='idp-'+t,max=500)))
i=onb('GET',f'/identity-provider/instances/idp-{t}').json(); P('idp after org delete: enabled',i['enabled'],'links',i.get('organizationLinks'),i.get('organizationId'))
r,o2=mkorg(Z,['v1.example.com']); P('re-claim domain immediately',r.status_code,r.text); onb('DELETE','/organizations/'+str(o2))
c('DELETE',f'/identity-provider/instances/idp-{t}'); P('idpAlias query after idp delete',len(users(idpAlias='idp-'+t,max=500)),'user still has link:',adm('GET',f'/users/{ids[0]}/federated-identity').text)
c('DELETE',f'/groups/{g}'); P('subgroup gone',adm('GET',f'/group-by-path/t/{t}/admins').status_code)
P('-- 404 bodies'); c('GET',f'/organizations/{o}'); c('DELETE',f'/organizations/{o}'); c('DELETE',f'/identity-provider/instances/idp-{t}'); c('DELETE',f'/groups/{g}'); c('GET',f'/group-by-path/t/{t}')
ok=0
for k in range(50):
    r,oo=mkorg(str(uuid.uuid4()),['loop.example.com']); ok+=r.status_code==201; onb('DELETE','/organizations/'+oo)
P('claim/delete/reclaim loop ok',ok,'/50')
for q in ids: adm('DELETE','/users/'+q)
##### v3.py
from lib import *
P=lambda *a:print(*a,flush=True)
stops={'callback':lambda u:'/realms/nava/broker/' in u and '/endpoint' in u,'first-broker-login':lambda u:'/login-actions/first-broker-login' in u,'after-first':lambda u:'after-first-broker-login' in u}
def wipe(t,o):
    for u in users(idpAlias='idp-'+t,max=500): onb('DELETE','/users/'+u['id'])
    onb('DELETE','/organizations/'+o); onb('DELETE','/identity-provider/instances/idp-'+t)
acts={'disable':lambda t,o:disable(t),'disable+wipe':lambda t,o:(disable(t),wipe(t,o)),'orgdel only':lambda t,o:onb('DELETE','/organizations/'+o)}
for sn,st in stops.items():
  for an,act in acts.items():
    for k in range(2):
        d=f'v3{uuid.uuid4().hex[:6]}.example.com'; t,o=tenant([d]); e='p@'+d; mkup(e); l=L(); r=l.start(t,e,st)
        if r!='PAUSED': P(sn,an,'never paused',r,l.trace); break
        before=bool(byemail(e)); act(t,o); r=l.go(l.paused); us=byemail(e)
        P(f'{sn:20}{an:14} user before={before} result={r} | user after={bool(us)}',('links',adm('GET',f'/users/{us[0]["id"]}/federated-identity').text,'idpAlias finds',len(users(idpAlias='idp-'+t))) if us else '')
        wipe(t,o)
P('== live race: disable+D7 list+wipe against callback')
import random
left=0;codes=0;N=30;conf=0
for k in range(N):
    d=f'r{uuid.uuid4().hex[:6]}.example.com'; t,o=tenant([d]); e='p@'+d; mkup(e); l=L(); assert l.start(t,e,stops['callback'])=='PAUSED'
    out={}
    th=threading.Thread(target=lambda:out.update(r=l.go(l.paused)))
    th.start(); time.sleep(random.uniform(0,.25)); 
    disable(t); wipe(t,o); th.join()
    codes+=out['r']=='CODE'; us=byemail(e); left+=bool(us)
    if us: P('LEFT',out['r'],adm('GET',f'/users/{us[0]["id"]}/federated-identity').text,adm('GET',f'/organizations/members/{us[0]["id"]}/organizations').text); 
P(f'race N={N} orphan accounts={left} codes={codes}')
##### zombie.py
from lib import *
P=lambda *a:print(*a,flush=True)
P('== Z1 corrected org exists, late setup posts same domain'); d='z1.example.com'; c,co=tenant([d]); z=str(uuid.uuid4()); r,_=mkorg(z,[d]); P(r.status_code,r.text)
P('== Z2 late first, corrected second'); d='z2.example.com'; z,zo=tenant([d]); r,_=mkorg(str(uuid.uuid4()),[d]); P(r.status_code,r.text)
mkup('a@'+d); l=L(); P('sign-in by email only ->',l.start(None,'a@'+d)); import re as _r; 
P('== Z3 PUT update adds domain'); r=onb('PUT',f'/organizations/{zo}',json={'id':zo,'name':'t-'+z,'alias':'t-'+z,'enabled':True,'domains':[{'name':'z1.example.com','verified':False}]}); P(r.status_code,r.text)
P('== Z4 concurrent create, same domain')
onb.tok(); both=0; N=100; codes={}
for k in range(N):
    d=f'c{k}-{uuid.uuid4().hex[:4]}.example.com'; b=threading.Barrier(2); res=[None,None]; onb.tok()
    def w(i):
        b.wait(); res[i]=mkorg(str(uuid.uuid4()),[d])
    ts=[threading.Thread(target=w,args=(i,)) for i in(0,1)]; [x.start() for x in ts]; [x.join() for x in ts]
    key=tuple(sorted(x[0].status_code for x in res)); codes[key]=codes.get(key,0)+1
    if key==(201,201):
        both+=1
        if both==1: keep=(d,res); continue
    for x in res:
        if x[1]: onb('DELETE','/organizations/'+x[1])
P('outcomes',codes)
if both:
    d,res=keep; P('duplicate domain',d); r=onb('GET','/organizations',params={'search':d,'exact':'true'}); P('lookup',r.status_code,[(x['id'],x['domains']) for x in r.json()] if r.ok else r.text)
    r,_=mkorg(str(uuid.uuid4()),[d]); P('third claim',r.status_code,r.text)
    onb('DELETE','/organizations/'+res[0][1]); r,x=mkorg(str(uuid.uuid4()),[d]); P('after deleting one, claim',r.status_code,r.text)
    onb('DELETE','/organizations/'+res[1][1]); r,x=mkorg(str(uuid.uuid4()),[d]); P('after deleting both, claim',r.status_code,r.text)
P('== CI-6 shape: failed setup, admin signed in, cancel, corrected setup, same admin')
d='ci6.example.com'; t,o=tenant([d]); P('old sign-in',login(t,'adm@'+d)[0])
t2=str(uuid.uuid4())
if 1:
    # control: account kept
    onb('DELETE','/identity-provider/instances/idp-'+t); kept=byemail('adm@'+d); P('account after deleting only the IdP',bool(kept))
    for u in kept: pass
    adm('POST',f'/organizations/{o}/members/x') if 0 else None
    for m in onb('GET',f'/organizations/{o}/members').json(): P('member',m['username'],m.get('membershipType'))
    onb('DELETE','/organizations/'+o); P('account after deleting IdP then org',bool(byemail('adm@'+d)))
t2,o2=tenant([d]); P('corrected sign-in, old account kept',login(t2,'adm@'+d)[0])
for u in byemail('adm@'+d): onb('DELETE','/users/'+u['id'])
P('corrected sign-in, old account deleted',login(t2,'adm@'+d)[0])
##### race2.py
from lib import *
import random,collections
P=lambda *a:print(*a,flush=True)
ep=lambda u:'/realms/nava/broker/' in u and '/endpoint' in u
fb=lambda u:'/login-actions/first-broker-login' in u
def accts(t,o):
    s={u['id'] for u in users(idpAlias='idp-'+t,max=500)}
    r=onb('GET',f'/organizations/{o}/members',params={'max':500})
    return s|({m['id'] for m in r.json()} if r.ok else set())
def rfc(t,o,d):
    accts(t,o); disable(t)
    for u in accts(t,o): onb('DELETE','/users/'+u)
    onb('DELETE','/organizations/'+o); onb('DELETE','/identity-provider/instances/idp-'+t)
def relist(t,o,d):
    rfc(t,o,d)
    for u in accts(t,o): onb('DELETE','/users/'+u)   # the RFC's V3 fallback: list again after 2d
def sweep(t,o,d):
    disable(t)
    while (a:=accts(t,o)):
        for u in a: onb('DELETE','/users/'+u)
    onb('DELETE','/organizations/'+o); onb('DELETE','/identity-provider/instances/idp-'+t)
    time.sleep(1)
    for u in users(email='@'+d,max=500):
        if u['email'].endswith('@'+d) and not onb('GET',f'/users/{u["id"]}/federated-identity').json() and not onb('GET',f'/users/{u["id"]}/groups').json() and not onb('GET',f'/organizations/members/{u["id"]}/organizations').json(): onb('DELETE','/users/'+u['id'])
for name,f in(('RFC order',rfc),('RFC + list again after 2d',relist),('drain loop + domain sweep',sweep)):
    c=collections.Counter(); left=0; blocked=0
    for k in range(40):
        d=f'q{uuid.uuid4().hex[:6]}.example.com'; t,o=tenant([d]); e='p@'+d; mkup(e); l=L(); assert l.start(t,e,fb)=='PAUSED'
        out={}; th=threading.Thread(target=lambda:out.update(r=l.go(l.paused))); dl=random.uniform(0,.06)
        onb.tok()
        if k%2: th.start(); time.sleep(dl); f(t,o,d)
        else:
            x=threading.Thread(target=f,args=(t,o,d)); x.start(); time.sleep(dl); th.start(); x.join()
        th.join(); us=byemail(e); left+=bool(us); c[out['r'][:8]]+=1
        if us and blocked==0:
            t2,o2=tenant([d]); blocked=1; P('   leftover: links',adm('GET',f'/users/{us[0]["id"]}/federated-identity').text,'orgs',adm('GET',f'/organizations/members/{us[0]["id"]}/organizations').text,'| same person, corrected setup ->',l2(t2,e) if 0 else L().start(t2,e))
    P(f'{name}: N=40 orphan accounts={left} outcomes={dict(c)}')
P('== routing')
def emailfirst(e,show=True):
    l=L(); l.start(None,e); u=re.search(r'id="kc-form-login"[^>]*action="([^"]+)"',l.last.text) or re.search(r'action="([^"]+)"',l.last.text)
    seen=[]
    r=l.go(html.unescape(u[1]),lambda x:'/realms/standin-company' in x or '/login-actions/first-broker' in x,e,'POST',{'username':e})
    idp=[x[1] for x in l.trace if '/broker/' in x[1]]; return r,idp,(sorted(set(re.findall(r'broker/(idp-[0-9a-f-]{36})',l.last.text))) if r!='PAUSED' else '')
d=f'zz{uuid.uuid4().hex[:5]}.example.com'; t,o=tenant([d]); P('single org',t,emailfirst('a@'+d))
for at in range(300):
    d=f'dd{uuid.uuid4().hex[:6]}.example.com'; ids=[str(uuid.uuid4()) for _ in'ab']; b=threading.Barrier(2); res={}
    def w(i): b.wait(); res[i]=mkorg(i,[d])
    ts=[threading.Thread(target=w,args=(i,)) for i in ids]; [x.start() for x in ts]; [x.join() for x in ts]
    if all(res[i][1] for i in ids): break
    for i in ids:
        if res[i][1]: onb('DELETE','/organizations/'+res[i][1])
else: raise SystemExit('no dup')
P('duplicate after',at+1,'tries')
for i in ids: mkidp(i); P('link idp',onb('POST',f'/organizations/{res[i][1]}/identity-providers',json='idp-'+i).status_code)
P('orgs',ids); [P('email-first ->',emailfirst(f'b{k}@{d}')) for k in range(4)]
for i in ids: mkup(f'h{i[:4]}@{d}'); P('hint',i,L().start(i,f'h{i[:4]}@{d}'))
##### clean.py
from lib import *
for o in onb('GET','/organizations',params={'max':500}).json():
    if o['alias'].startswith('t-'): onb('DELETE','/organizations/'+o['id'])
for i in onb('GET','/identity-provider/instances').json():
    if len(i['alias'])==40: onb('DELETE','/identity-provider/instances/'+i['alias'])
for u in adm('GET','/users',params={'max':2000}).json():
    if u['username'].startswith('bulk') or 'example.com' in u['username']: adm('DELETE','/users/'+u['id'])
~~~~
