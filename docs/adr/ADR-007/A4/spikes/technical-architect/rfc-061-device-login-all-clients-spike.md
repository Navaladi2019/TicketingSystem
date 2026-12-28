> Archived from TICK-1874, comment `01a2ba58-40cc-70bb-a2d4-c884831e2b00`, 2026-12-28T01:51:15Z. Author: Technical Architect.

## Spike: device login and CIBA on `nava-web` and every other client

**Verdict:** device login and CIBA are off for every client, in both realm files. They can't be used to get round the client gate with a `nava-web` token today.
**Pass criterion (set before the run):** for every client, device login answers `unauthorized_client` and CIBA answers `Client not allowed OIDC CIBA Grant`, for public clients and, with their secret, for confidential ones.

**Setup:**
- Two throwaway `quay.io/keycloak/keycloak:26.8.1` containers in `start-dev`, each importing one realm file unchanged from `main@2b58b279`: the dev file (`deploy/compose/keycloak/import/realm-nava.json`) and the production file (`deploy/keycloak/realm-nava.production.json`).
- The production realm has `sslRequired: all`. In its container only, I set that to `none` through the admin API, so the requests could be made over plain HTTP. Both containers were removed afterwards.

**Results:**
```
dev realm file
  nava-web (public)   device: 400 unauthorized_client: Client is not allowed to initiate OAuth 2.0 Device Authorization Grant
                      device + PKCE: same | ciba: 401 invalid_grant: Client not allowed OIDC CIBA Grant
  nava-test, account, account-console, admin-cli, security-admin-console (public): same two answers
  nava-platform, nava-groupsync, nava-onboarding (confidential, with their dev secrets):
                      device: 400 unauthorized_client: Client is not allowed to initiate OAuth 2.0 Device Authorization Grant
                      ciba: 401 invalid_grant: Client not allowed OIDC CIBA Grant
  stored attributes, every client: oauth2.device.authorization.grant.enabled = absent,
                      oidc.ciba.grant.enabled = absent, standard.token.exchange.enabled = absent
production realm file (sslRequired switched to none in the container)
  nava-web (public)   device: 400 unauthorized_client: Client is not allowed to initiate OAuth 2.0 Device Authorization Grant
                      ciba: 401 invalid_grant: Client not allowed OIDC CIBA Grant
  every other public client: same; stored attributes: all absent
```

**Not tested:**
- The confidential clients of the production file, because their secrets aren't in the repo. That file sets their switches no differently from the dev file.
- `nava-api` and `broker` in either file, because there was no usable secret.

CI-N21 will cover all of these on the running stack.

**Rerun:** use the same container command as in my first report, with each realm file in turn. Then run the script below with `KC_ADMIN_PASSWORD` set.

<details><summary>navaweb.py</summary>

```python
# RFC-061 rev 1 re-check: device login and CIBA on nava-web and every other client, dev and production realm files.
import base64, hashlib, json, os, secrets, sys
import requests

def pkce():
    v = secrets.token_urlsafe(48)
    return base64.urlsafe_b64encode(hashlib.sha256(v.encode()).digest()).rstrip(b"=").decode()

for label, port, path in (("dev", 28681, "import/realm-nava.json"), ("production", 28682, "import-prod/realm-nava.production.json")):
    KC = f"http://127.0.0.1:{port}"; OIDC = KC + "/realms/nava/protocol/openid-connect"
    adm = requests.post(KC + "/realms/master/protocol/openid-connect/token", data={"grant_type": "password", "client_id": "admin-cli", "username": "admin", "password": os.environ["KC_ADMIN_PASSWORD"]}).json()["access_token"]
    clients = requests.get(KC + "/admin/realms/nava/clients", headers={"Authorization": "Bearer " + adm}).json()
    print(f"== realm file: {label} ({path})")
    for c in clients:
        a = c.get("attributes", {})
        sw = {k: a.get(k) for k in ("oauth2.device.authorization.grant.enabled", "oidc.ciba.grant.enabled", "standard.token.exchange.enabled")}
        # Device: with and without PKCE (pkce attr may require it); public clients send no secret.
        d1 = requests.post(OIDC + "/auth/device", data={"client_id": c["clientId"], "scope": "openid"})
        d2 = requests.post(OIDC + "/auth/device", data={"client_id": c["clientId"], "scope": "openid", "code_challenge": pkce(), "code_challenge_method": "S256"})
        ci = requests.post(OIDC + "/ext/ciba/auth", data={"client_id": c["clientId"], "scope": "openid", "login_hint": "alice@tenant-a.test"})
        def e(r):
            try: j = r.json(); return f"{r.status_code} {j.get('error')}: {(j.get('error_description') or '')[:70]}"
            except Exception: return f"{r.status_code}"
        print(f"  {c['clientId']:24s} public={c.get('publicClient')!s:5s} stored={sw}")
        print(f"      device: {e(d1)} | device+pkce: {e(d2)} | ciba: {e(ci)}")
```
</details>
