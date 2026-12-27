"""TICK-1733 re-check (throwaway): today's nava-onboarding secret mints a token that outlives the upgrade.
Run: python -I longtoken.py mint | rotate   (Keycloak 26.8.1 with deploy/compose/keycloak/import, port 18291)"""
import base64, json, sys, time, urllib.error, urllib.parse, urllib.request
KC = "http://localhost:18291"; TEN = 315360000
def http(m, path, tok=None, body=None, form=None):
    h = {"Authorization": "Bearer " + tok} if tok else {}
    d = None
    if form is not None: d = urllib.parse.urlencode(form).encode()
    elif body is not None: d = json.dumps(body).encode(); h["Content-Type"] = "application/json"
    try:
        with urllib.request.urlopen(urllib.request.Request(KC + path, data=d, method=m, headers=h), timeout=30) as r: return r.status, r.read()
    except urllib.error.HTTPError as e: return e.code, e.read()
def tok(realm="nava", **f):
    s, b = http("POST", f"/realms/{realm}/protocol/openid-connect/token", form=f); return s, json.loads(b)
def master(): return tok("master", grant_type="password", client_id="admin-cli", username="admin", password="dev-only-admin")[1]["access_token"]
def ob(sec="dev-only-onboarding-secret"): return tok(grant_type="client_credentials", client_id="nava-onboarding", client_secret=sec)
def claims(t): p = t.split(".")[1]; return json.loads(base64.urlsafe_b64decode(p + "=" * (-len(p) % 4)))
def hdr(t): p = t.split(".")[0]; return json.loads(base64.urlsafe_b64decode(p + "=" * (-len(p) % 4)))
def kids(): return [k["kid"] for k in json.loads(http("GET", "/realms/nava/protocol/openid-connect/certs")[1])["keys"]]
A = "/admin/realms/nava"
KEYS = ("accessTokenLifespan", "ssoSessionMaxLifespan", "ssoSessionIdleTimeout")
if sys.argv[1] == "mint":
    t = ob()[1]["access_token"]
    realm = json.loads(http("GET", A, t)[1]); before = {k: realm[k] for k in KEYS}
    print("1 realm before", before)
    print("2 PUT realm lifetimes as nava-onboarding:", http("PUT", A, t, {**realm, **{k: TEN for k in KEYS}})[0])
    s, r = tok(grant_type="password", client_id="nava-test", username="alice@tenant-a.test", password="dev-only-alice", scope="openid")
    at = r["access_token"]; c = claims(at)
    print("3 sign-in as alice:", s, "lifetime s =", c["exp"] - c["iat"], "aud", c["aud"], "azp", c["azp"], "org", c.get("organization"))
    print("4 restore realm:", http("PUT", A, ob()[1]["access_token"], {**realm, **before})[0])
    m = master(); now = json.loads(http("GET", A, m)[1])
    a, b = dict(realm), dict(now)
    print("5 realm settings differ from before:", [k for k in set(a) | set(b) if a.get(k) != b.get(k)])
    # RFC steps 5 and 6
    oc = json.loads(http("GET", A + "/clients?clientId=nava-onboarding", m)[1])[0]["id"]
    sa = json.loads(http("GET", A + f"/clients/{oc}/service-account-user", m)[1])["id"]
    rm = json.loads(http("GET", A + "/clients?clientId=realm-management", m)[1])[0]["id"]
    role = json.loads(http("GET", A + f"/clients/{rm}/roles/manage-realm", m)[1])
    print("6 remove manage-realm:", http("DELETE", A + f"/users/{sa}/role-mappings/clients/{rm}", m, [role])[0])
    print("7 replace secret:", http("POST", A + f"/clients/{oc}/client-secret", m)[0], "old secret now:", ob()[0])
    print("8 logout-all:", http("POST", A + "/logout-all", m)[0])
    prov = json.loads(http("GET", A + "/components?type=org.keycloak.keys.KeyProvider", m)[1])
    print("9 key providers:", sorted(p["providerId"] for p in prov))
    print("10 token's key still published:", hdr(at)["kid"] in kids())
    open("token.txt", "w").write(at)
else:
    m = master(); at = open("token.txt").read(); kid = hdr(at)["kid"]
    comps = json.loads(http("GET", A + "/components?type=org.keycloak.keys.KeyProvider", m)[1])
    old = [p for p in comps if p["providerId"] == "rsa-generated"]
    print("add new rsa-generated:", http("POST", A + "/components", m, {"name": "rsa-generated", "providerId": "rsa-generated", "providerType": "org.keycloak.keys.KeyProvider", "parentId": old[0]["parentId"], "config": {"priority": ["100"], "algorithm": ["RS256"]}})[0])
    print("delete old:", [http("DELETE", A + "/components/" + p["id"], m)[0] for p in old])
    print("token's key still published:", kid in kids())
