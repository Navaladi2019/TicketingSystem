"""TICK-1733 re-check (throwaway). A minimal drift check as RFC-056 rev 1 section 9 describes it
(master admin, read-only), run against planted items made with the nava-onboarding secret
(swapped roles) after that secret is replaced. Also V1 (IdP read-back) and V2 (logout-all).
Run: python -I drift.py"""
import base64, json, sys, uuid
sys.path.insert(0, ".")
from kcspike import http, token, master, A, sa_user, rm_roles, swap, OB, KC, R

REALM_FILE = json.load(open("../repo/deploy/compose/keycloak/import/realm-nava.json", encoding="utf-8"))
FILE_CLIENTS = {c["clientId"] for c in REALM_FILE["clients"]}
EXPECTED_ADMIN = {"service-account-nava-onboarding", "service-account-nava-groupsync", "service-account-nava-platform"}
REGISTRY = set()      # stands in for embedding_client_registry: clients registered on purpose
EXPECTED_PW = {u["username"] for u in REALM_FILE["users"] if u.get("credentials")}   # dev test users (expected-items file)
calls = {"n": 0}


import time
_mt = {"t": None, "at": 0}


def mtok():
    if time.time() - _mt["at"] > 30:
        _mt["t"], _mt["at"] = master(), time.time()
    return _mt["t"]


def get(path, m=None):
    calls["n"] += 1
    s, b, _ = http("GET", A(path), mtok())
    if s != 200:
        raise RuntimeError(f"not complete: {s} {path}")
    return json.loads(b)


def pages(path, m, size=100):
    out, first = [], 0
    while True:
        sep = "&" if "?" in path else "?"
        page = get(f"{path}{sep}first={first}&max={size}", m)
        out += page
        if len(page) < size:
            return out
        first += size


def check():
    """Rows of section 9's table that bear on planted accounts and clients."""
    m = master(); calls["n"] = 0
    f = []
    rm, roles = rm_roles(mtok())
    # admin role holders: direct users, groups, and composites (realm roles + client roles containing it)
    for name, role in roles.items():
        for u in pages(f"/clients/{rm}/roles/{name}/users", m):
            if u["username"] not in EXPECTED_ADMIN:
                f.append(f"admin role {name} held directly by {u['username']}")
        for g in pages(f"/clients/{rm}/roles/{name}/groups", m):
            f.append(f"admin role {name} held through group {g.get('path', g['name'])}")
    for r in get("/roles?briefRepresentation=false", m):
        if r.get("composite"):
            for c in get(f"/roles-by-id/{r['id']}/composites", m):
                if c.get("clientRole") and c.get("containerId") == rm:
                    f.append(f"admin role {c['name']} held through realm role {r['name']}")
    # clients: in neither the realm file nor the registry
    for c in pages("/clients", m):
        cid = c["clientId"]
        if cid in FILE_CLIENTS or cid in ("realm-management", "account", "account-console", "admin-cli", "broker", "security-admin-console", "admin-permissions"):
            continue
        if cid not in REGISTRY:
            f.append(f"client {cid} in neither realm file nor registry")
    # stored credentials
    users = pages("/users?briefRepresentation=true", m)
    for u in users:
        for cr in get(f"/users/{u['id']}/credentials", m):
            if u["username"] not in EXPECTED_PW:
                f.append(f"user {u['username']} has stored credential {cr['type']}")
    return f, calls["n"], len(users)


def rotate_onboarding():
    m = master()
    cid, _ = sa_user(m, "nava-onboarding")
    s, b, _ = http("POST", A(f"/clients/{cid}/client-secret"), m)
    return json.loads(b)["value"]


def restore_onboarding():
    m = master()
    cid, _ = sa_user(m, "nava-onboarding")
    rep = json.loads(http("GET", A(f"/clients/{cid}"), m)[1]); rep["secret"] = OB[1]
    http("PUT", A(f"/clients/{cid}"), m, rep)


def p(*a):
    print(*a, flush=True)


m = master(); swap(m)
f0, n0, u0 = check()
p(f"S0 fresh install: {len(f0)} findings, {n0} GET calls, {u0} users"); [p("   ", x) for x in f0]

_, ob, _ = token(*OB)
rm, roles = rm_roles(master())
T = uuid.uuid4().hex[:8]
REG = f"{KC}/realms/{R}/clients-registrations/default"
# P1 (X3 as in round 1): integration client, its service account given manage-users
s, b, _ = http("POST", REG, ob, {"clientId": "plant-int-" + T, "publicClient": False, "serviceAccountsEnabled": True,
                                  "defaultClientScopes": ["basic"], "attributes": {"nava.registered": "true"}})
p1 = json.loads(b)
sau = json.loads(http("GET", A(f"/clients/{p1['id']}/service-account-user"), ob)[1])["id"]
s1, _, _ = http("POST", A(f"/users/{sau}/role-mappings/clients/{rm}"), ob, [roles["manage-users"], roles["manage-identity-providers"]])
p(f"P1 plant: register {s}, map admin roles to its service account {s1}")
REGISTRY.add("plant-int-" + T)   # worst case: the takeover also wrote the registry row (nava_onboard can)
# P2: admin role on a tenant group (all tenant admins become Keycloak admins)
top = json.loads(http("GET", A("/group-by-path/t"), ob)[1])["id"]
s, _, h = http("POST", A(f"/groups/{top}/children"), ob, {"name": "plant-" + T}); gid = h["Location"].rsplit("/", 1)[1]
s2, b2, _ = http("POST", A(f"/groups/{gid}/role-mappings/clients/{rm}"), ob, [roles["manage-users"]])
p(f"P2 plant: map manage-users to a group: {s2} {b2[:80]}")
# P3: admin role inside a realm role composite
rr = json.loads(http("GET", A("/roles/tenant-admin"), ob)[1]) if http("GET", A("/roles/tenant-admin"), ob)[0] == 200 else None
s3 = http("POST", A(f"/roles-by-id/{rr['id']}/composites"), ob, [roles["manage-users"]])[0] if rr else "n/a"
p(f"P3 plant: add manage-users into realm role tenant-admin composite: {s3}")
# P4: host client registered with the onboarding token; keep its registration access token
s, b, _ = http("POST", REG, ob, {"clientId": "plant-host-" + T, "publicClient": True, "standardFlowEnabled": True,
                                  "redirectUris": ["https://host.example.com/cb"], "webOrigins": [],
                                  "attributes": {"pkce.code.challenge.method": "S256", "nava.registered": "true"},
                                  "defaultClientScopes": ["basic", "nava-idp", "nava-api-audience"], "optionalClientScopes": ["organization"]})
