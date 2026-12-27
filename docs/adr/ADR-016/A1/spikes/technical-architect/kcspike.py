"""TICK-1733 / RFC-056 spike: replay every Keycloak admin call the adapter makes
(internal/identity/keycloak/*.go), with nava-onboarding's roles swapped as D3/D6
propose, against a scratch Keycloak 26.8.1 that imported deploy/compose/keycloak/import.
Throwaway. Run: python -I kcspike.py <phase>   phase = baseline | swapped | u2 | u5 | u8 | u9
"""
import json, sys, uuid, urllib.request, urllib.parse, urllib.error

KC = "http://localhost:18191"
R = "nava"
OB = ("nava-onboarding", "dev-only-onboarding-secret")
PL = ("nava-platform", "dev-only-platform-secret")
out = []


def http(method, url, token=None, body=None, form=None):
    data, hdr = None, {}
    if token:
        hdr["Authorization"] = "Bearer " + token
    if form is not None:
        data = urllib.parse.urlencode(form).encode()
        hdr["Content-Type"] = "application/x-www-form-urlencoded"
    elif body is not None:
        data = json.dumps(body).encode()
        hdr["Content-Type"] = "application/json"
    req = urllib.request.Request(url, data=data, method=method, headers=hdr)
    try:
        with urllib.request.urlopen(req, timeout=30) as r:
            raw = r.read()
            return r.status, raw, dict(r.headers)
    except urllib.error.HTTPError as e:
        return e.code, e.read(), dict(e.headers)


def token(cid, secret, realm=R):
    s, b, _ = http("POST", f"{KC}/realms/{realm}/protocol/openid-connect/token",
                   form={"grant_type": "client_credentials", "client_id": cid, "client_secret": secret})
    return s, (json.loads(b).get("access_token") if s == 200 else None), b


def master():
    s, b, _ = http("POST", f"{KC}/realms/master/protocol/openid-connect/token",
                   form={"grant_type": "password", "client_id": "admin-cli", "username": "admin", "password": "dev-only-admin"})
    return json.loads(b)["access_token"]


def A(path):
    return f"{KC}/admin/realms/{R}{path}"


def call(label, tok, method, path, body=None, want=None, url=None):
    s, b, h = http(method, url or A(path), tok, body)
    ok = "" if want is None else ("OK " if s in want else "UNEXPECTED ")
    line = f"{ok}{s} {method} {path}  [{label}]"
    if s >= 400:
        line += "  " + b[:140].decode(errors="replace").replace("\n", " ")
    out.append(line)
    print(line, flush=True)
    return s, b, h


def loc_id(h):
    return h.get("Location", "").rstrip("/").split("/")[-1]


def sa_user(m, cid):
    _, b, _ = http("GET", A(f"/clients?clientId={cid}"), m)
    c = json.loads(b)[0]
    _, b, _ = http("GET", A(f"/clients/{c['id']}/service-account-user"), m)
    return c["id"], json.loads(b)["id"]


def rm_roles(m):
    _, b, _ = http("GET", A("/clients?clientId=realm-management"), m)
    rm = json.loads(b)[0]["id"]
    _, b, _ = http("GET", A(f"/clients/{rm}/roles"), m)
    return rm, {r["name"]: r for r in json.loads(b)}


def sa_roles(m, uid, rm):
    _, b, _ = http("GET", A(f"/users/{uid}/role-mappings/clients/{rm}"), m)
    return sorted(r["name"] for r in json.loads(b))


def set_role(m, uid, rm, role, add):
    s, b, _ = http("POST" if add else "DELETE", A(f"/users/{uid}/role-mappings/clients/{rm}"), m, [role])
    assert s == 204, (s, b)


def swap(m):
    """D3: nava-onboarding drops manage-realm, gains manage-organizations."""
    rm, roles = rm_roles(m)
    _, uid = sa_user(m, "nava-onboarding")
    if "manage-organizations" not in roles:
        raise SystemExit("U4-ish: manage-organizations role ABSENT in realm-management")
    have = sa_roles(m, uid, rm)
    if "manage-realm" in have:
        set_role(m, uid, rm, roles["manage-realm"], False)
    if "manage-organizations" not in have:
        set_role(m, uid, rm, roles["manage-organizations"], True)
    print("nava-onboarding roles now:", sa_roles(m, uid, rm))


