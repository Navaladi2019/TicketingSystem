Archived verbatim: `rfc040-security-two-orgs.py`

~~~~python
from lib import *
import base64
P=lambda *a:print(*a,flush=True)
def fed(u): return adm('GET',f'/users/{u}/federated-identity').json()
def orgs(u): return [o['alias'] for o in adm('GET',f'/organizations/members/{u}/organizations').json()]
P('== Z: two orgs, one domain')
onb.tok()
for at in range(400):
    d=f'dd{uuid.uuid4().hex[:6]}.example.com'; ids=[str(uuid.uuid4()) for _ in'ab']; bb=threading.Barrier(2); res={}; onb.tok()
    def w(i): bb.wait(); res[i]=mkorg(i,[d])
    ts=[threading.Thread(target=w,args=(i,)) for i in ids]; [x.start() for x in ts]; [x.join() for x in ts]
    if all(res[i][1] for i in ids): break
    for i in ids:
        if res[i][1]: onb('DELETE','/organizations/'+res[i][1])
else: raise SystemExit('no dup')
P('dup after',at+1)
for i in ids: mkidp(i); onb('POST',f'/organizations/{res[i][1]}/identity-providers',json='idp-'+i)
def ef(e):
    mkup(e); l=L(); l.start(None,e); u=re.search(r'action="([^"]+)"',l.last.text)
    r=l.go(html.unescape(u[1]),method='POST',email=e,data={'username':e})
    m=re.search(r'href="([^"]*broker/(idp-[0-9a-f-]{36})[^"]*)"',l.last.text)
    if m: P('page offers',sorted(set(re.findall(r'broker/(idp-[0-9a-f-]{36})',l.last.text)))); r=l.go(urljoin(B,html.unescape(m[1])),email=e)
    return r,l
r,l=ef('admin@'+d); us=byemail('admin@'+d); P('email-first:',r,[x[1] for x in l.trace if '/broker/' in x[1]])
if us:
    ln=fed(us[0]['id'])[0]['identityProvider'][4:]; P('landed on',ids.index(ln),'orgs',orgs(us[0]['id']),ids)
    other=[i for i in ids if i!=ln][0]; P('same person via the other (corrected) IdP:',L().start(other,'admin@'+d))
    P('domain lookup lists',[o['alias'] for o in onb('GET','/organizations',params={'search':d,'exact':'true'}).json()])
    good=other
    e='new@'+d; r,_=login(good,e); u=byemail(e)[0]['id']; P('new person, kc_idp_hint=corrected:',r,'orgs',orgs(u),'links',[f['identityProvider']=='idp-'+good for f in fed(u)])
    # repeat cancel: clean the late tenant fully
    disable(ln)
    for x in users(idpAlias='idp-'+ln): onb('DELETE','/users/'+x['id'])
    P('del late org',onb('DELETE','/organizations/'+res[ln][1]).status_code,'idp',onb('DELETE','/identity-provider/instances/idp-'+ln).status_code)
    l=L(); r=l.start(good,e); P('after repeat cancel, same person:',r,'orgs',orgs(u))
    r,_=login(good,'fresh@'+d); P('after repeat cancel, fresh person:',r,'orgs==corrected',orgs(byemail('fresh@'+d)[0]['id'])==['t-'+good])
    r=L().start(good,'admin@'+d); P('admin after repeat:',r,orgs(byemail('admin@'+d)[0]['id']) if byemail('admin@'+d) else None)

else: P(l.last.text[:1500])
~~~~
