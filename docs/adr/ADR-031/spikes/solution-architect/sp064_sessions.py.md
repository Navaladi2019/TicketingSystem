# `sp064_sessions.py`

````python
"""SP-064-1: can nava-groupsync's five roles read a brokered user's sessions on Keycloak 26.8.1, and does lastAccess move?
Two realms in one Keycloak: 'nava' (ours) and 'company' (stand-in company IdP, OIDC). Browser sign-in is scripted."""
import json,re,sys,time,html,urllib.request as U,urllib.parse as P,urllib.error as E
B="http://127.0.0.1:18080"
class NR(U.HTTPRedirectHandler):
    def redirect_request(self,*a): return None
O=U.build_opener(NR)
def h(m,u,t=None,j=None,f=None,ck=None):
    hd={}; d=None
    if t: hd["Authorization"]="Bearer "+t
    if j is not None: d=json.dumps(j).encode(); hd["Content-Type"]="application/json"
    if f is not None: d=P.urlencode(f).encode()
    if ck: hd["Cookie"]="; ".join(f"{k}={v}" for k,v in ck.items())
    try: r=O.open(U.Request(u,d,hd,method=m))
    except E.HTTPError as e: r=e
    if ck is not None:
        for c in r.headers.get_all("Set-Cookie") or []:
            k,v=c.split(";")[0].split("=",1); ck[k]=v
    b=r.read().decode()
    return r.status if hasattr(r,'status') else r.code, b, r.headers
def tok(realm,**f): s,b,_=h("POST",f"{B}/realms/{realm}/protocol/openid-connect/token",f=f); return json.loads(b)
def master(): return tok("master",grant_type="password",client_id="admin-cli",username="admin",password="admin")["access_token"]
A=B+"/admin/realms"; m=master()
C=[dict(clientId="web",publicClient=True,standardFlowEnabled=True,redirectUris=["http://app/*"]),dict(clientId="nava-groupsync",secret="s",serviceAccountsEnabled=True,standardFlowEnabled=False)]
print("realm company",h("POST",A,m,dict(realm="company",enabled=True,sslRequired="none",clients=[dict(clientId="kc",secret="s",redirectUris=["*"])],
  users=[dict(username="xena",email="x@acme.test",emailVerified=True,firstName="X",lastName="Y",enabled=True,credentials=[dict(type="password",value="p")])]))[0])
e=B+"/realms/company/protocol/openid-connect"
print("realm nava",h("POST",A,m,dict(realm="nava",enabled=True,sslRequired="none",accessTokenLifespan=300,ssoSessionIdleTimeout=1800,clients=C,
  identityProviders=[dict(alias="t-a",providerId="oidc",enabled=True,trustEmail=True,config=dict(clientId="kc",clientSecret="s",authorizationUrl=e+"/auth",tokenUrl=e.replace("18080","8080")+"/token",userInfoUrl=e.replace("18080","8080")+"/userinfo",disableUserInfo="true",clientAuthMethod="client_secret_post",defaultScope="openid email profile",syncMode="FORCE"))]))[0])
J=lambda p:json.loads(h("GET",A+"/nava"+p,m)[1])
cid=J("/clients?clientId=nava-groupsync")[0]["id"]; web=J("/clients?clientId=web")[0]["id"]; rm=J("/clients?clientId=realm-management")[0]["id"]
sa=J(f"/clients/{cid}/service-account-user")["id"]
roles=[J(f"/clients/{rm}/roles/{r}") for r in("manage-users","view-users","query-users","query-groups","view-organizations")]
print("five roles",h("POST",f"{A}/nava/users/{sa}/role-mappings/clients/{rm}",m,roles)[0])
def signin(scope):
    jars={}; u=f"{B}/realms/nava/protocol/openid-connect/auth?"+P.urlencode(dict(client_id="web",redirect_uri="http://app/cb",response_type="code",scope=scope,kc_idp_hint="t-a"))
    data=None
    for _ in range(30):
        s,b,hd=h("POST" if data else "GET",u,f=data,ck=jars.setdefault(P.urlparse(u).path.split("/")[2],{})); data=None
        if s in(302,303):
            u=P.urljoin(u,hd["Location"])
            if u.startswith("http://app"): break
            continue
        a=re.search(r'<form[^>]*action="([^"]+)"',b)
        if not a: sys.exit(f"stuck {s} {b[:600]}")
        u=html.unescape(a[1]); data=dict(username="xena",password="p",credentialId="") if "/realms/company/" in u else dict(username="xena",email="x@acme.test",firstName="X",lastName="Y")
    q=P.parse_qs(P.urlparse(u).query)
    if "code" not in q: sys.exit("no code: "+u[:300]+" "+re.sub(r"\s+"," ",re.sub(r"<script.*?</script>|<[^>]+>"," ",b,flags=re.S))[:900]+str(re.findall(r"<input[^>]*>",b)))
    return tok("nava",grant_type="authorization_code",client_id="web",redirect_uri="http://app/cb",code=q["code"][0])
t0=time.time(); T=signin("openid"); print("brokered sign-in ok",'access_token' in T)
g=tok("nava",grant_type="client_credentials",client_id="nava-groupsync",client_secret="s")["access_token"]
s,b,_=h("GET",A+"/nava/users?email=x@acme.test&exact=true",g); uid=json.loads(b)[0]["id"]
print("federated link",h("GET",f"{A}/nava/users/{uid}/federated-identity",g)[1])
def show(label,off=False):
    s,b,_=h("GET",f"{A}/nava/users/{uid}/"+(f"offline-sessions/{web}" if off else "sessions"),g)
    print(f"{label}: {s}",[{k:round(x[k]/1000-t0,1) for k in("start","lastAccess")} for x in json.loads(b)] if s==200 else b, "now",round(time.time()-t0,1)); return s
show("sessions after sign-in")
for w in(20,50):
    time.sleep(w); T=tok("nava",grant_type="refresh_token",client_id="web",refresh_token=T["refresh_token"]); show(f"sessions right after a refresh, {w} s later")
print("logout",h("POST",f"{B}/realms/nava/protocol/openid-connect/logout",f=dict(client_id="web",refresh_token=T["refresh_token"]))[0]); show("sessions after sign-out")
T=signin("openid offline_access"); show("offline sessions after an offline sign-in",True); show("online sessions beside it")
time.sleep(20); r=tok("nava",grant_type="refresh_token",client_id="web",refresh_token=T["refresh_token"]); show("offline sessions right after a refresh, 20 s later",True)
````
