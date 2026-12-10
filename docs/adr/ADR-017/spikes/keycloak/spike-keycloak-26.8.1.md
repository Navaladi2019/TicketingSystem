# Spike: Keycloak 26.8.1 and outside users (TICK-176)

**Questions.** (1) Does 26.8.1 ship an emailed-code authenticator? (2) Can one extra realm relay company sign-ins for many tenants, with the same email in two of them and one browser?

**Verdict.** (1) No. (2) Only with a logout after every sign-in. Otherwise it fails and leaves a stuck account.

**Method.** `quay.io/keycloak/keycloak:26.8.1 start-dev`, 4 CPUs, 2 GB; `python -u k3.py` (below). Realms `idp-a` and `idp-b` play two companies. Realm `nava-ext`: duplicate emails allowed, username `${ALIAS}.${CLAIM.sub}`, browser flow = IdP redirector only, first login = `idp-create-user-if-unique`. Functional only, no timing claims.

**Result 1.** `GET /admin/serverinfo` lists no email or SMS one-time-code authenticator. The nearest are `auth-otp-form` (authenticator app), `reset-credential-email` and `idp-email-verification`. No feature flag for one, enabled or disabled.

**Result 2.** Lines 1 to 3, with logout: same email, two tenants, one browser, all correct. Line 5, without logout: the other tenant's first sign-in fails. Line 6: that person is then blocked in a fresh browser too, because line 5 created the user without its link.

**Consequence.** RFC-039 option D is rejected for OIDC. Automatic linking might clear the stuck account. It was not tested, and it could merge two people if Keycloak ignores case in usernames, since `sub` is case-sensitive.

**Would change the verdict:** a Keycloak version that rolls the user back, or one with an emailed-code authenticator.

## Output
```
1 A -> {'sub': 'a27734d7', 'un': 'x-a.54508202-60f5-4a3c-84dd-82080f03a766', 'email': 'alice@acme.test', 'idp': 'x-a', 'prompted': True}
2 B after A + logout -> {'sub': 'afd0975d', 'un': 'x-b.f7a11c90-ca34-4d02-a388-eb300f801db8', 'email': 'alice@acme.test', 'idp': 'x-b', 'prompted': True}
3 A again -> {'sub': 'a27734d7', 'un': 'x-a.54508202-60f5-4a3c-84dd-82080f03a766', 'email': 'alice@acme.test', 'idp': 'x-a', 'prompted': False}
--- wedge: first B login while an A session is live
4 A, not logged out -> {'sub': 'dec1a453', 'un': 'x-a.2f0efca1-cd03-4329-bba2-30ae055136a8', 'email': 'mallory@acme.test', 'idp': 'x-a', 'prompted': True}
5 B, same browser -> PAGE 400:  Sign in to nava-ext nava-ext We are sorry... You are already authenticated as different user &#39;x-a.2f0efca1-cd03-4329-bba2-30ae055136a8&#39; in this session. Please sign out first.
6 B, retry in a fresh browser -> PAGE 409:  Sign in to nava-ext nava-ext We are sorry... User with username x-b.22f5c1ba-91b8-454c-991a-bed3da6c02bf already exists. Please login to account management to link the account.
```

## Script (k3.py)

