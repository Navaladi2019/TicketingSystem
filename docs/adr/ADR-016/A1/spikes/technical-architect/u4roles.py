"""U4: list realm-management roles in realm nava at the given Keycloak; then try adding
manage-organizations to nava-onboarding's service account. Throwaway."""
import json, sys, urllib.request, urllib.parse, urllib.error
KC = sys.argv[1]


def http(m, u, t=None, body=None, form=None):
    h, d = {}, None
    if t: h["Authorization"] = "Bearer " + t
    if form is not None:
        d = urllib.parse.urlencode(form).encode(); h["Content-Type"] = "application/x-www-form-urlencoded"
    elif body is not None:
        d = json.dumps(body).encode(); h["Content-Type"] = "application/json"
    try:
        with urllib.request.urlopen(urllib.request.Request(u, d, h, method=m), timeout=30) as r:
            return r.status, r.read()
    except urllib.error.HTTPError as e:
        return e.code, e.read()


s, b = http("POST", KC + "/realms/master/protocol/openid-connect/token",
            form={"grant_type": "password", "client_id": "admin-cli", "username": "admin", "password": "dev-only-admin"})
t = json.loads(b)["access_token"]
A = KC + "/admin/realms/nava"
rm = json.loads(http("GET", A + "/clients?clientId=realm-management", t)[1])[0]["id"]
roles = sorted(r["name"] for r in json.loads(http("GET", A + f"/clients/{rm}/roles", t)[1]))
print("server:", json.loads(http("GET", KC + "/admin/serverinfo", t)[1])["systemInfo"]["version"])
print("realm-management roles:", roles)
print("manage-organizations present:", "manage-organizations" in roles, "| view-organizations present:", "view-organizations" in roles)
ra = json.loads(http("GET", A + f"/clients/{rm}/roles/realm-admin/composites", t)[1])
print("realm-admin composite includes manage-organizations:", any(r["name"] == "manage-organizations" for r in ra))