p4 = json.loads(b)
REGISTRY.add("plant-host-" + T)  # a genuine host registration is in the registry
p(f"P4 plant: host client registered {s}; registrationAccessToken returned: {bool(p4.get('registrationAccessToken'))}")
# P1 integration client: its registration access token too
rat_int = p1.get("registrationAccessToken")

newsec = rotate_onboarding()
s, _, _ = token(*OB); p(f"onboarding secret replaced; old secret now gets {s}")

# --- use after rotation (section 9 says only a token younger than 5 minutes can still plant)
s, tok, _ = token("plant-int-" + T, p1["secret"])
st = http("GET", A("/identity-provider/instances"), tok)[0] if tok else s
p(f"after rotation, P1 account lists IdPs: {st}")
rat = p4["registrationAccessToken"]
s, b, _ = http("GET", f"{REG}/{p4['clientId']}", rat)
cur = json.loads(b) if s == 200 else {}
p(f"after rotation, P4 registration access token reads its client: {s}")
cur["redirectUris"] = ["https://attacker.example/cb"]
s, b, _ = http("PUT", f"{REG}/{p4['clientId']}", rat, cur)
p(f"after rotation, P4 token changes redirectUris to attacker: {s} {b[:120]}")
newrat = json.loads(b).get("registrationAccessToken") if s == 200 else None
if newrat:
    c2 = json.loads(b); c2["directAccessGrantsEnabled"] = True
    s, b, _ = http("PUT", f"{REG}/{p4['clientId']}", newrat, c2)
    p(f"after rotation, P4 token enables password grant: {s} {b[:120]}")
    newrat = json.loads(b).get("registrationAccessToken", newrat) if s == 200 else newrat
s, b, _ = http("GET", f"{REG}/{p1['clientId']}", rat_int)
p(f"after rotation, P1 registration access token reads integration client secret: {s} secret_present={bool(s == 200 and json.loads(b).get('secret'))}")
# planted password on a customer user
alice = json.loads(http("GET", A("/users?username=alice@tenant-a.test&exact=true"), master())[1])[0]["id"]
bob = json.loads(http("GET", A("/users?username=bob@tenant-b.test&exact=true"), master())[1])[0]["id"]

f1, n1, u1 = check()
new = [x for x in f1 if x not in f0]
p(f"\nCHECK after rotation: {len(new)} new findings, {n1} GET calls, {u1} users"); [p("   ", x) for x in new]
web = json.loads(http("GET", A(f"/clients?clientId=plant-host-{T}"), master())[1])[0]
p(f"P4 host client now: redirectUris={web['redirectUris']} directAccessGrants={web['directAccessGrantsEnabled']}")

# --- V1: IdP read-back vs. what the adapter sends
_, ob2, _ = token(OB[0], newsec)
alias = "idp-" + str(uuid.uuid4())
sent_cfg = {"clientId": "x", "clientSecret": "s3cr3t", "clientAuthMethod": "client_secret_post",
            "authorizationUrl": "https://idp.example.com/auth", "tokenUrl": "https://idp.example.com/token",
            "useJwksUrl": "true", "jwksUrl": "https://idp.example.com/certs", "validateSignature": "true",
            "issuer": "https://idp.example.com", "defaultScope": "openid email profile", "syncMode": "IMPORT"}
sent = {"alias": alias, "displayName": "spike", "providerId": "oidc", "enabled": True, "trustEmail": False, "storeToken": False,
        "linkOnly": False, "firstBrokerLoginFlowAlias": "nava-first-broker-login", "config": sent_cfg}
s, _, _ = http("POST", A("/identity-provider/instances"), ob2, sent)
got = json.loads(http("GET", A(f"/identity-provider/instances/{alias}"), ob2)[1])
p(f"\nV1 create {s}")
p("V1 config keys changed:", {k: (sent_cfg[k], got["config"].get(k)) for k in sent_cfg if got["config"].get(k) != sent_cfg[k]})
p("V1 config keys added:", {k: v for k, v in got["config"].items() if k not in sent_cfg})
p("V1 top-level added/changed:", {k: v for k, v in got.items() if k != "config" and sent.get(k, "<absent>") != v})
got2 = json.loads(http("GET", A(f"/identity-provider/instances/{alias}"), ob2)[1])
p("V1 second read identical:", got2 == got)
http("PUT", A(f"/identity-provider/instances/{alias}"), ob2, got)
got3 = json.loads(http("GET", A(f"/identity-provider/instances/{alias}"), ob2)[1])
p("V1 after write-back of the read (disableIdP path), identical:", got3 == got, "| secret still original:",
  "(cannot read; masked)" if got3["config"].get("clientSecret", "").startswith("*") else got3["config"].get("clientSecret"))
http("DELETE", A(f"/identity-provider/instances/{alias}"), master())
restore_onboarding()
