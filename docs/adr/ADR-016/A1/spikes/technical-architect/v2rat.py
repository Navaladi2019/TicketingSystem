"""TICK-1733 re-check (throwaway): registration access tokens (RAT) and logout-all (V2) on 26.8.1."""
import base64, json, sys, uuid
sys.path.insert(0, ".")
from kcspike import http, token, master, A, swap, OB, KC, R

REG = f"{KC}/realms/{R}/clients-registrations/default"
p = lambda *a: print(*a, flush=True)
swap(master())
_, ob, _ = token(*OB)
T = uuid.uuid4().hex[:8]
s, b, _ = http("POST", REG, ob, {"clientId": "rat-" + T, "publicClient": True, "standardFlowEnabled": True,
                                  "redirectUris": ["https://host.example.com/cb"], "attributes": {"nava.registered": "true"},
                                  "defaultClientScopes": ["basic"]})
c = json.loads(b); rat0 = c["registrationAccessToken"]
p("RAT registered:", s)
# RAT lifetime: decode
pl = rat0.split(".")[1]; pl += "=" * (-len(pl) % 4); cl = json.loads(base64.urlsafe_b64decode(pl))
p("RAT claims: typ", cl.get("typ"), "exp", cl.get("exp"), "(none = never expires)")
# 1. does an update rotate it?
c.pop("registrationAccessToken", None); c["redirectUris"] = ["https://a.example/cb"]
s, b, _ = http("PUT", f"{REG}/{c['clientId']}", rat0, c); rat1 = json.loads(b).get("registrationAccessToken")
p("update with RAT0:", s, "| new RAT returned:", bool(rat1) and rat1 != rat0)
p("RAT0 reused after update:", http("GET", f"{REG}/{c['clientId']}", rat0)[0])
# 2. claim mapper through RAT
c2 = json.loads(http("GET", f"{REG}/{c['clientId']}", rat1)[1]); c2.pop("registrationAccessToken", None)
c2["protocolMappers"] = [{"name": "fake-org", "protocol": "openid-connect", "protocolMapper": "oidc-hardcoded-claim-mapper",
                          "config": {"claim.name": "organization", "claim.value": "x", "access.token.claim": "true"}}]
s, b, _ = http("PUT", f"{REG}/{c['clientId']}", rat1, c2)
p("add hardcoded-claim mapper with RAT:", s, b[:160]); rat2 = json.loads(b).get("registrationAccessToken", rat1) if s == 200 else rat1
c3 = json.loads(http("GET", f"{REG}/{c['clientId']}", rat2)[1]); c3.pop("registrationAccessToken", None)
c3["defaultClientScopes"] = ["basic", "nava-idp", "nava-api-audience", "organization", "roles"]; c3["fullScopeAllowed"] = True
s, b, _ = http("PUT", f"{REG}/{c['clientId']}", rat2, c3)
p("widen scopes + fullScopeAllowed with RAT:", s, b[:160]); rat3 = json.loads(b).get("registrationAccessToken", rat2) if s == 200 else rat2
# 3. admin regenerate kills it?
m = master()
cid = json.loads(http("GET", A(f"/clients?clientId=rat-{T}"), m)[1])[0]["id"]
s, b, _ = http("POST", A(f"/clients/{cid}/registration-access-token"), m)
p("admin regenerate:", s)
p("latest RAT after admin regenerate:", http("GET", f"{REG}/{c['clientId']}", rat3)[0])
http("DELETE", A(f"/clients/{cid}"), master())

# V2 logout-all
p("\n--- V2")
def pw(user, pwd, scope="openid"):
    s, b, _ = http("POST", f"{KC}/realms/nava/protocol/openid-connect/token",
                   form={"grant_type": "password", "client_id": "nava-test", "username": user, "password": pwd, "scope": scope})
    return s, json.loads(b)
s, t1 = pw("alice@tenant-a.test", "dev-only-alice")
p("online session:", s)
s, t2 = pw("alice@tenant-a.test", "dev-only-alice", "openid offline_access")
typ = None
if s == 200:
    rp = t2["refresh_token"].split(".")[1]; rp += "=" * (-len(rp) % 4); typ = json.loads(base64.urlsafe_b64decode(rp)).get("typ")
p("offline_access request:", s, "refresh typ:", typ, t2.get("error_description", "") if s != 200 else "")
m = master()
nt = json.loads(http("GET", A("/clients?clientId=nava-test"), m)[1])[0]["id"]
p("sessions before: online", len(json.loads(http("GET", A(f"/clients/{nt}/user-sessions"), m)[1])),
  "offline", len(json.loads(http("GET", A(f"/clients/{nt}/offline-sessions"), m)[1])))
s, b, _ = http("POST", A("/logout-all"), m)
p("logout-all:", s, b[:120])
p("sessions after: online", len(json.loads(http("GET", A(f"/clients/{nt}/user-sessions"), m)[1])),
  "offline", len(json.loads(http("GET", A(f"/clients/{nt}/offline-sessions"), m)[1])))
for name, t in (("online", t1), ("offline", t2)):
    if t.get("refresh_token"):
        s, b, _ = http("POST", f"{KC}/realms/nava/protocol/openid-connect/token",
                       form={"grant_type": "refresh_token", "client_id": "nava-test", "refresh_token": t["refresh_token"]})
        p(f"refresh {name} after logout-all:", s, b[:100])
    s, b, _ = http("GET", f"{KC}/realms/nava/protocol/openid-connect/userinfo", t["access_token"]) if t.get("access_token") else (None, b"", {})
    p(f"userinfo with {name} access token issued before logout-all:", s)
rl = json.loads(http("GET", A(""), m)[1]); p("realm notBefore after logout-all:", rl.get("notBefore"))
s, b, _ = http("GET", A("/client-scopes"), m)
p("offline_access client scope present in realm:", any(x["name"] == "offline_access" for x in json.loads(b)))
p("nava-test optional scopes:", json.loads(http("GET", A(f"/clients/{nt}"), m)[1]).get("optionalClientScopes"))
