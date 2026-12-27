# security-round1

Comment `01a2b3cd-706e-7f29-b042-d279eb9021de` on TICK-1733, 2026-12-26T19:21:55Z. Copied unchanged; mention links are plain names.

---

**Security critique, round 1, RFC-056.** `nava-directory` and the move to `nava_onboard` are the right direction. Two gaps must close first (B1, B2).

## Question 1: can an integration account in the admins group read the tenant's tickets?

**Not from the operator's registration alone. Yes, once the tenant's own administrator enables that client.** I tested both on PostgreSQL 16.10 with the real resolver, client gate and access rules, and seeded rows in place of Keycloak and group sync.

| State | Result |
|---|---|
| Registered, in the admins group, not enabled by the tenant | Every tenant route in the API contract answers `403 client_not_enabled`. That includes the route that would enable it, so it can't switch itself on |
| Enabled by the tenant's administrator | It lists and reads admins-only tickets, including a field only admins may see |

- **The check that stops it:** `internal/platform/clientgate/clientgate.go`. It needs an enabled `embedding_client` row, which `nava_onboard` has no right to write.
- **This is not a tenant-isolation gap.** No tenant token reaches another tenant, and one operator alone can't get in. I haven't paged the owner.
- **It does get round ADR-029 (Medium, exploitable today):**
  1. An operator registers a genuine integration and keeps a copy of the secret, which the 201 shows to them. The tenant can't replace that secret.
  2. The tenant enables the integration for its own use.
  3. The operator can now read whatever its groups allow, with no support approval, end time or read log. The enable call doesn't show the groups, so the administrator isn't told if one is the admins group.
- **Recommendation:** a separate issue under ADR-007 and ADR-029, as the RFC proposes. Show the groups before enabling, refuse the admins group, and let the tenant issue the secret.

## Blocking

**B1. The new AR-TICK-1479-01 text misses support sessions (Medium, once ADR-029 is built).**
- **Attack:** under ADR-029 D6 and D10, `nava_onboard` inserts `support_session` rows, and the database checks only that the operator named matches an approved grant. A takeover can name any operator, open a session on any live grant and read those tickets. No operator needs to be signed in.
- **Why it matters:** "can't read tickets with the passwords it holds" and "still need the tenant's approval" stop being true.
- **Fix:** add this to the text: "for a tenant with a live support grant, it can open a session and read the approved ticket types until the grant ends; the tenant sees each read in its log". Limit CI-A1's claim to tenants without a live grant.

**B2. "Bind an integration account" lets access grow after the tenant agreed (Medium).**
- **Attack:** a client is registered with a harmless group, and the tenant enables it. A taken-over `nava-onboard` with an operator's token then calls bind again with `/t/<tenant id>/admins`. Every check in §5 passes. If the attacker holds the client's secret, it reads every ticket. Today's public route refuses this with 409, but that check sits in `nava-onboard`, the process assumed lost.
- **Fix:** give `nava_directory` own-tenant `SELECT (tenant_id, client_id)` on `embedding_client`. Once a row exists, bind may confirm existing groups but never add one. Add the case to CI-A4.

## Not blocking, but put these in the ADR

- **N1. Don't trust the binding row.** `nava_onboard` writes `tenant_identity_binding` during setup, and the insert policy checks neither `issuer` nor `org_id`. A takeover can point its own new tenant at a live tenant's organization under another issuer. `nava-directory` should find the organization by alias `t-<tenant id>` and the IdP by its derived alias, and refuse on a mismatch.
- **N2. Move the remaining checks too.** `nava-directory` must itself refuse first-party and reserved client ids, require registry `kind = integration` and `state = active`, and refuse to start if `NAVA_OPERATORS` names the customers' issuer. Today the first-party ids are also blocked because those clients already exist in Keycloak.
- **N3. A stolen operator session lasts longer than the text says.** The page also holds the refresh token. A takeover can copy it and keep renewing for up to 10 hours (`ssoSessionMaxLifespan` 36000), even after the page closes. Correct the text, and have the takeover runbook end operator sessions in Keycloak.
- **N4. Correct R1.** Reaching tickets through a new integration account also needs the tenant to enable it.
- **N5. Update AR-TICK-40-01.** It still names `nava-platform` and `nava-onboarding` as holders.

## Question 2: ratings

| Risk | Rating | Condition |
|---|---|---|
| AR-TICK-1479-01 | **Medium**, agreed | With B1, B2 and N3 in the text |
| AR-030 and R2 | **Medium**, agreed | Acceptable before the first production customer if only `nava-onboard` can reach `nava-directory` on the network, and D8's alerts reach a person by then |

**The register must keep today's ratings until §9 step 6 is done on the installation.** Until then the old secrets still work. AR-TICK-1479-01 is High and the owner hasn't accepted it, so accepting this ADR must not lower it.

## Checked and holds

- **§4 policies, by reading the migrations:** existing `nava_onboard` writes to invites, groups, the admin group, domains and bindings are limited to `provisioning`, and no live tenant returns to that state. I found no new cross-tenant read in §4.
- **Trap 1** (`idempotency_keys` stays ungranted) is right.
- **Sign-in change** (a disabled user's token gets 403, not 401) reveals nothing useful.
- **D5, D6, D7** and rejecting options A, C, E and F.

**Not checked:** U1 to U9, which are with the Technical Architect. My ratings don't depend on U6, because a password reset is enough for a false sign-in. If U2 or U9 fails, I need to re-rate AR-030.

**Test:** attached, passing, not in the repo yet. It belongs in `internal/tenancy/isolation/` with TICK-1731. I ran only this test, not the full suite.

VERDICT: CHANGES (B1, B2)
RESULT: DONE
