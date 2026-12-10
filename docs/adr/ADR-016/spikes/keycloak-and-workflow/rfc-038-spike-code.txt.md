Archived verbatim: `rfc-038-spike-code.txt`

~~~~txt
##### kc/prep.py
import json
src=json.load(open('../src/deploy/compose/keycloak/import/realm-nava.json',encoding='utf8'))
s=json.dumps(src).replace('localhost:18081','localhost:18999'); r=json.loads(s)
B='00000000-0000-4000-8000-0000000000f2'; B2='00000000-0000-4000-8000-0000000000f3'
def flow(id,alias,execs): return dict(id=id,alias=alias,providerId='basic-flow',topLevel=True,builtIn=False,authenticationExecutions=execs)
ex=lambda a,p:dict(authenticator=a,authenticatorFlow=False,requirement='REQUIRED',priority=p,userSetupAllowed=False)
rolechk=lambda p:dict(flowAlias='nava-operator-direct-grant-role-check',authenticatorFlow=True,requirement='CONDITIONAL',priority=p,userSetupAllowed=False)
# B  = RFC D12 order: password, OTP, role check.   B2 = proposed order: password, role check, OTP
r['authenticationFlows']+= [flow(B,'nava-operator-browser',[ex('auth-username-password-form',10),ex('auth-otp-form',20),rolechk(30)]),
 flow(B2,'nava-operator-browser-fixed',[ex('auth-username-password-form',10),rolechk(20),ex('auth-otp-form',30)])]
for cid,b in (('nava-operator-web',B),('nava-operator-web2',B2)):
  r['clients'].append(dict(clientId=cid,enabled=True,publicClient=True,standardFlowEnabled=True,directAccessGrantsEnabled=False,fullScopeAllowed=False,
   redirectUris=['http://localhost:18998/cb'],webOrigins=['http://localhost:18998'],attributes={'pkce.code.challenge.method':'S256'},
   authenticationFlowBindingOverrides={'browser':b},defaultClientScopes=['basic','roles','nava-operator-audience'],optionalClientScopes=[]))
  r['scopeMappings'].append(dict(client=cid,roles=['nava-operator']))
def otp(sec): return dict(type='otp',secretData=json.dumps({'value':sec}),credentialData=json.dumps(dict(subType='totp',digits=6,counter=0,period=30,algorithm='HmacSHA1')))
def user(n,sec=None,role=True):
  c=[dict(type='password',value='pw-'+n,temporary=False)]
  if sec:c.append(otp(sec))
  return dict(username=n+'@nava.test',email=n+'@nava.test',emailVerified=True,firstName=n,lastName='x',enabled=True,credentials=c,realmRoles=['nava-operator'] if role else [])
r['users']+=[user('op1','SPIKESECRETOP1SPIKESE'),user('op2'),user('op3','SPIKESECRETOP3SPIKESE'),user('otpnoop','SPIKESECRETNOOPSPIKES',False)]
json.dump(r,open('import/realm-nava.json','w'))
import shutil; 
t=open('../src/deploy/compose/keycloak/test-realms/realm-idp-tenant-a.json').read(); open('import/realm-idp-tenant-a.json','w').write(t)

