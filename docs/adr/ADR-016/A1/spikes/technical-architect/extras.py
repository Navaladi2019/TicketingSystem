"""Extras for TICK-1733 (throwaway): X1 token of a client disabled after issue; X2 admin
POST /clients with create-client only; X3 manage-users grants a held admin role to a fresh
integration client's service account, which then survives rotation of nava-onboarding's secret."""
import json, sys, uuid
sys.path.insert(0, ".")
from kcspike import http, token, master, A, call, sa_user, rm_roles, swap, OB, PL, out, loc_id, KC, R

m = master()
_oc, _ = sa_user(m, "nava-onboarding"); _r = json.loads(http("GET", A(f"/clients/{_oc}"), m)[1]); _r["secret"] = OB[1]; http("PUT", A(f"/clients/{_oc}"), m, _r)
swap(m)
# X1
_, pt, _ = token(*PL)
call("X1 nava-platform token before disable", pt, "GET", "/users?max=1", want={200})
cid, _ = sa_user(m, "nava-platform")
rep = json.loads(http("GET", A(f"/clients/{cid}"), m)[1]); rep["enabled"] = False
http("PUT", A(f"/clients/{cid}"), m, rep)
call("X1 SAME token after client disabled", pt, "GET", "/users?max=1", want={401, 403})
s, _, _ = token(*PL); out.append(f"X1 new token for disabled client: {s}"); print(out[-1])
rep["enabled"] = True; http("PUT", A(f"/clients/{cid}"), master(), rep)
# X2
_, ob, _ = token(*OB)
s, _, h = call("X2 admin POST /clients plain (create-client only)", ob, "POST", "/clients",
               {"clientId": "spike-x2", "publicClient": False, "serviceAccountsEnabled": True}, want=None)
if s == 201:
    http("DELETE", A(f"/clients/{loc_id(h)}"), master())
# X3 persistence
T = uuid.uuid4().hex[:8]
s, b, _ = call("X3 register integration client", ob, "POST", "registration", {
    "clientId": "spike-x3-" + T, "publicClient": False, "serviceAccountsEnabled": True,
    "defaultClientScopes": ["basic"], "attributes": {"nava.registered": "true"}}, want={201},
    url=f"{KC}/realms/{R}/clients-registrations/default")
reg = json.loads(b)
sau = json.loads(http("GET", A(f"/clients/{reg['id']}/service-account-user"), ob)[1])["id"]
rm, roles = rm_roles(master())
call("X3 grant manage-users + manage-identity-providers to it", ob, "POST", f"/users/{sau}/role-mappings/clients/{rm}",
     [roles["manage-users"], roles["manage-identity-providers"]], want=None)
# rotate nava-onboarding's secret (what RFC section 9 step 6 does)
ocid, _ = sa_user(master(), "nava-onboarding")
http("POST", A(f"/clients/{ocid}/client-secret"), master())
s, bt, _ = token("spike-x3-" + reg["clientId"][9:] if False else reg["clientId"], reg["secret"])
xt = bt
call("X3 backdoor account after onboarding secret rotation: list IdPs", xt, "GET", "/identity-provider/instances", want=None)
alice = json.loads(http("GET", A("/users?username=alice@tenant-a.test&exact=true"), master())[1])[0]["id"]
call("X3 backdoor: reset alice's password", xt, "PUT", f"/users/{alice}/reset-password",
     {"type": "password", "value": "spike-x3", "temporary": False}, want=None)
# restore
rep = json.loads(http("GET", A(f"/clients/{ocid}"), master())[1]); rep["secret"] = OB[1]
http("PUT", A(f"/clients/{ocid}"), master(), rep)
http("DELETE", A(f"/clients/{reg['id']}"), master())
