"""U7 (throwaway): FGAP v2 in a scratch realm. An account granted only manage-membership +
manage-members on group g1 (Groups resource type) adds an outside user to g1, then tries
to reset that user's password; control: a user outside g1."""
import json, sys
sys.path.insert(0, ".")
from kcspike import http, token, master, out, KC

RL = "fgap-spike"
AD = f"{KC}/admin/realms/{RL}"


def c(label, tok, method, path, body=None, want=None):
    s, b, h = http(method, AD + path, tok, body)
    ok = "" if want is None else ("OK " if s in want else "UNEXPECTED ")
    line = f"{ok}{s} {method} {path} [{label}] " + (b[:160].decode(errors="replace") if s >= 400 else "")
    print(line, flush=True)
    return s, b, h


m = master()
http("DELETE", AD, m)
s, b, _ = http("POST", f"{KC}/admin/realms", m, {"realm": RL, "enabled": True, "adminPermissionsEnabled": True,
    "groups": [{"name": "g1"}],
    "users": [{"username": "victim", "enabled": True, "email": "v@x.test"}, {"username": "outsider", "enabled": True, "email": "o@x.test"}],
    "clients": [{"clientId": "fg", "publicClient": False, "secret": "fg-secret", "serviceAccountsEnabled": True,
                 "standardFlowEnabled": False}]})
print("realm:", s, b[:200])
m = master()
g1 = json.loads(http("GET", AD + "/groups?search=g1", m)[1])[0]["id"]
victim = json.loads(http("GET", AD + "/users?username=victim&exact=true", m)[1])[0]["id"]
outsider = json.loads(http("GET", AD + "/users?username=outsider&exact=true", m)[1])[0]["id"]
fgc = json.loads(http("GET", AD + "/clients?clientId=fg", m)[1])[0]["id"]
sau = json.loads(http("GET", AD + f"/clients/{fgc}/service-account-user", m)[1])["id"]
rm = json.loads(http("GET", AD + "/clients?clientId=realm-management", m)[1])[0]["id"]
qroles = [r for r in json.loads(http("GET", AD + f"/clients/{rm}/roles", m)[1]) if r["name"] in ("query-users", "query-groups")]
http("POST", AD + f"/users/{sau}/role-mappings/clients/{rm}", m, qroles)
ap = json.loads(http("GET", AD + "/clients?clientId=admin-permissions", m)[1])
print("admin-permissions client present:", bool(ap))
apid = ap[0]["id"]
base = f"/clients/{apid}/authz/resource-server"
s, b, h = http("POST", AD + base + "/policy/user", m, {"name": "fg-sa", "users": [sau], "logic": "POSITIVE"})
print("user policy:", s, b[:200])
pol = json.loads(b)["id"]
s, b, _ = http("POST", AD + base + "/permission/scope", m, {"name": "g1-members", "resourceType": "Groups", "resources": [g1],
               "scopes": ["manage-membership", "manage-members"], "policies": [pol], "decisionStrategy": "UNANIMOUS"})
print("scope permission:", s, b[:300])
_, t, _ = token("fg", "fg-secret", RL)
c("U7 reset outsider BEFORE (control)", t, "PUT", f"/users/{outsider}/reset-password", {"type": "password", "value": "x1", "temporary": False}, want={403})
c("U7 add victim (not yet in g1) to g1", t, "PUT", f"/users/{victim}/groups/{g1}", want=None)
c("U7 reset victim after joining g1", t, "PUT", f"/users/{victim}/reset-password", {"type": "password", "value": "x2", "temporary": False}, want=None)
c("U7 reset outsider (not in g1)", t, "PUT", f"/users/{outsider}/reset-password", {"type": "password", "value": "x3", "temporary": False}, want={403})
c("U7 add outsider to g1", t, "PUT", f"/users/{outsider}/groups/{g1}", want=None)
c("U7 reset outsider after joining g1", t, "PUT", f"/users/{outsider}/reset-password", {"type": "password", "value": "x4", "temporary": False}, want=None)
print("--- stage 2a: victim placed in g1 by the master admin")
http("PUT", AD + f"/users/{victim}/groups/{g1}", master())
_, t, _ = token("fg", "fg-secret", RL)
c("U7 reset victim (member of g1), manage-members on g1", t, "PUT", f"/users/{victim}/reset-password", {"type": "password", "value": "x5", "temporary": False}, want=None)
print("--- stage 2b: add Users:manage-group-membership on all users (what an integration bind needs)")
s, b, _ = http("POST", AD + base + "/permission/scope", master(), {"name": "users-gm", "resourceType": "Users",
               "scopes": ["manage-group-membership"], "policies": [pol]})
print("users perm:", s, b[:200])
_, t, _ = token("fg", "fg-secret", RL)
c("U7 add outsider to g1", t, "PUT", f"/users/{outsider}/groups/{g1}", want=None)
c("U7 reset outsider after joining g1", t, "PUT", f"/users/{outsider}/reset-password", {"type": "password", "value": "x6", "temporary": False}, want=None)
