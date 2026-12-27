"""TICK-1869 / ADR-016-E1 spike (throwaway), Keycloak 26.8.1, realm file of this repo.
1. A disabled nava-platform still counts as two kinds of drift finding.
2. Deleting the client removes its service account and its admin-role mappings.
3. A second lookup finds nothing; a new client with the same name inherits no right.
Run: python -I delete_client.py <kcspike dir>"""
import base64, json, sys, time
sys.path.insert(0, sys.argv[1])
import kcspike as k
from kcspike import http, token, master, A, sa_user, rm_roles, sa_roles, PL, KC

def p(*a): print(*a, flush=True)
def j(path): return json.loads(http("GET", A(path), master())[1])
SAN = "service-account-nava-platform"

def findings():
    rm, roles = rm_roles(master()); f = []
    for n in sorted(roles):
        for u in j(f"/clients/{rm}/roles/{n}/users?max=100"):
            if u["username"] == SAN: f.append(f"admin role {n} held by {SAN}")
    for c in j("/clients?clientId=nava-platform"):
        f.append(f"client nava-platform in neither realm file nor registry (enabled={c['enabled']})")
    return f

cid, uid = sa_user(master(), "nava-platform")
rm, _ = rm_roles(master())
_, t0, _ = token(*PL)
p("P0 token of nava-platform reads a user list:", http("GET", A("/users?max=1"), t0)[0])
rep = j(f"/clients/{cid}"); rep["enabled"] = False
p("P1 disable (step 5):", http("PUT", A(f"/clients/{cid}"), master(), rep)[0])
p("   old token now:", http("GET", A("/users?max=1"), t0)[0], "| new token:", token(*PL)[0])
f = findings(); p(f"   drift findings, disabled: {len(f)}"); [p("     ", x) for x in f]
rep["enabled"] = True
http("PUT", A(f"/clients/{cid}"), master(), rep)
s, t1, _ = token(*PL); p("P2 enabled again (going back):", s, "rights:", sa_roles(master(), uid, rm))
rep["enabled"] = False; http("PUT", A(f"/clients/{cid}"), master(), rep)
p("P3 delete client:", http("DELETE", A(f"/clients/{cid}"), master())[0])
p("   account by id:", http("GET", A(f"/users/{uid}"), master())[0], "| by name:", len(j(f"/users?exact=true&username={SAN}")), "| client by name:", len(j("/clients?clientId=nava-platform")))
p("   token from before:", http("GET", A("/users?max=1"), t1)[0], "| new token:", token(*PL)[0])
f = findings(); p(f"   drift findings, deleted: {len(f)}")
p("P4 delete by the old id again:", http("DELETE", A(f"/clients/{cid}"), master())[0])
s, _, h = http("POST", A("/clients"), master(), {"clientId": "nava-platform", "publicClient": False, "serviceAccountsEnabled": True})
nid, nuid = sa_user(master(), "nava-platform")
p("P5 same name created again:", s, "| new account:", nuid != uid, "| admin rights:", sa_roles(master(), nuid, rm))
http("DELETE", A(f"/clients/{nid}"), master())
