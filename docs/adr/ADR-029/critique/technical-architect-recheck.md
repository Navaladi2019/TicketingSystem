# Technical Architect, re-check (rev 1), with the Keycloak spike

> Copied from TICK-40, comment `01a2b1c1-c036-7dd5-ba6a-b7c6b0b380ea`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-054 now, and ADR-027 became ADR-029.

**RFC-053 rev 1 re-check (Technical Architect): row 1 is resolved. D3a can be enforced in Keycloak 26.8.1, but only with one user-profile rule that rev 1 doesn't name yet. Without that rule, operators can change their own email today.**

## Row 1 (D10): resolved, confirmed sound

The grant trigger in `tick-40-spike-rev1.txt` covers everything I asked for:
- **Five moves only, per role.** Any other role is refused, the owner included (V17, V18).
- **The request is frozen.** `to_jsonb(NEW) - free` must equal the same on `OLD`.
- **The decision is final once approved** (V11).
- **The trigger writes every time itself.** `decided_at`, `expires_at` (from `approved_minutes`), `ended_at` and `version` all come from `clock_timestamp()`. No caller has a column right on any of them (V8).
- **Approval after 72 h is refused** (V9).

The `decision` CHECK, which ties the filled columns to the state, catches a decision or end column set on the wrong move (V15). My renewal case is now refused twice: there is no right to write the times, and approved→approved is not one of the five moves. My other rev-0 text (D4, D5(b), D7, rows 2a, 3, 3a, 4a) is folded in as I proposed it.

## D3a: Keycloak spike

**Verdict: confirmed sound with one condition.** The condition is that the realm export locks `email` in the declarative user profile with `edit: ["admin"]`. Without that lock, the hypothesis fails today.

**Hypothesis.** The operators' realm can send `name` and `email` only on `nava-operator-cli` and `nava-operator-web`, and no self-service route lets an operator change their own email.

**Pass criterion.** Every self-service route leaves the email unchanged under the lock. The same route changes it in the control. The claims appear only in operator-client tokens.

**Setup.** `quay.io/keycloak/keycloak:26.8.1` (our pin, `deploy/compose/keycloak/Dockerfile:6`), `start-dev`, importing `deploy/keycloak/realm-nava-operators.production.json` at `main` `2c37d069` with these spike-only additions:
- one client scope with three mappers (email, email_verified, full name), attached to the two operator clients only;
- one operator user, with password and TOTP;
- a redirect URI on `nava-operator-web`, whose export lists none.

Functional only, one user, throwaway container (removed).

**What the import gives today (Known).** These are side effects of the import, not settings in our file:
- Keycloak adds the `account` and `account-console` clients.
- The default role gives `manage-account` to every operator created through the admin API.
- `UPDATE_PROFILE` is enabled.
- `UPDATE_EMAIL` is a default feature, with its action disabled.
- `email` is `edit: ["admin","user"]`.

| Route | Control: email editable by the user | With `email` `edit: ["admin"]` |
|---|---|---|
| **R0** token claims | `nava-operator-cli` access token: `email`, `name`, `email_verified=true`, `aud=nava-operator-api`. An `account-console` token carries no `email` | same |
| **R1** Account REST API `POST /realms/nava-operators/account/` | **204, email changed.** This needed an account-console token with the `account` audience and an operator holding the default role. As imported, the token has no `account` audience, so the call gets 401. That is an accident of the replaced built-in scopes, not a control | **400 `error-user-attribute-read-only`**, unchanged |
| **R2** `kc_action=UPDATE_PROFILE` through `nava-operator-web` | **302, email changed.** This works in the realm **exactly as imported**: it is the live route today | field rendered `disabled`; a forged POST with a new email is ignored, unchanged |
| **R3** `kc_action=UPDATE_EMAIL` | refused as imported (the action is disabled). After enabling it: **form shown, email changed** | no form, the action is skipped, unchanged (also with the action enabled) |
| Lock delivered by **realm import**, not the admin API | | imported as `edit: ["admin"]`; R1–R3 unchanged |

**Implications. Add to D3a, for whoever owns the realm export:**
1. **Required.** `realm-nava-operators.production.json` and the compose copy gain a `components` → `org.keycloak.userprofile.UserProfileProvider` entry (`declarative-user-profile`). In it, `email` has `"permissions": {"view": ["admin","user"], "edit": ["admin"]}`. Add this to CI-S8: an operator's `UPDATE_PROFILE` POST with a new email leaves it unchanged.
2. **Same rule for `firstName` and `lastName`.** The approver sees the operator's name, so an operator who could rename themselves could pose as a colleague. It is the same permission mechanism, but I tested only `email` (**Inferred**).
3. **Mappers only on the operator clients' `defaultClientScopes`, never on `defaultDefaultClientScopes`.** That holds as tested (R0).
4. **Defense in depth, non-blocking.** Take `manage-account` and `view-profile` out of `default-roles-nava-operators`, or disable `account-console`. That way the account console stays closed by design, not because of a scope accident.

**Not checked:** brokered first login (the realm has no identity providers) and the admin console. Only operators with realm-admin rights can use the admin console; that is R2's population.

<details><summary>How to rerun (Keycloak 26.8.1, 2026-12-26)</summary>

```
docker run -d --name kc40 -p 58080:8080 -e KC_BOOTSTRAP_ADMIN_USERNAME=admin -e KC_BOOTSTRAP_ADMIN_PASSWORD=<local> \
  -v ./import:/opt/keycloak/data/import quay.io/keycloak/keycloak:26.8.1 start-dev --import-realm
```

Additions to the production realm export (spike only):
```json
"clientScopes": [..., {"name": "nava-operator-identity", "protocol": "openid-connect",
  "attributes": {"include.in.token.scope": "false", "display.on.consent.screen": "false"},
  "protocolMappers": [
    {"name": "email", "protocolMapper": "oidc-usermodel-attribute-mapper", "config": {"user.attribute": "email", "claim.name": "email", "jsonType.label": "String", "access.token.claim": "true", "id.token.claim": "true"}},
    {"name": "email verified", "protocolMapper": "oidc-usermodel-property-mapper", "config": {"user.attribute": "emailVerified", "claim.name": "email_verified", "jsonType.label": "boolean", "access.token.claim": "true"}},
    {"name": "full name", "protocolMapper": "oidc-full-name-mapper", "config": {"access.token.claim": "true", "id.token.claim": "true"}}]}],
// nava-operator-cli and nava-operator-web: defaultClientScopes += "nava-operator-identity"
"components": {"org.keycloak.userprofile.UserProfileProvider": [{"providerId": "declarative-user-profile", "subComponents": {},
  "config": {"kc.user.profile.config": ["<the realm's default profile JSON, with email.permissions = {view:[admin,user], edit:[admin]}>"]}}]}
```

Routes, driven with Python `urllib` through the real login pages (password, then the TOTP form):
- **R1:** auth code with PKCE as `account-console`, `GET /account/?userProfileMetadata=true`, then `POST /account/` with a changed `email`.
- **R2:** `/auth?client_id=nava-operator-web&kc_action=UPDATE_PROFILE`, follow to `login-actions/required-action`, POST the form with a new `email`.
- **R3:** the same with `kc_action=UPDATE_EMAIL`.

After each route, the email is read back as admin (`GET /admin/realms/nava-operators/users?username=op1`) and reset.
</details>

VERDICT: APPROVE. Row 1 is resolved. D3a holds on Keycloak 26.8.1 provided the realm export carries the `email` `edit: ["admin"]` user-profile rule (implication 1). That rule is a condition to state in D3a, not an open item.