def unswap(m):
    rm, roles = rm_roles(m)
    _, uid = sa_user(m, "nava-onboarding")
    have = sa_roles(m, uid, rm)
    if "manage-realm" not in have:
        set_role(m, uid, rm, roles["manage-realm"], True)
    if "manage-organizations" in have:
        set_role(m, uid, rm, roles["manage-organizations"], False)
    print("nava-onboarding roles now:", sa_roles(m, uid, rm))


def adapter_sequence(ob, rt, tag):
    """Every adapter route, in setup -> integration -> runtime -> removal order.
    ob = token used for d.onboarding calls; rt = token used for d.runtime calls."""
    m = master()
    T = str(uuid.uuid4())
    org_alias, idp_alias, dom = "t-" + T[:8], "idp-" + T, f"spike-{T[:8]}.test"
    W = {200, 201, 204}
    # findorg / orgdomains: list and search
    call("findorg", ob, "GET", f"/organizations?search={dom}&exact=true&briefRepresentation=false", want={200})
    s, _, h = call("CreateTenantOrg", ob, "POST", "/organizations",
                   {"name": org_alias, "alias": org_alias, "enabled": True, "domains": [{"name": dom, "verified": False}]}, want={201})
    org = loc_id(h)
    call("readBack", ob, "GET", f"/organizations/{org}", want={200})
    call("idp create", ob, "POST", "/identity-provider/instances", {
        "alias": idp_alias, "displayName": "spike", "providerId": "oidc", "enabled": True, "trustEmail": False,
        "storeToken": False, "linkOnly": False, "firstBrokerLoginFlowAlias": "nava-first-broker-login",
        "config": {"clientId": "x", "clientSecret": "x", "clientAuthMethod": "client_secret_post",
                   "authorizationUrl": "https://idp.example.com/auth", "tokenUrl": "https://idp.example.com/token",
                   "useJwksUrl": "true", "jwksUrl": "https://idp.example.com/certs", "validateSignature": "true"}}, want={201})
    call("readIdP", ob, "GET", f"/identity-provider/instances/{idp_alias}", want={200})
    call("mappers list", ob, "GET", f"/identity-provider/instances/{idp_alias}/mappers", want={200})
    call("mapper create", ob, "POST", f"/identity-provider/instances/{idp_alias}/mappers", {
        "name": "nava-idp-email-verified", "identityProviderAlias": idp_alias,
        "identityProviderMapper": "oidc-user-attribute-idp-mapper",
        "config": {"syncMode": "FORCE", "claim": "email_verified", "user.attribute": "nava_idp_email_verified"}}, want={201})
    call("org link idp", ob, "POST", f"/organizations/{org}/identity-providers", idp_alias, want={204})
    call("org idps", ob, "GET", f"/organizations/{org}/identity-providers", want={200})
    # host client (registration endpoint, bearer = onboarding token)
    hc = "spike-host-" + T[:8]
    call("host client register", ob, "POST", "registration", {
        "clientId": hc, "name": hc, "enabled": True, "publicClient": True, "standardFlowEnabled": True,
        "redirectUris": ["https://host.example.com/cb"], "webOrigins": [],
        "attributes": {"pkce.code.challenge.method": "S256", "nava.registered": "true"},
        "defaultClientScopes": ["basic", "nava-idp", "nava-api-audience"], "optionalClientScopes": ["organization"]},
         want={201}, url=f"{KC}/realms/{R}/clients-registrations/default")
    call("host client adopt read", ob, "GET", f"/clients?clientId={hc}", want={200})
    # integration client
    ic = "spike-int-" + T[:8]
    s, b, _ = call("integration register", ob, "POST", "registration", {
        "clientId": ic, "name": ic, "enabled": True, "publicClient": False, "serviceAccountsEnabled": True,
        "redirectUris": [], "webOrigins": [], "attributes": {"nava.registered": "true"},
        "defaultClientScopes": ["basic", "nava-idp", "nava-api-audience", "organization"], "optionalClientScopes": []},
        want={201}, url=f"{KC}/realms/{R}/clients-registrations/default")
    icid = json.loads(b).get("id") if s == 201 else None
    s, b, _ = call("svc account user", ob, "GET", f"/clients/{icid}/service-account-user", want={200})
    sau = json.loads(b)["id"] if s == 200 else None
    call("org list (integration)", ob, "GET", f"/organizations?search={org_alias}&exact=true", want={200})
    call("org add member", ob, "POST", f"/organizations/{org}/members", sau, want={201, 204})
    call("member orgs (onboarding)", ob, "GET", f"/organizations/members/{sau}/organizations", want={200})
    # runtime calls (d.runtime): group tree, membership, user reads/writes
    s, b, _ = call("group-by-path /t", rt, "GET", "/group-by-path/t", want={200})
    top = json.loads(b)["id"]
    s, _, h = call("root group create", rt, "POST", f"/groups/{top}/children", {"name": T}, want={201})
    root = loc_id(h)
    call("group read", rt, "GET", f"/groups/{root}", want={200})
    s, _, h = call("admins create", rt, "POST", f"/groups/{root}/children", {"name": "admins"}, want={201})
    admins = loc_id(h)
    call("children", rt, "GET", f"/groups/{root}/children?briefRepresentation=false", want={200})
    call("bind sa to admins", rt, "PUT", f"/users/{sau}/groups/{admins}", want={204})
    call("group members", rt, "GET", f"/groups/{admins}/members?briefRepresentation=false", want={200})
    # a scratch tenant user, made by the master admin (stand-in for a brokered user)
    s, _, h = http("POST", A("/users"), master(), {"username": f"u-{T[:8]}@{dom}", "email": f"u-{T[:8]}@{dom}", "enabled": True})
    u = loc_id(h)
    call("findByEmail", rt, "GET", f"/users?email=u-{T[:8]}@{dom}&exact=true", want={200})
    call("user read", rt, "GET", f"/users/{u}", want={200})
    call("user groups", rt, "GET", f"/users/{u}/groups", want={200})
    call("federated-identity", rt, "GET", f"/users/{u}/federated-identity", want={200})
    call("invite: add to root", rt, "PUT", f"/users/{u}/groups/{root}", want={204})
    call("member orgs (runtime; groupsync route in prod)", rt, "GET", f"/organizations/members/{u}/organizations", want={200})
    call("SetGroupMembers del", rt, "DELETE", f"/users/{u}/groups/{root}", want={204})
    s, b, _ = http("GET", A(f"/users/{u}"), master())
    raw = json.loads(b); raw["enabled"] = False
    call("DisableUser PUT", rt, "PUT", f"/users/{u}", raw, want={204})
    call("DisableUser logout", rt, "POST", f"/users/{u}/logout", want={204})
    # removal (onboarding)
    call("remove: org members", ob, "GET", f"/organizations/{org}/members", want={200})
    call("remove: users by idp", ob, "GET", f"/users?idpAlias={idp_alias}", want={200})
    call("remove: users by domain", ob, "GET", f"/users?email=@{dom}", want={200})
    call("remove: user read", ob, "GET", f"/users/{u}", want={200})
    call("remove: user groups", ob, "GET", f"/users/{u}/groups", want={200})
    s, b, _ = http("GET", A(f"/identity-provider/instances/{idp_alias}"), ob)
    raw = json.loads(b); raw["enabled"] = False
    call("disableIdP PUT", ob, "PUT", f"/identity-provider/instances/{idp_alias}", raw, want={204})
    call("remove: user delete", ob, "DELETE", f"/users/{u}", want={204})
    call("remove: group delete", ob, "DELETE", f"/groups/{root}", want={204})
    call("remove: idp delete", ob, "DELETE", f"/identity-provider/instances/{idp_alias}", want={204})
    call("remove: org delete", ob, "DELETE", f"/organizations/{org}", want={204})
    # cleanup clients as master
    m = master()
    for cid in (hc, ic):
        _, b, _ = http("GET", A(f"/clients?clientId={cid}"), m)
        for c in json.loads(b):
            http("DELETE", A(f"/clients/{c['id']}"), m)


