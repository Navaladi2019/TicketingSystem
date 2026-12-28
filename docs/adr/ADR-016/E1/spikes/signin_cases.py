"""TICK-1869 / ADR-016-E1 spike (throwaway), Keycloak 26.8.1. The Technical Architect's inferred points:
a master account without rights, one with read rights only, a one-time code (OTP), ending the session,
and whether the client search by name is exact. Run: python -I signin_cases.py <kcspike dir>"""
import base64, hashlib, hmac, json, struct, sys, time
sys.path.insert(0, sys.argv[1])
from kcspike import http, master, A, KC, loc_id
def p(*a): print(*a, flush=True)
M = f"{KC}/admin/realms/master"; OIDC = f"{KC}/realms/master/protocol/openid-connect"
def signin(user, pwd="pw-1869", **extra):
    s, b, _ = http("POST", OIDC + "/token", form={"grant_type": "password", "client_id": "admin-cli", "username": user, "password": pwd, **extra})
    return s, json.loads(b)
def user(name, **extra):
    s, b, h = http("POST", M + "/users", master(), {"username": name, "enabled": True, "email": name + "@x.test", "firstName": "a", "lastName": "b",
                   "credentials": [{"type": "password", "value": "pw-1869", "temporary": False}], **extra})
    assert s == 201, b
    return loc_id(h)
def admin_role(uid, client, role):
    c = json.loads(http("GET", M + f"/clients?clientId={client}", master())[1])[0]["id"]
    r = json.loads(http("GET", M + f"/clients/{c}/roles/{role}", master())[1])
    return http("POST", M + f"/users/{uid}/role-mappings/clients/{c}", master(), [r])[0]

user("norights"); s, t = signin("norights")
p("S1 account without rights: sign-in", s, "| read users of nava:", http("GET", A("/users?max=1"), t["access_token"])[0])
uid = user("readonly"); admin_role(uid, "nava-realm", "view-users"); s, t = signin("readonly")
p("S2 account with view-users only: sign-in", s, "| read users of nava:", http("GET", A("/users?max=1"), t["access_token"])[0],
  "| create a user:", http("POST", A("/users"), t["access_token"], {"username": "x"})[0])

SECRET = "tick1869secretsecret"
user("withotp", credentials=[{"type": "password", "value": "pw-1869", "temporary": False},
     {"type": "otp", "secretData": json.dumps({"value": SECRET}), "credentialData": json.dumps({"subType": "totp", "digits": 6, "period": 30, "algorithm": "HmacSHA1"})}])
def totp():
    d = hmac.new(SECRET.encode(), struct.pack(">Q", int(time.time()) // 30), hashlib.sha1).digest(); o = d[-1] & 15
    return f"{(struct.unpack('>I', d[o:o+4])[0] & 0x7fffffff) % 10**6:06d}"
p("S3 OTP account, no code:", *signin("withotp")); p("   OTP account, wrong password:", *signin("withotp", "wrong"))
code = totp(); s, t = signin("withotp", totp=code); p("   right code:", s); p("   same code again:", signin("withotp", totp=code)[0])

s, t = signin("admin", "dev-only-admin")
p("S4 before logout, token:", http("GET", A("/users?max=1"), t["access_token"])[0])
p("   logout:", http("POST", OIDC + "/logout", form={"client_id": "admin-cli", "refresh_token": t["refresh_token"]})[0])
p("   access token after logout:", http("GET", A("/users?max=1"), t["access_token"])[0])
s, b, _ = http("POST", OIDC + "/token", form={"grant_type": "refresh_token", "client_id": "admin-cli", "refresh_token": t["refresh_token"]}); p("   renewal after logout:", s, b.decode())

http("POST", A("/clients"), master(), {"clientId": "nava-platform-x"})
p("S5 search nava-platform finds:", [c["clientId"] for c in json.loads(http("GET", A("/clients?clientId=nava-platform"), master())[1])])
