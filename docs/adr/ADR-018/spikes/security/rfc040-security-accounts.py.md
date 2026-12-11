Archived verbatim: `rfc040-security-accounts.py`

~~~~python
from lib import *
import base64
P=lambda *a:print(*a,flush=True)
def fed(u): return adm('GET',f'/users/{u}/federated-identity').json()
def orgs(u): return [o['alias'] for o in adm('GET',f'/organizations/members/{u}/organizations').json()]
P('roles', [r['name'] for r in adm('GET','/required-actions' if 0 else '/roles').json()])
P('actions',[(a['alias'],a['enabled']) for a in adm('GET','/authentication/required-actions').json()])
P('== L: self-service link via kc_action=idp_link')
for nm in('live user links cancelled IdP','failed-setup user links live IdP'):
    d1=f'l{uuid.uuid4().hex[:5]}.example.com'; d2='m'+d1; a,ao=tenant([d1]); b,bo=tenant([d2])
    e='u@'+d1; r,l=login(a,e); uid=byemail(e)[0]['id']; P(nm,r,fed(uid)[0]['identityProvider']=='idp-'+a)
    q={'client_id':'nava-web','response_type':'code','redirect_uri':'http://localhost:5000/cb','scope':'openid','code_challenge':base64.urlsafe_b64encode(__import__('hashlib').sha256(b'v'*50).digest()).decode().rstrip('='),'code_challenge_method':'S256','kc_action':'idp_link:idp-'+b}
    # drop the stand-in IdP's cookies so the second IdP can be any identity
    l.ck={k:v for k,v in l.ck.items() if k[0]=='x'}; e2='u@'+d2; mkup(e2)
    r=l.go(f'{B}/realms/nava/protocol/openid-connect/auth?'+urlencode(q),email=e2); P('  ->',r)
    if r.startswith('PAGE'):
        m=re.search(r'<form[^>]*action="([^"]+)"',l.last.text); 
        if m: r=l.go(html.unescape(m[1]),method='POST',data={}); P('  confirm ->',r)
    P('  links',[f['identityProvider'] for f in fed(uid)],'orgs',orgs(uid), 'A',a,'B',b)
P('== M: plain member of the cancelled org whose only link is a live tenant')
d1=f'p{uuid.uuid4().hex[:5]}.example.com'; a,ao=tenant([d1]); b,bo=tenant(['q'+d1]); r,l=login(b,'u@q'+d1); uid=byemail('u@q'+d1)[0]['id']
P('add',adm('POST',f'/organizations/{ao}/members',json=uid).status_code); P('members of A',[m['id']==uid for m in onb('GET',f'/organizations/{ao}/members').json()],'idpAlias A finds',len(users(idpAlias='idp-'+a)),'links==B',fed(uid)[0]['identityProvider']=='idp-'+b)
P('== I: unknown/empty idpAlias'); P('empty',len(users(idpAlias='',max=500)),'misspelt param',len(users(idpalias='idp-'+a,max=500)),'nonexistent',len(users(idpAlias='idp-'+str(uuid.uuid4()),max=500)))
~~~~
