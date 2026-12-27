"""TICK-1869 / ADR-016-E1 spike (throwaway), Keycloak 26.8.1.
Can Keycloak's administrator (realm master) make the calls of reconcile-auditors (Q1) and of
nava-offboard's Keycloak step, ADR-018 2a-2g (Q5)? Its 60 s token is renewed with the refresh
token when it is over 30 s old. Registering clients is left out: neither job does it.
Also: what a wrong password answers, and that a run without renewal fails after 60 s.
Run: python -I admin_calls.py <kcspike dir>"""
import json, sys, time, uuid
sys.path.insert(0, sys.argv[1])
import kcspike as k
from kcspike import http, A, KC, loc_id

def p(*a): print(*a, flush=True)
URL = f"{KC}/realms/master/protocol/openid-connect/token"
def signin(pwd): return http("POST", URL, form={"grant_type": "password", "client_id": "admin-cli", "username": "admin", "password": pwd})

s, b, _ = signin("wrong"); p("wrong password:", s, b.decode())
tok = json.loads(signin("dev-only-admin")[1]); at = time.time(); renewals = 0
p("token lifetime:", tok["expires_in"], "s, refresh:", tok["refresh_expires_in"], "s")
old = tok["access_token"]
time.sleep(tok["expires_in"] + 3)
p("used after it ran out:", http("GET", A("/users?max=1"), old)[0])

def t():
    global tok, at, renewals
    if time.time() - at > 30:
        s, b, _ = http("POST", URL, form={"grant_type": "refresh_token", "client_id": "admin-cli", "refresh_token": tok["refresh_token"]})
        assert s == 200, b
        tok, at = json.loads(b), time.time(); renewals += 1
    return tok["access_token"]

def call(label, m, path, body=None, want=(200,)): return k.call(label, t(), m, path, body, want)

T = str(uuid.uuid4()); org_alias, idp, dom = "t-" + T, "idp-" + T, f"spike-{T[:8]}.test"
p("\n-- a tenant to work on")
_, _, h = call("org", "POST", "/organizations", {"name": org_alias, "alias": org_alias, "enabled": True, "domains": [{"name": dom, "verified": False}]}, (201,)); org = loc_id(h)
call("idp", "POST", "/identity-provider/instances", {"alias": idp, "providerId": "oidc", "enabled": True, "firstBrokerLoginFlowAlias": "nava-first-broker-login",
     "config": {"clientId": "x", "clientSecret": "x", "authorizationUrl": "https://idp.example.com/a", "tokenUrl": "https://idp.example.com/t"}}, (201,))
call("link", "POST", f"/organizations/{org}/identity-providers", idp, (204,))
_, b, _ = call("group /t", "GET", "/group-by-path/t"); top = json.loads(b)["id"]
_, _, h = call("tenant group", "POST", f"/groups/{top}/children", {"name": T}, (201,)); root = loc_id(h)
_, _, h = call("user", "POST", "/users", {"username": f"u@{dom}", "email": f"u@{dom}", "enabled": True}, (201,)); u = loc_id(h)
call("member", "POST", f"/organizations/{org}/members", u, (201, 204))
call("in group", "PUT", f"/users/{u}/groups/{root}", want=(204,))
p("\n-- Q1: the auditors group of a live tenant")
call("find group", "GET", f"/group-by-path/t/{T}")
call("create auditors", "POST", f"/groups/{root}/children", {"name": "auditors"}, (201,))
call("children", "GET", f"/groups/{root}/children?briefRepresentation=false")
p("\n-- Q5: ADR-018 steps 2a-2g")
call("org by saved id", "GET", f"/organizations/{org}")
call("org by name", "GET", f"/organizations?search={org_alias}&exact=true&briefRepresentation=false")
call("org members", "GET", f"/organizations/{org}/members")
call("users by idp", "GET", f"/users?idpAlias={idp}")
call("users by domain", "GET", f"/users?email=@{dom}")
call("user", "GET", f"/users/{u}"); call("user groups", "GET", f"/users/{u}/groups")
call("user roles", "GET", f"/users/{u}/role-mappings"); call("user idp links", "GET", f"/users/{u}/federated-identity")
call("user orgs", "GET", f"/organizations/members/{u}/organizations")
_, b, _ = call("read idp", "GET", f"/identity-provider/instances/{idp}"); raw = json.loads(b); raw["enabled"] = False
call("disable idp", "PUT", f"/identity-provider/instances/{idp}", raw, (204,))
call("log out", "POST", f"/users/{u}/logout", want=(204,))
call("take out of org", "DELETE", f"/organizations/{org}/members/{u}", want=(204,))
call("delete user", "DELETE", f"/users/{u}", want=(204,))
call("delete group", "DELETE", f"/groups/{root}", want=(204,))
call("delete idp", "DELETE", f"/identity-provider/instances/{idp}", want=(204,))
call("delete org", "DELETE", f"/organizations/{org}", want=(204,))
call("org gone", "GET", f"/organizations/{org}", want=(404,)); call("idp gone", "GET", f"/identity-provider/instances/{idp}", want=(404,))
call("group gone", "GET", f"/group-by-path/t/{T}", want=(404,))
p(f"\n{len(k.out)} calls, {sum(l.startswith('UNEXPECTED') for l in k.out)} unexpected, token renewed {renewals} times")