def main():
    phase = sys.argv[1]
    m = master()
    if phase == "baseline":
        unswap(m)
        _, ob, _ = token(*OB); _, rt, _ = token(*PL)
        adapter_sequence(ob, rt, "baseline")
    elif phase == "swapped":  # U1 + U3: onboarding token for BOTH onboarding and runtime calls
        swap(m)
        _, ob, _ = token(*OB)
        adapter_sequence(ob, ob, "swapped")
    elif phase == "u2":
        swap(m)
        _, ob, _ = token(*OB)
        W = {401, 403}
        call("U2 key provider", ob, "POST", "/components", {"name": "evil-rsa", "providerId": "rsa-generated",
             "providerType": "org.keycloak.keys.KeyProvider", "config": {"priority": ["999"]}}, want=W)
        call("U2 import key (rsa)", ob, "POST", "/components", {"name": "evil-rsa2", "providerId": "rsa",
             "providerType": "org.keycloak.keys.KeyProvider", "config": {"priority": ["999"], "privateKey": ["x"]}}, want=W)
        call("U2 reg policy", ob, "POST", "/components", {"name": "evil-pol", "providerId": "max-clients",
             "providerType": "org.keycloak.services.clientregistration.policy.ClientRegistrationPolicy",
             "subType": "authenticated", "config": {"max-clients": ["9999"]}}, want=W)
        s, b, _ = http("GET", A("/components?type=org.keycloak.services.clientregistration.policy.ClientRegistrationPolicy"), m)
        pol = [c for c in json.loads(b) if c.get("subType") == "authenticated"][0]
        call("U2 reg policy delete", ob, "DELETE", f"/components/{pol['id']}", want=W)
        call("U2 flow create", ob, "POST", "/authentication/flows", {"alias": "evil", "providerId": "basic-flow",
             "topLevel": True, "builtIn": False}, want=W)
        call("U2 flow binding (realm PUT)", ob, "PUT", "", {"browserFlow": "direct grant"}, want=W)
        call("U2 realm PUT registrationAllowed", ob, "PUT", "", {"registrationAllowed": True}, want=W)
        call("U2 events config", ob, "PUT", "/events/config", {"eventsEnabled": False}, want=W)
        call("U2 realm GET", ob, "GET", "", want=None)
        call("U2 keys GET", ob, "GET", "/keys", want=None)
        cid_web = json.loads(http("GET", A("/clients?clientId=nava-web"), m)[1])[0]["id"]
        call("U2 edit nava-web redirect", ob, "PUT", f"/clients/{cid_web}", {"redirectUris": ["https://evil.example/*"]}, want=W)
        call("U2 client-scope create", ob, "POST", "/client-scopes", {"name": "evil", "protocol": "openid-connect"}, want=W)
        # create-client also opens the ADMIN API POST /clients, not only the registration endpoint
        s, _, h = call("create-client: admin POST /clients w/ hardcoded org claim mapper", ob, "POST", "/clients", {
            "clientId": "spike-evil-admin", "publicClient": False, "serviceAccountsEnabled": True, "fullScopeAllowed": True,
            "protocolMappers": [{"name": "fake-org", "protocol": "openid-connect", "protocolMapper": "oidc-hardcoded-claim-mapper",
                                 "config": {"claim.name": "organization", "claim.value": "{\"tenant-a\":{\"id\":\"00000000-0000-4000-8000-0000000000a1\"}}",
                                            "jsonType.label": "JSON", "access.token.claim": "true"}}]}, want=None)
        if s == 201:
            cid = loc_id(h)
            s, b, _ = http("GET", A(f"/clients/{cid}/client-secret"), ob)
            out.append(f"   read new client's secret with onboarding token: {s}")
            print(out[-1])
            if s == 200:
                sec = json.loads(b)["value"]
                ts, tk, _ = token("spike-evil-admin", sec)
                if tk:
                    import base64
                    p = tk.split(".")[1]; p += "=" * (-len(p) % 4)
                    claims = json.loads(base64.urlsafe_b64decode(p))
                    out.append("   token organization claim: " + json.dumps(claims.get("organization")) + "  iss=" + claims["iss"])
                    print(out[-1])
            http("DELETE", A(f"/clients/{cid}"), m)
    elif phase == "u5":
        unswap(m)
        _, t0, _ = token(*OB)
        s, _, h = call("U5 with manage-realm: key provider", t0, "POST", "/components", {"name": "u5-rsa", "providerId": "rsa-generated",
                       "providerType": "org.keycloak.keys.KeyProvider", "config": {"priority": ["1"], "active": ["false"], "enabled": ["false"]}}, want={201})
        if s == 201:
            http("DELETE", A(f"/components/{loc_id(h)}"), m)
        swap(m)
        call("U5 SAME token after role removal: key provider", t0, "POST", "/components", {"name": "u5-rsa-b", "providerId": "rsa-generated",
             "providerType": "org.keycloak.keys.KeyProvider", "config": {"priority": ["1"], "active": ["false"], "enabled": ["false"]}}, want={403})
    elif phase == "u8":
        swap(m)
        cid, _ = sa_user(m, "nava-onboarding")
        _, t0, b = token(*OB)
        import base64
        p = t0.split(".")[1]; p += "=" * (-len(p) % 4)
        c = json.loads(base64.urlsafe_b64decode(p))
        out.append(f"U8 token lifetime exp-iat = {c['exp'] - c['iat']} s, sid={c.get('sid')}"); print(out[-1])
        s, b, _ = http("POST", A(f"/clients/{cid}/client-secret"), m)
        new = json.loads(b)["value"]
        s, _, _ = token(*OB)
        out.append(f"{'OK ' if s in (400, 401) else 'UNEXPECTED '}{s} token with OLD secret right after rotation"); print(out[-1])
        s, _, _ = token(OB[0], new)
        out.append(f"{'OK ' if s == 200 else 'UNEXPECTED '}{s} token with NEW secret"); print(out[-1])
        call("U8 OLD token still accepted by admin API", t0, "GET", "/organizations?max=1", want={200, 401})
        # restore dev secret
        rep = json.loads(http("GET", A(f"/clients/{cid}"), m)[1]); rep["secret"] = OB[1]
        http("PUT", A(f"/clients/{cid}"), m, rep)
    elif phase == "u9":
        swap(m)
        _, ob, _ = token(*OB)
        rm, roles = rm_roles(m)
        alice = json.loads(http("GET", A("/users?username=alice@tenant-a.test&exact=true"), m)[1])[0]["id"]
        W = {403}
        call("U9 map manage-realm (not held)", ob, "POST", f"/users/{alice}/role-mappings/clients/{rm}", [roles["manage-realm"]], want=W)
        call("U9 map realm-admin", ob, "POST", f"/users/{alice}/role-mappings/clients/{rm}", [roles["realm-admin"]], want=W)
        call("U9 map impersonation", ob, "POST", f"/users/{alice}/role-mappings/clients/{rm}", [roles["impersonation"]], want=W)
        call("U9 impersonate", ob, "POST", f"/users/{alice}/impersonation", want=W)
        s, b, _ = http("GET", A("/roles/tenant-admin"), m)
        if s == 200:
            call("U9 map realm role tenant-admin", ob, "POST", f"/users/{alice}/role-mappings/realm", [json.loads(b)], want=None)
            http("DELETE", A(f"/users/{alice}/role-mappings/realm"), m, [json.loads(b)])
        call("U9 map HELD admin role manage-users to alice", ob, "POST", f"/users/{alice}/role-mappings/clients/{rm}", [roles["manage-users"]], want=None)
        http("DELETE", A(f"/users/{alice}/role-mappings/clients/{rm}"), m, [roles["manage-users"]])
        call("R2 reset-password (expected to SUCCEED)", ob, "PUT", f"/users/{alice}/reset-password",
             {"type": "password", "value": "spike-reset-1733", "temporary": False}, want={204})
        call("R2 credentials list", ob, "GET", f"/users/{alice}/credentials", want=None)
    fails = [l for l in out if l.startswith("UNEXPECTED")]
    print(f"\n== {phase}: {len(out)} lines, {len(fails)} unexpected")


if __name__ == "__main__":
    main()