##### kc/drive.py
import requests,re,html,base64,hashlib,hmac,struct,time,json,secrets,sys
from urllib.parse import urlparse,parse_qs,urlencode,urljoin
KC='http://localhost:18999';R=KC+'/realms/nava';CB='http://localhost:18998/cb'
def totp(s,off=0):
  c=int(time.time()//30)+off;d=hmac.new(s.encode(),struct.pack('>Q',c),'sha1').digest();o=d[-1]&15
  return '%06d'%((struct.unpack('>I',d[o:o+4])[0]&0x7fffffff)%10**6)
def fresh(): # wait for a new 30 s window
  time.sleep(30.5-time.time()%30)
class S:
  def __init__(self): self.jar={}
  def req(self,m,u,**kw):
    path=urlparse(u).path
    ck='; '.join(f'{n}={v}' for (p,n),v in self.jar.items() if path.startswith(p))
    with requests.Session() as h:
      h.trust_env=False
      r=h.request(m,u,headers={'Cookie':ck} if ck else {},allow_redirects=False,**kw)
    for line in r.raw.headers.getlist('Set-Cookie'):
      parts=[x.strip() for x in line.split(';')];n,_,v=parts[0].partition('=');at={p.partition('=')[0].lower():p.partition('=')[2] for p in parts[1:]}
      k=(at.get('path','/').rstrip('/') or '/',n)
      if at.get('max-age')=='0' or v.strip('"')=='': self.jar.pop(k,None)
      else: self.jar[k]=v
    return r
  def get(self,u,allow_redirects=False,**kw): return self.req('GET',u,**kw)
  def post(self,u,allow_redirects=False,**kw): return self.req('POST',u,**kw)
class Out(Exception):pass
def go(s,r):
  # follow redirects until HTML or our callback
  while r.status_code in(301,302,303,307):
    u=urljoin(r.url,r.headers['Location'])
    if u.startswith(CB) or u.startswith('http://localhost:18998'): return ('CB',{k:v[0] for k,v in parse_qs(urlparse(u).query).items()},u)
    r=s.get(u,allow_redirects=False)
  return ('HTML',r.status_code,r)
def start(s,client,pkce=True,scope='openid',**kw):
  v=secrets.token_urlsafe(48);q=dict(client_id=client,redirect_uri=CB,response_type='code',scope=scope,state='s',**kw)
  if pkce:q.update(code_challenge=base64.urlsafe_b64encode(hashlib.sha256(v.encode()).digest()).rstrip(b'=').decode(),code_challenge_method='S256')
  return v,go(s,s.get(R+'/protocol/openid-connect/auth?'+urlencode(q),allow_redirects=False))
def form(r):
  m=re.search(r'<form[^>]*action="([^"]+)"',r.text)
  fields=sorted(set(re.findall(r'<input[^>]*name="([^"]+)"',r.text)))
  hid=dict((m2[0],m2[1]) for m2 in re.findall(r'<input type="hidden"[^>]*name="([^"]+)"[^>]*value="([^"]*)"',r.text))
  return html.unescape(m.group(1)) if m else None,fields,hid
def msg(r):
  t=re.sub(r'<(script|style).*?</\1>','',r.text,flags=re.S);t=html.unescape(re.sub(r'<[^>]+>',' ',t));return re.sub(r'\s+',' ',t).strip()[:230]
def desc(res):
  if res[0]=='CB':return 'CALLBACK '+json.dumps({k:(v[:8]+'..' if k in('code','session_state') else v) for k,v in res[1].items()if k!='iss'})
  return f'HTTP {res[1]} fields={form(res[2])[1]} "{msg(res[2])}"'
def post(s,res,**d):
  a,f,h=form(res[2]);b=dict(h);b.update(d);return go(s,s.post(a,data=b,allow_redirects=False))
def token(v,code,client):
  r=requests.post(R+'/protocol/openid-connect/token',data=dict(grant_type='authorization_code',code=code,redirect_uri=CB,client_id=client,code_verifier=v));return r.status_code,r.json()
def claims(t):
  p=t.split('.')[1];return json.loads(base64.urlsafe_b64decode(p+'='*(-len(p)%4)))
def c(t):
  x=claims(t['access_token']);return {k:x.get(k) for k in('azp','aud','realm_access','acr','organization','idp','sub')}
def admin(m,p,**kw):
  t=requests.post(KC+'/realms/master/protocol/openid-connect/token',data=dict(grant_type='password',client_id='admin-cli',username='admin',password='spike')).json()['access_token']
  return requests.request(m,KC+'/admin/realms/nava'+p,headers={'Authorization':'Bearer '+t},**kw)
def uid(n):return admin('GET','/users?exact=true&username='+n).json()[0]['id']
def ra(n):return admin('GET','/users/'+uid(n)).json().get('requiredActions')
def pwgrant(client,u,p):
  r=requests.post(R+'/protocol/openid-connect/token',data=dict(grant_type='password',client_id=client,username=u,password=p,scope='openid'));j=r.json()
  return (r.status_code,c(j)) if r.ok else (r.status_code,j)
P=lambda *a:print(*a,flush=True)
WEB='nava-operator-web';S1='SPIKESECRETOP1SPIKESE';S3='SPIKESECRETOP3SPIKESE';SN='SPIKESECRETNOOPSPIKES'
def t(name):P('\n##',name)
def main():
  rr=admin('GET','').json();t('realm');P({k:rr.get(k) for k in('organizationsEnabled','bruteForceProtected','resetPasswordAllowed','otpPolicyCodeReusable','browserFlow')})
  t('A1 password + OTP');s1=S();v,r=start(s1,WEB);P(' step1',desc(r));r=post(s1,r,username='op1@nava.test',password='pw-op1');P(' step2',desc(r))
  code=totp(S1);r=post(s1,r,otp=code);P(' step3',desc(r));st,tk=token(v,r[1]['code'],WEB);P(' token',st,c(tk))
  t('A9a same browser, sign in again within the same 30 s, same code');v,r=start(s1,WEB);P(' auth',desc(r))
  r=post(s1,r,username='op1@nava.test',password='pw-op1');P(' pw',desc(r));r=post(s1,r,otp=code);P(' same otp',desc(r))
  t('A9b prompt=none on live operator session');v,r2=start(s1,WEB,prompt='none');P(' ',desc(r2))
  t('A9c refresh');x=requests.post(R+'/protocol/openid-connect/token',data=dict(grant_type='refresh_token',client_id=WEB,refresh_token=tk['refresh_token']));P(' ',x.status_code)
  t('A10 nava-web prompt=none after operator sign-in');v,r=start(s1,'nava-web',prompt='none');P(' ',desc(r))
  t('A2 wrong OTP');s=S();v,r=start(s,WEB);r=post(s,r,username='op3@nava.test',password='pw-op3');r=post(s,r,otp='000000');P(' ',desc(r))
  t('A12 30 wrong OTPs then right');
  n=0
  for i in range(30):
    r=post(s,r,otp='%06d'%i)
    if r[0]!='HTML' or 'otp' not in form(r[2])[1]:P('  stopped at',i,desc(r));break
    n+=1
  P(' wrong accepted-for-retry:',n);r=post(s,r,otp=totp(S3));P(' right',desc(r))
  t('A3 no PKCE');v,r=start(S(),WEB,pkce=False);P(' ',desc(r))
  t('A3b password grant on nava-operator-web');P(' ',pwgrant(WEB,'op1@nava.test','pw-op1'))
  t('A11 nava-operator-cli password grant, user with OTP enrolled');P(' ',pwgrant('nava-operator-cli','op1@nava.test','pw-op1'))
  t('A7 operator with NO OTP: password only');s=S();v,r=start(s,WEB);r=post(s,r,username='op2@nava.test',password='pw-op2');P(' after pw',desc(r));P(' requiredActions',ra('op2@nava.test'))
  t('A13 non-operator WITH otp');s=S();v,r=start(s,WEB);r=post(s,r,username='otpnoop@nava.test',password='pw-otpnoop');r=post(s,r,otp=totp(SN));P(' ',desc(r))
  t('A6 tenant user alice, no OTP, tries the operator page');P(' before: nava-test grant',pwgrant('nava-test','alice@tenant-a.test','dev-only-alice')[0]);s=S();v,r=start(s,WEB);r=post(s,r,username='alice@tenant-a.test',password='dev-only-alice');P(' after pw',desc(r));P(' requiredActions',ra('alice@tenant-a.test'));P(' after: nava-test grant',pwgrant('nava-test','alice@tenant-a.test','dev-only-alice'))
  t('A4/A5 live nava-web session as admin@tenant-a, then the operator signs in, same browser');s=S();v,r=start(s,'nava-web');P(' web1',desc(r));
  r=post(s,r,username='admin@tenant-a.test');P(' web2',desc(r))
  if r[0]=='HTML':r=post(s,r,username='admin@tenant-a.test',password='dev-only-admin-a');P(' web3',desc(r))
  v,r=start(s,WEB,prompt='none');P(' operator prompt=none',desc(r))
  v,r=start(s,WEB);P(' operator page',desc(r));r=post(s,r,username='op1@nava.test',password='pw-op1');P(' pw',desc(r));
  if r[0]=='HTML' and 'otp' in form(r[2])[1]:
    fresh();r=post(s,r,otp=totp(S1));P(' otp',desc(r))
    if r[0]=='CB' and 'code' in r[1]:P(' token',token(v,r[1]['code'],WEB)[0])
  t('A4b live nava-web session as OPERATOR op3 (same user) -> operator-web');s=S();v,r=start(s,'nava-web');
  r=post(s,r,username='op3@nava.test');
  if r[0]=='HTML':r=post(s,r,username='op3@nava.test',password='pw-op3')
  P(' ',desc(r))
  if r[0]=='HTML' and 'otp' in form(r[2])[1]: fresh();r=post(s,r,otp=totp(S3));P(' ',desc(r))
  v,r=start(s,WEB);P(' operator page',desc(r))
if __name__=='__main__':main()

##### kc/drive2.py
import requests,re,html,base64,hashlib,hmac,struct,time,json,secrets,sys
from urllib.parse import urlparse,parse_qs,urlencode,urljoin
KC='http://localhost:18999';R=KC+'/realms/nava';CB='http://localhost:18998/cb'
def totp(s,off=0):
  c=int(time.time()//30)+off;d=hmac.new(s.encode(),struct.pack('>Q',c),'sha1').digest();o=d[-1]&15
  return '%06d'%((struct.unpack('>I',d[o:o+4])[0]&0x7fffffff)%10**6)
def fresh(): # wait for a new 30 s window
  time.sleep(30.5-time.time()%30)
class S:
  def __init__(self): self.jar={}
  def req(self,m,u,**kw):
    path=urlparse(u).path
    ck='; '.join(f'{n}={v}' for (p,n),v in self.jar.items() if path.startswith(p))
    with requests.Session() as h:
      h.trust_env=False
      r=h.request(m,u,headers={'Cookie':ck} if ck else {},allow_redirects=False,**kw)
    for line in r.raw.headers.getlist('Set-Cookie'):
      parts=[x.strip() for x in line.split(';')];n,_,v=parts[0].partition('=');at={p.partition('=')[0].lower():p.partition('=')[2] for p in parts[1:]}
      k=(at.get('path','/').rstrip('/') or '/',n)
      if at.get('max-age')=='0' or v.strip('"')=='': self.jar.pop(k,None)
      else: self.jar[k]=v
    return r
  def get(self,u,allow_redirects=False,**kw): return self.req('GET',u,**kw)
  def post(self,u,allow_redirects=False,**kw): return self.req('POST',u,**kw)
class Out(Exception):pass
def go(s,r):
  # follow redirects until HTML or our callback
  while r.status_code in(301,302,303,307):
    u=urljoin(r.url,r.headers['Location'])
    if u.startswith(CB) or u.startswith('http://localhost:18998'): return ('CB',{k:v[0] for k,v in parse_qs(urlparse(u).query).items()},u)
    r=s.get(u,allow_redirects=False)
  return ('HTML',r.status_code,r)
def start(s,client,pkce=True,scope='openid',**kw):
  v=secrets.token_urlsafe(48);q=dict(client_id=client,redirect_uri=CB,response_type='code',scope=scope,state='s',**kw)
  if pkce:q.update(code_challenge=base64.urlsafe_b64encode(hashlib.sha256(v.encode()).digest()).rstrip(b'=').decode(),code_challenge_method='S256')
  return v,go(s,s.get(R+'/protocol/openid-connect/auth?'+urlencode(q),allow_redirects=False))
def form(r):
  m=re.search(r'<form[^>]*action="([^"]+)"',r.text)
  fields=sorted(set(re.findall(r'<input[^>]*name="([^"]+)"',r.text)))
  hid=dict((m2[0],m2[1]) for m2 in re.findall(r'<input type="hidden"[^>]*name="([^"]+)"[^>]*value="([^"]*)"',r.text))
  return html.unescape(m.group(1)) if m else None,fields,hid
def msg(r):
  t=re.sub(r'<(script|style).*?</\1>','',r.text,flags=re.S);t=html.unescape(re.sub(r'<[^>]+>',' ',t));return re.sub(r'\s+',' ',t).strip()[:230]
def desc(res):
  if res[0]=='CB':return 'CALLBACK '+json.dumps({k:(v[:8]+'..' if k in('code','session_state') else v) for k,v in res[1].items()if k!='iss'})
  return f'HTTP {res[1]} fields={form(res[2])[1]} "{msg(res[2])}"'
def post(s,res,**d):
  a,f,h=form(res[2]);b=dict(h);b.update(d);return go(s,s.post(a,data=b,allow_redirects=False))
def token(v,code,client):
  r=requests.post(R+'/protocol/openid-connect/token',data=dict(grant_type='authorization_code',code=code,redirect_uri=CB,client_id=client,code_verifier=v));return r.status_code,r.json()
def claims(t):
  p=t.split('.')[1];return json.loads(base64.urlsafe_b64decode(p+'='*(-len(p)%4)))
def c(t):
  x=claims(t['access_token']);return {k:x.get(k) for k in('azp','aud','realm_access','acr','organization','idp','sub')}
def admin(m,p,**kw):
  t=requests.post(KC+'/realms/master/protocol/openid-connect/token',data=dict(grant_type='password',client_id='admin-cli',username='admin',password='spike')).json()['access_token']
  return requests.request(m,KC+'/admin/realms/nava'+p,headers={'Authorization':'Bearer '+t},**kw)
def uid(n):return admin('GET','/users?exact=true&username='+n).json()[0]['id']
def ra(n):return admin('GET','/users/'+uid(n)).json().get('requiredActions')
def pwgrant(client,u,p):
  r=requests.post(R+'/protocol/openid-connect/token',data=dict(grant_type='password',client_id=client,username=u,password=p,scope='openid'));j=r.json()
  return (r.status_code,c(j)) if r.ok else (r.status_code,j)
P=lambda *a:print(*a,flush=True)
WEB='nava-operator-web';S1='SPIKESECRETOP1SPIKESE';S3='SPIKESECRETOP3SPIKESE';SN='SPIKESECRETNOOPSPIKES'
def t(name):P('\n##',name)
def main():
  rr=admin('GET','').json();t('realm');P({k:rr.get(k) for k in('organizationsEnabled','bruteForceProtected','resetPasswordAllowed','otpPolicyCodeReusable','browserFlow')})
  t('A7 operator with NO OTP: password only');s=S();v,r=start(s,WEB);r=post(s,r,username='op2@nava.test',password='pw-op2');P(' after pw',desc(r));P(' requiredActions',ra('op2@nava.test'))
  t('A13 non-operator WITH otp');s=S();v,r=start(s,WEB);r=post(s,r,username='otpnoop@nava.test',password='pw-otpnoop');r=post(s,r,otp=totp(SN));P(' ',desc(r))
  t('A6 tenant user alice, no OTP, tries the operator page');P(' before: nava-test grant',pwgrant('nava-test','alice@tenant-a.test','dev-only-alice')[0]);s=S();v,r=start(s,WEB);r=post(s,r,username='alice@tenant-a.test',password='dev-only-alice');P(' after pw',desc(r));P(' requiredActions',ra('alice@tenant-a.test'));P(' after: nava-test grant',pwgrant('nava-test','alice@tenant-a.test','dev-only-alice'))
  t('A4/A5 live nava-web session as admin@tenant-a, then the operator signs in, same browser');s=S();v,r=start(s,'nava-web');P(' web1',desc(r));
  r=post(s,r,username='admin@tenant-a.test');P(' web2',desc(r))
  if r[0]=='HTML':r=post(s,r,username='admin@tenant-a.test',password='dev-only-admin-a');P(' web3',desc(r))
  v,r=start(s,WEB,prompt='none');P(' operator prompt=none',desc(r))
  v,r=start(s,WEB);P(' operator page',desc(r));r=post(s,r,username='op1@nava.test',password='pw-op1');P(' pw',desc(r));
  if r[0]=='HTML' and 'otp' in form(r[2])[1]:
    fresh();r=post(s,r,otp=totp(S1));P(' otp',desc(r))
    if r[0]=='CB' and 'code' in r[1]:P(' token',token(v,r[1]['code'],WEB)[0])
  t('A4b live nava-web session as OPERATOR op3 (same user) -> operator-web');s=S();v,r=start(s,'nava-web');
  r=post(s,r,username='op3@nava.test');
  if r[0]=='HTML':r=post(s,r,username='op3@nava.test',password='pw-op3')
  P(' ',desc(r))
  if r[0]=='HTML' and 'otp' in form(r[2])[1]: fresh();r=post(s,r,otp=totp(S3));P(' ',desc(r))
  v,r=start(s,WEB);P(' operator page',desc(r))
main()

##### kc/drive3.py
exec(open('drive.py').read().split(chr(10)+'def main():')[0])
def msg(r):
  m=re.search(r'id="kc-error-message"[^>]*>(.*?)</div>',r.text,re.S) or re.search(r'class="[^"]*(?:kc-feedback-text|helper-text__item-text|alert__title)[^"]*"[^>]*>(.*?)</span>',r.text,re.S)
  ti=re.search(r'id="kc-page-title"[^>]*>(.*?)</h1>',r.text,re.S)
  f=lambda x:re.sub(r'\s+',' ',html.unescape(re.sub(r'<[^>]+>',' ',x.group(1)))).strip() if x else ''
  return 'TITLE:'+f(ti)+' MSG:'+f(m)[:200]
def brokerlink(r,alias):
  for h in re.findall(r'href="([^"]+)"',r.text):
    if '/broker/'+alias+'/' in h:return urljoin(KC,html.unescape(h))
import threading
def main():
  admin('GET','')
  t('B0 idp token url fix');idp=admin('GET','/identity-provider/instances/idp-tenant-a').json();P({k:idp['config'].get(k) for k in('authorizationUrl','tokenUrl','issuer')},idp.get('hideOnLogin'),idp.get('organizationId'))
  t('B1 BROKER: customer IdP user signs in from the operator login page (nava-operator-web), no OTP, no role');s=S();v,r=start(s,WEB);l=brokerlink(r[2],'idp-tenant-a');P(' link on operator page:',(l or '')[:90])
  r=go(s,s.get(l));P(' idp page',desc(r));r=post(s,r,username='carol@tenant-a.test',password='dev-only-carol');P(' after idp login',desc(r))
  if r[0]=='CB' and 'code' in r[1]:
    st,tk=token(v,r[1]['code'],WEB);P(' TOKEN',st,c(tk))
  t('B2 same, hideOnLogin=true (button removed) -> URL built by hand');idp['hideOnLogin']=True;P(' put',admin('PUT','/identity-provider/instances/idp-tenant-a',json=idp).status_code)
  s=S();v,r=start(s,WEB);P(' link on page:',brokerlink(r[2],'idp-tenant-a'));
  l2=l.split('/broker/')[0]+'/broker/idp-tenant-a/login?'; a,_,_=form(r[2]);q=parse_qs(urlparse(a).query);P('  form params',list(q))
  u=R+'/broker/idp-tenant-a/login?'+urlencode({k:q[k][0] for k in q if k in('client_id','tab_id','client_data','session_code')});r=go(s,s.get(u));P(' ',desc(r))
  if r[0]=='HTML' and form(r[2])[0]:
    r=post(s,r,username='carol@tenant-a.test',password='dev-only-carol');P(' after idp login',desc(r))
  t('B3 operator op3 LINKED to a customer IdP account (federated identity), signs in by IdP: no OTP?')
  x=admin('GET','/users?exact=true&username=carol@tenant-a.test').json();P(' carol in nava:',[u['username'] for u in x])
  if x:
    fi=admin('GET','/users/'+x[0]['id']+'/federated-identity').json()[0]
    admin('DELETE','/users/'+x[0]['id']);P(' link op3',admin('POST','/users/'+uid('op3@nava.test')+'/federated-identity/idp-tenant-a',json=fi).status_code)
    s=S();v,r=start(s,WEB);a,_,_=form(r[2]);q=parse_qs(urlparse(a).query);u=R+'/broker/idp-tenant-a/login?'+urlencode({k:q[k][0] for k in q if k in('client_id','tab_id','client_data','session_code')})
    r=go(s,s.get(u));r=post(s,r,username='carol@tenant-a.test',password='dev-only-carol');P(' ',desc(r))
    if r[0]=='CB' and 'code' in r[1]:P(' OPERATOR TOKEN, NO OTP',token(v,r[1]['code'],WEB)[0],c(token.__call__(v,'x',WEB)[1]) if 0 else '')
  t('A5 message');s=S();v,r=start(s,'nava-web');r=post(s,r,username='admin@tenant-a.test');r=post(s,r,username='admin@tenant-a.test',password='dev-only-admin-a');P(' tenant session',r[0])
  v,r=start(s,WEB);r=post(s,r,username='op1@nava.test',password='pw-op1');fresh();r=post(s,r,otp=totp(S1));P(' ',desc(r))
  t('A7 enrol: attacker with password only sets own authenticator');s=S();v,r=start(s,WEB);r=post(s,r,username='op2@nava.test',password='pw-op2');a,f,h=form(r[2]);sec=h.get('totpSecret');P(' secret shown',bool(sec));r=post(s,r,totp=totp(sec),totpSecret=sec,userLabel='x');P(' ',desc(r))
  if r[0]=='CB':P(' token',token(v,r[1]['code'],WEB)[0])
main()

##### kc/drive4.py
exec(open('drive3.py').read().split(chr(10)+'def main():')[0])
import copy
# B3 claims
def main():
  t('B3 claims');u=admin('GET','/users/'+uid('op3@nava.test')+'/federated-identity').json();P(' links',[x['identityProvider'] for x in u])
  s=S();v,r=start(s,WEB);a,_,_=form(r[2]);q=parse_qs(urlparse(a).query);l=R+'/broker/idp-tenant-a/login?'+urlencode({k:q[k][0] for k in q if k in('client_id','tab_id','client_data','session_code')})
  r=go(s,s.get(l));r=post(s,r,username='carol@tenant-a.test',password='dev-only-carol');st,tk=token(v,r[1]['code'],WEB);P(' ',st,c(tk))
main()

##### kc/opsrealm.py
import json,requests
KC='http://localhost:18999'
t=requests.post(KC+'/realms/master/protocol/openid-connect/token',data=dict(grant_type='password',client_id='admin-cli',username='admin',password='spike')).json()['access_token']
H={'Authorization':'Bearer '+t}
ex=lambda a,p:dict(authenticator=a,authenticatorFlow=False,requirement='REQUIRED',priority=p,userSetupAllowed=False)
fl=lambda id,al,e,top=True:dict(id=id,alias=al,providerId='basic-flow',topLevel=top,builtIn=False,authenticationExecutions=e)
chk=lambda p:dict(flowAlias='role-check',authenticatorFlow=True,requirement='CONDITIONAL',priority=p,userSetupAllowed=False)
r=dict(realm='nava-ops',enabled=True,organizationsEnabled=False,registrationAllowed=False,bruteForceProtected=True,failureFactor=10,
 accessTokenLifespan=300,revokeRefreshToken=True,refreshTokenMaxReuse=0,sslRequired='external',
 roles=dict(realm=[dict(name='nava-operator')]),
 authenticatorConfig=[dict(alias='deny',config=dict(condUserRole='nava-operator',negate='true'))],
 authenticationFlows=[fl('00000000-0000-4000-8000-0000000000e1','op-browser',[ex('auth-username-password-form',10),chk(20),ex('auth-otp-form',30)]),
  fl('00000000-0000-4000-8000-0000000000e2','op-grant',[ex('direct-grant-validate-username',10),ex('direct-grant-validate-password',20),chk(30),ex('direct-grant-validate-otp',40)]),
  dict(fl(None,'role-check',[dict(ex('conditional-user-role',10),authenticatorConfig='deny'),ex('deny-access-authenticator',20)],False))],
 clients=[dict(clientId='nava-operator-api',bearerOnly=True,enabled=True),
  dict(clientId='nava-operator-web',enabled=True,publicClient=True,standardFlowEnabled=True,directAccessGrantsEnabled=False,fullScopeAllowed=True,redirectUris=['http://localhost:18998/cb'],webOrigins=['http://localhost:18998'],attributes={'pkce.code.challenge.method':'S256'},authenticationFlowBindingOverrides={'browser':'00000000-0000-4000-8000-0000000000e1'},
   protocolMappers=[dict(name='aud',protocol='openid-connect',protocolMapper='oidc-audience-mapper',config={'included.client.audience':'nava-operator-api','access.token.claim':'true'})]),
  dict(clientId='nava-operator-cli',enabled=True,publicClient=True,standardFlowEnabled=False,directAccessGrantsEnabled=True,fullScopeAllowed=True,authenticationFlowBindingOverrides={'direct_grant':'00000000-0000-4000-8000-0000000000e2'})],
 users=[dict(username='op1@nava.test',email='op1@nava.test',emailVerified=True,firstName='a',lastName='b',enabled=True,realmRoles=['nava-operator'],credentials=[dict(type='password',value='pw-op1'),dict(type='otp',secretData=json.dumps({'value':'SPIKESECRETOP1SPIKESE'}),credentialData=json.dumps(dict(subType='totp',digits=6,counter=0,period=30,algorithm='HmacSHA1')))]),
  dict(username='plain@nava.test',email='plain@nava.test',emailVerified=True,firstName='a',lastName='b',enabled=True,credentials=[dict(type='password',value='pw-plain')])])
for f in r['authenticationFlows']:
  if f['id'] is None: del f['id']
requests.delete(KC+'/admin/realms/nava-ops',headers=H)
x=requests.post(KC+'/admin/realms',headers=H,json=r);print(x.status_code,x.text[:300])

##### kc/drive5.py
exec(open('drive3.py').read().split(chr(10)+'def main():')[0])
RN=R;RO=KC+'/realms/nava-ops'
def use(x):
  global R;R=x
def main():
  t('F1 live tenant console session, then operator sign-in in the operator realm, same browser')
  use(RN);s=S();v,r=start(s,'nava-web');r=post(s,r,username='admin@tenant-a.test');r=post(s,r,username='admin@tenant-a.test',password='dev-only-admin-a');P(' tenant session',r[0])
  use(RO);v,r=start(s,WEB);P(' op page',desc(r),'broker links:',len(re.findall('/broker/',r[2].text)));r=post(s,r,username='op1@nava.test',password='pw-op1');fresh();r=post(s,r,otp=totp(S1));P(' ',desc(r));st,tk=token(v,r[1]['code'],WEB);P(' ',st,c(tk),claims(tk['access_token'])['iss'])
  use(RN);v,r=start(s,'nava-web',prompt='none');P(' tenant session still live after:',desc(r))
  use(RO);t('F2 customer IdP url in the operator realm');s=S();v,r=start(s,WEB);a,_,_=form(r[2]);q=parse_qs(urlparse(a).query);r=go(s,s.get(R+'/broker/idp-tenant-a/login?'+urlencode({k:q[k][0] for k in q if k in('client_id','tab_id','client_data','session_code')})));P(' ',desc(r))
  t('F3 non-operator, no OTP');s=S();v,r=start(s,WEB);r=post(s,r,username='plain@nava.test',password='pw-plain');P(' ',desc(r))
  t('F4 prompt=none');P(' ',desc(start(S(),WEB,prompt='none')[1]))
  t('F5 CLI password only / with code');P(pwgrant('nava-operator-cli','op1@nava.test','pw-op1'));fresh()
  x=requests.post(R+'/protocol/openid-connect/token',data=dict(grant_type='password',client_id='nava-operator-cli',username='op1@nava.test',password='pw-op1',otp=totp(S1)));P(x.status_code)
  t('F6 wrong OTPs then right');s=S();v,r=start(s,WEB);r=post(s,r,username='op1@nava.test',password='pw-op1')
  n=0
  for i in range(14):
    if form(r[2])[0] is None or 'otp' not in form(r[2])[1]:break
    r=post(s,r,otp='%06d'%i);n+=1
  P(' tries',n,desc(r));fresh()
  if form(r[2])[0]:r=post(s,r,otp=totp(S1));P(' right code',desc(r))
main()

##### src/internal/workflow/interp/spike_hold_test.go
package interp_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/temporal"

	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp/interptest"
)

type suspReader struct {
	interp.RecordReader
	susp func() bool
}

func (s suspReader) Read(ctx context.Context, t, r uuid.UUID) (map[string]any, int64, error) {
	if s.susp() {
		return nil, 0, temporal.NewNonRetryableApplicationError("tenant suspended", "tenant_suspended", nil)
	}
	return s.RecordReader.Read(ctx, t, r)
}

// Suspended from t0+30m for 24 h; the approve signal comes at t0+1h.
func TestSpikeHold(t *testing.T) {
	var h *harness
	suspended := func() bool {
		d := h.elapsed()
		return d > 30*time.Minute && d < 24*time.Hour
	}
	polls := 0
	h = newHarness(t, tenantA, withRecords(func(root string) interp.RecordReader { return suspReader{interptest.FileRecords{Root: root}, suspended} }))
	h.env.RegisterActivityWithOptions(func(context.Context) error {
		polls++
		if suspended() {
			if os.Getenv("PLAIN") != "" {
				return errors.New("still suspended")
			}
			return temporal.NewApplicationError("tenant suspended", "tenant_suspended")
		}
		return nil
	}, activity.RegisterOptions{Name: "await_tenant_active"})
	h.env.SetWorkflowRunTimeout(90 * 24 * time.Hour)
	h.env.SetTestTimeout(60 * time.Second)
	f := fixtureV1(t)
	version, record := uuid.New(), uuid.New()
	h.install(tenantA, version, f)
	h.putRecord(tenantA, record, map[string]any{"priority": "high"})
	h.signalAt(time.Hour, uuid.New(), f.id(t, def.SignalKey("approve")))
	h.start(version, record)
	applied := 0
	for _, c := range h.calls() {
		if c.Applied {
			applied++
		}
	}
	t.Logf("completed=%v err=%v elapsed=%v polls=%d applied=%d alerts=%d", h.env.IsWorkflowCompleted(), h.env.GetWorkflowError(), h.elapsed(), polls, applied, strings.Count(h.logs.String(), `"alert":true`))
}

##### src/internal/workerguard/spike_suspend_test.go
package workerguard

import (
	"errors"
	"testing"

	"go.temporal.io/sdk/temporal"
)

// SPIKE (throwaway): what the guard records for RFC-038 D6's error.
func TestSpikeSuspendError(t *testing.T) {
	in := temporal.NewNonRetryableApplicationError("tenant suspended", "tenant_suspended", nil)
	changed, out := recordable(in)
	var app *temporal.ApplicationError
	errors.As(out, &app)
	t.Logf("D6 as written: changed=%v type=%q nonRetryable=%v", changed, app.Type(), app.NonRetryable())
	if app.Type() == "tenant_suspended" {
		t.Fatal("hypothesis refuted: the type survives")
	}
}


~~~~