```python
import requests,json,re,html,base64,secrets,hashlib,urllib.parse as U
B="http://127.0.0.1:18089"
from http.cookiejar import DefaultCookiePolicy
_S=requests.Session
def Sess():
    class J(requests.cookies.RequestsCookieJar):
        def set_cookie(self,c,*a,**k):
            c.secure=False; return super().set_cookie(c,*a,**k)
    s=_S();s.cookies=J();s.cookies.set_policy(DefaultCookiePolicy(secure_protocols=("http","https","ws")));return s
def adm():
    return {"Authorization":"Bearer "+requests.post(B+"/realms/master/protocol/openid-connect/token",data=dict(grant_type="password",client_id="admin-cli",username="admin",password="admin")).json()["access_token"]}
H=adm()
def req(m,p,j=None,ok=(200,201,204)):
    r=requests.request(m,B+"/admin"+p,headers=H,json=j)
    assert r.status_code in ok,(m,p,r.status_code,r.text)
    return r
for r in ("nava-ext","idp-a","idp-b"):
    requests.delete(B+"/admin/realms/"+r,headers=H)
def user(u,email,pw): return dict(username=u,email=email,emailVerified=True,enabled=True,firstName="F",lastName="L",credentials=[dict(type="password",value=pw,temporary=False)])
# company IdPs (A's customer, B's customer): same email in both, plus a second user in A
for r in ("idp-a","idp-b"):
    req("POST","/realms",dict(realm=r,enabled=True,sslRequired="none",users=[user("alice","alice@acme.test","pw"),user("mallory","mallory@acme.test","pw")],
        clients=[dict(clientId="broker",secret="s",redirectUris=[B+"/realms/nava-ext/broker/*"],standardFlowEnabled=True)]))
req("POST","/realms",dict(realm="nava-ext",enabled=True,sslRequired="none",registrationAllowed=False,resetPasswordAllowed=False,
    duplicateEmailsAllowed=True,loginWithEmailAllowed=False,
    clients=[dict(clientId="nava-portal",secret="ps",redirectUris=["http://portal.test/cb"],standardFlowEnabled=True,directAccessGrantsEnabled=False,
      attributes={"pkce.code.challenge.method":"S256"},
      protocolMappers=[dict(name="idp",protocol="openid-connect",protocolMapper="oidc-usersessionmodel-note-mapper",config={"user.session.note":"identity_provider","claim.name":"idp","id.token.claim":"true","access.token.claim":"true","jsonType.label":"String"})])]))
R="/realms/nava-ext"
# first-broker flow: create-if-unique only
req("POST",R+"/authentication/flows",dict(alias="fb",providerId="basic-flow",topLevel=True,builtIn=False))
req("POST",R+"/authentication/flows/fb/executions/execution",dict(provider="idp-create-user-if-unique"))
e=req("GET",R+"/authentication/flows/fb/executions").json()[0]; e["requirement"]="REQUIRED"; req("PUT",R+"/authentication/flows/fb/executions",e,(200,202,204))
# browser flow: IdP redirector only (no cookie, no form)
req("POST",R+"/authentication/flows",dict(alias="br",providerId="basic-flow",topLevel=True,builtIn=False))
req("POST",R+"/authentication/flows/br/executions/execution",dict(provider="identity-provider-redirector"))
e=req("GET",R+"/authentication/flows/br/executions").json()[0]; e["requirement"]="REQUIRED"; req("PUT",R+"/authentication/flows/br/executions",e,(200,202,204))
realm=req("GET",R).json(); realm["browserFlow"]="br"; req("PUT",R,realm)
for a in ("a","b"):
    I=f"{B}/realms/idp-{a}/protocol/openid-connect"
    req("POST",R+"/identity-provider/instances",dict(alias="x-"+a,providerId="oidc",enabled=True,trustEmail=False,hideOnLogin=True,firstBrokerLoginFlowAlias="fb",
      config=dict(authorizationUrl=I+"/auth",tokenUrl="http://localhost:8080"+f"/realms/idp-{a}/protocol/openid-connect/token",jwksUrl=f"http://localhost:8080/realms/idp-{a}/protocol/openid-connect/certs",useJwksUrl="true",validateSignature="true",issuer=f"{B}/realms/idp-{a}",clientId="broker",clientSecret="s",clientAuthMethod="client_secret_post",defaultScope="openid email profile",syncMode="FORCE")))
    req("POST",R+f"/identity-provider/instances/x-{a}/mappers",dict(name="un",identityProviderAlias="x-"+a,identityProviderMapper="oidc-username-idp-mapper",config=dict(syncMode="INHERIT",template="${ALIAS}.${CLAIM.sub}",target="LOCAL")))
def clean(s): return re.sub(r"\s+"," ",re.sub(r"<[^>]+>"," ",re.sub(r"(?s)<(script|style).*?</\1>","",s)))[:300]
def login(s,hint,u=None,org_hint=True,extra={}):
    v=secrets.token_urlsafe(40);c=base64.urlsafe_b64encode(hashlib.sha256(v.encode()).digest()).rstrip(b"=").decode()
    q=dict(client_id="nava-portal",response_type="code",scope="openid",redirect_uri="http://portal.test/cb",state="s",nonce="n",code_challenge=c,code_challenge_method="S256",**extra)
    if hint:q["kc_idp_hint"]=hint
    url=B+R+"/protocol/openid-connect/auth?"+U.urlencode(q); r=s.get(url,allow_redirects=False); prompt=False
    for _ in range(15):
        if r.status_code in(302,303):
            loc=U.urljoin(r.url,r.headers["location"])
            if loc.startswith("http://portal.test"):
                p=U.parse_qs(U.urlparse(loc).query)
                if "code" not in p:return "REDIRECT "+str(p)
                t=requests.post(B+R+"/protocol/openid-connect/token",data=dict(grant_type="authorization_code",client_id="nava-portal",client_secret="ps",code=p["code"][0],redirect_uri="http://portal.test/cb",code_verifier=v)).json()
                if "id_token" not in t:return "TOKENERR "+str(t)
                b=t["id_token"].split(".")[1];d=json.loads(base64.urlsafe_b64decode(b+"=="))
                return dict(sub=d["sub"][:8],un=d.get("preferred_username"),email=d.get("email"),idp=d.get("idp"),prompted=prompt,refresh=t["refresh_token"])
            r=s.get(loc,allow_redirects=False);continue
        m=re.search(r'<form[^>]*id="kc-form-login"[^>]*action="([^"]+)"',r.text) or re.search(r'action="([^"]+)"[^>]*id="kc-form-login"',r.text)
        if m and u: prompt=True;r=s.post(html.unescape(m.group(1)),data=dict(username=u,password="pw"),allow_redirects=False);continue
        return f"PAGE {r.status_code}: {clean(r.text)}"
    return "LOOP"
def show(n,x):
    if isinstance(x,dict): x={k:v for k,v in x.items() if k!="refresh"}
    print(n,"->",x)
if __name__=="__main__":
    def out(x):
        if isinstance(x,dict): requests.post(B+R+"/protocol/openid-connect/logout",data=dict(client_id="nava-portal",client_secret="ps",refresh_token=x["refresh"]))
    s=Sess()
    for n,h in (("1 A","x-a"),("2 B after A + logout","x-b"),("3 A again","x-a")):
        x=login(s,h,"alice");show(n,x);out(x)
    print("--- wedge: first B login while an A session is live")
    s=Sess();x=login(s,"x-a","mallory");show("4 A, not logged out",x)
    show("5 B, same browser",login(s,"x-b","mallory"))
    show("6 B, retry in a fresh browser",login(Sess(),"x-b","mallory"))
```
