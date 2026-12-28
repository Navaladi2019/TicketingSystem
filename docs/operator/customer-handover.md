# The handover check

When our setup work for a customer ends, the customer confirms that nobody of ours kept a way in ([ADR-007-A3](../adr/ADR-007-A3-operators-create-no-ticket-sign-in.md), A3-11; [PLAN-007-A3](../delivery/plan-adr-007-a3.md), "Handover check"). **No customer goes live with real data before the whole check has passed.**

The **staff sign-in server** is the customer's own login system, through which its people sign in. An operator enters its settings at setup. The check compares every one of them, because an operator could enter the customer's real login page and put a server of their own in the other fields. Nobody would notice, and that operator could then sign in as any of the customer's people.

> **A matching `issuer` proves nothing.** The attack worked on Keycloak 26.8.1 with the customer's real `issuer` filled in (TICK-1874). **`tokenUrl`, `jwksUrl` and `userInfoUrl` matter most:** each must be exactly what the customer's own issuer publishes.

## When

| Case | Do the check |
|---|---|
| New customer | When our setup work ends, **before its first real ticket** |
| Customer that is already live | Within 10 working days after this release is installed. Don't wait for S91 |
| The point about apps and keys | Within 10 working days after S91 is installed. Only this point waits for S91 |
| The staff sign-in server was changed | The whole check again. A passed check counts only for the settings it compared |

## Who

- **An operator who did not set the customer up** asks and compares.
- **Our records don't name the operator who did.** The tenant's log (`nava-operator tenant history <tenant id>`, or `GET /api/v1/operator/tenants/{tenant}/audit`) shows the actor `onboarding` for the setup. It names an operator (`operator:<id>`) only for later changes, such as a suspension. So take the name from the issue the setup was ordered on, and have the Technical Lead confirm it. If nobody can show who did the setup, or only one operator is left, **the Technical Lead names someone who had no operator access when the customer was set up.**
- **We ask the customer's administrator, in writing, through a contact we had before the setup,** such as the one in the contract. Never use an address taken from the platform: it may be the one that was planted.

## The steps, in this order

### 1. Ask for the customer's values

Send this message. **It contains none of our values, and nobody may add them,** not even when the customer asks: it might only repeat them.

> Subject: Please confirm your ticket system before you start using it
>
> Hello \<name\>,
>
> Before you work with real tickets, we check together that only your own people can get in. Please send us the following. **Read it from your own systems, not from ours, and not from earlier messages from us.**
>
> 1. **Administrators:** the name and email address of everyone who should administer your ticket system, and of anyone you want invited as one.
> 2. **Email domains** of the people who sign in.
> 3. **Your login system:**
>    - If it uses OpenID Connect: the issuer address and the client ID it has for our ticket system. If your system has a sign-out address for us, send that too.
>    - If it uses SAML: its metadata file, the identifier (entity ID or audience) it has for our ticket system, and the attribute by which it tells us who a person is.
> 4. **Your own websites** that show our ticket pages, and **companies** whose people may sign in to your support page: the ones you asked us to connect.
> 5. **Apps** that you installed, and which of your administrators made each key. \<Leave this point out until S91 is installed.\>
>
> Please don't send passwords, client secrets or keys. We'll never ask for them in this check.

| No answer | What follows |
|---|---|
| After 5 working days | Send a reminder |
| After 10 working days | Ask a second contact we had before the setup |
| A new customer | It doesn't go live |
| A live customer, after 15 working days | Tell Security, who records its staff sign-in server as **High** until the check has passed. Ask again every quarter. We don't suspend a customer for not answering |

### 2. Remove administrators and invitations that aren't the customer's

**This comes before every comparison.** An open invitation makes someone an administrator at their first sign-in, which could be after you checked the list.

**Read the administrators.** This needs Keycloak's own administrator password:

```sh
read -rs KEYCLOAK_ADMIN_PASSWORD; export KEYCLOAK_ADMIN_PASSWORD   # never inline: it would land in shell history
KEYCLOAK_URL=<keycloak admin URL> node tools/realm-upgrade/realm-upgrade.mjs --show-staff-sign-in <tenant id>
```

Use `https://` for any remote `KEYCLOAK_URL`. The command only reads. On exit 1 it names what it couldn't read and prints nothing else; that is never a pass. The administrators are listed under `Administrators:`.

**Remove each one the customer didn't name,** in Keycloak's admin console, realm `nava`:

1. **Users** > the person > **Enabled** off.
2. The same person > **Sessions** > **Logout all sessions**.
3. The same person > **Groups** > leave `/t/<tenant id>/admins`.

They lose access at the latest with the next group sync, 5 minutes later. If this leaves no administrator, add the customer's own one only **after** step 4 has passed.

**Read the unused invitations** as the database superuser, `pgadmin`. **No other account will do:** the rest see no invitations and no error, which looks like "none".

```sh
docker compose exec postgres sh -c \
  'export PGPASSWORD="$(cat /run/pg_superuser_password)"; \
   exec psql -h /var/run/postgresql -U pgadmin -d nava "$@"' \
  sh -v ON_ERROR_STOP=1 -v tenant_id=<tenant id>
```

```sql
SELECT t.id, t.state, i.email, i.expires_at, i.expires_at <= now() AS expired
FROM tenants t
LEFT JOIN pending_invite i ON i.tenant_id = t.id AND i.consumed_at IS NULL
WHERE t.id = :'tenant_id'::uuid
ORDER BY i.email;
```

One row with an empty `email` means that there is none. **No row at all** means a wrong tenant id. Expired invitations count too, because repeating an unfinished setup renews them.

**Close each one the customer didn't name.** Set the address, then run the first block. Its tag must be exactly `UPDATE 1`; only then run `COMMIT`, otherwise `ROLLBACK`.

```sql
\set email 'someone@example.com'
BEGIN;
UPDATE pending_invite SET consumed_at = now()
WHERE tenant_id = :'tenant_id'::uuid AND email = :'email' AND consumed_at IS NULL;
```

```sql
COMMIT;
```

This marks the invitation as used, so it can't be used or renewed any more. Don't delete the row: repeating an unfinished setup would create it again. Write in the record that you closed it by hand, because the database doesn't say so.

**Run both readings again.** Go on only when every administrator and every invitation left is one the customer named.

### 3. Read what Keycloak has now

Run `--show-staff-sign-in <tenant id>` again and keep the whole output for the record. Compare with this output, never with what the operator typed at setup.

- `(empty)` = Keycloak has no value for this setting.
- `\u` followed by four characters inside an address = a character that looks like another one or can't be seen. **That is always a finding.**
- The last line is the **fingerprint**. It changes when any setting changes, so it names the version of the settings that you compared. (The client secret isn't shown and isn't part of it.)

### 4. Compare each setting, character by character

**OpenID Connect.** Read the published settings from the issuer **the customer sent**, never from the one we stored:

```sh
curl -fsS --proto '=https' '<issuer the customer sent>/.well-known/openid-configuration'
```

If the issuer ends in `/`, don't add a second one. If this fails, ask the customer; don't try our stored address.

| In Keycloak | Must be exactly |
|---|---|
| **`tokenUrl`** | `token_endpoint` |
| **`jwksUrl`** | `jwks_uri` |
| **`userInfoUrl`** | `userinfo_endpoint` |
| `authorizationUrl` | `authorization_endpoint` |
| `logoutUrl` | `end_session_endpoint` |
| `issuer` | `issuer`, and that must be what the customer sent |
| `metadataDescriptorUrl` | the address you just read |
| `clientId` | **the client ID the customer sent.** With Google, for example, everything else is the same for all customers |

**SAML.** Use the metadata file **the customer sent**:

| In Keycloak | Must be exactly |
|---|---|
| **`singleSignOnServiceUrl`** | the `Location` of a `SingleSignOnService` |
| **every `signingCertificate`** | the fingerprint of a signing certificate, see below. One too many is a finding |
| `singleLogoutServiceUrl` | the `Location` of a `SingleLogoutService` |
| `metadataDescriptorUrl` | the address where the customer publishes this file |
| `entityId` | **the identifier the customer's system has for us,** as the customer sent it. In Keycloak this is our own name, not the `entityID` in the customer's file |
| `principalType`, `principalAttribute` | the attribute the customer named. Both empty = the `NameID` |

Fingerprints of the certificates in the file, in the form the tool prints:

```sh
tr -d ' \r\n\t' < metadata.xml | grep -oE 'X509Certificate>[A-Za-z0-9+/=]+' | cut -d'>' -f2 | while read -r c; do
  echo "$c" | base64 -d | openssl x509 -inform DER -noout -fingerprint -sha256
done
```

It prints them in the file's order. Only those in a `KeyDescriptor` with `use="signing"`, or without `use`, inside the `IDPSSODescriptor` count.

**Both types:**

- **Email domains:** exactly those the customer sent.
- **The first administrator's address and unused invitations:** only people the customer named (step 2).
- **`Other settings`:** `validateSignature` is `"true"`, `syncMode` is `"IMPORT"` and, for OpenID Connect, `useJwksUrl` is `"true"`. Setup always writes these. Ask Security about any setting you can't explain.

**An empty setting is a finding.** It may stay empty only if the customer's own system has no value for it either, and the record says so. **A missing `issuer` is never accepted.**

### 5. The customer's other points

List what is switched on, as `pgadmin`, as in step 2:

```sql
SELECT 'host application' AS what, r.display_name AS name, c.client_id AS id, NULL AS issuer
FROM embedding_client c JOIN embedding_client_registry r USING (client_id)
WHERE c.tenant_id = :'tenant_id'::uuid AND c.state = 'enabled'
UNION ALL
SELECT 'company connection', label, client_id, issuer
FROM external_connection
WHERE tenant_id = :'tenant_id'::uuid AND enabled
ORDER BY 1, 2;
```

- **Host applications:** each is one the customer asked for. Its administrator switches off any other.
- **Company connections:** each is one the customer asked for. Switch off any other: [company-connections.md](company-connections.md#change-one).
- **Apps and keys, once S91 is installed:** the customer's administrator confirms that one of its own administrators made every app and every live key, and revokes the others. Never ask for a key: [support-app-keys.md](support-app-keys.md).

### 6. Record the result

Fill in [the form](#the-form) on the customer's handover issue. **Every setting and every point gets a result.** A line without one means that the check hasn't passed.

| Result | What follows |
|---|---|
| **Everything matches** | Passed. The customer may go live |
| **Something doesn't match** | Tell Security the same day. A new customer doesn't go live. **Suspend a live one** and correct the settings, as below |

The staff sign-in server is rated **High until the customer has passed, then Low.** Low needs all three: every setting compared, with what Keycloak has now, by someone other than the person who did the setup.

## The form

Copy the lines for the customer's type. `Result` is `match`, `finding`, or `empty, and the customer has none`.

```markdown
**Handover check:** <customer>, tenant <tenant id>
**Set up by:** <operator>, shown by <issue, or the Technical Lead's confirmation>
**Asked by / on / through:** <operator> / <date> / <contact, and where we had it from>
**Compared by / on:** <operator who did not do the setup> / <date and time>
**Fingerprint of the settings:** <last line of the tool's output>

| Setting or point | The customer's value | In Keycloak | Result |
|---|---|---|---|
| Administrators | | | |
| Administrators removed | | | |
| Unused invitations | | | |
| Invitations closed by hand | | | |
| Email domains | | | |
| First administrator's address | | | |
| OpenID Connect: tokenUrl | | | |
| OpenID Connect: jwksUrl | | | |
| OpenID Connect: userInfoUrl | | | |
| OpenID Connect: authorizationUrl | | | |
| OpenID Connect: logoutUrl | | | |
| OpenID Connect: metadataDescriptorUrl | | | |
| OpenID Connect: issuer | | | |
| OpenID Connect: clientId | | | |
| SAML: singleSignOnServiceUrl | | | |
| SAML: signingCertificate, one line for each | | | |
| SAML: singleLogoutServiceUrl | | | |
| SAML: metadataDescriptorUrl | | | |
| SAML: entityId | | | |
| SAML: principalType | | | |
| SAML: principalAttribute | | | |
| Other settings, one line for each | as setup writes it | | |
| Host applications | | | |
| Company connections | | | |
| Apps and live keys (once S91 is installed) | | | |

**Result:** passed / not passed, told Security on <date>
```

Attach the tool's whole output.

## Correcting a wrong sign-in server

None of our services can change it for a live customer, so a person does it in Keycloak.

**1. Suspend the customer,** if it is live: `nava-operator tenant suspend <tenant id> --reason security --reference <issue>`.

**2. Enter the customer's values.** Someone who holds Keycloak's own administrator sign-in, and who **did not set the customer up,** does this. In the admin console, realm `nava`: **Identity providers** > `idp-<tenant id>` > **Settings**, then **Save**.

- **The customer makes a new client secret first.** Keycloak asks for the secret again when the token address or the client ID changes, and it sent the old one to the wrong server. Take the new one through a channel meant for secrets, never by email or in an issue.
- If the console shows no field for `metadataDescriptorUrl`, set it with this in place of `<commands>` in the block below: `kc update "identity-provider/instances/idp-$1" -s "config.metadataDescriptorUrl=$2"`, and add the address after the tenant id.

**3. End all sessions of the customer's accounts, and look for accounts that aren't right.** The same person does this. Run this block once with each of the two commands below in place of `<commands>`:

```sh
docker compose exec -T keycloak sh -c '
  cd /opt/keycloak/bin && KCADM_CONFIG=$(mktemp) || exit 1
  trap "rm -f \"\$KCADM_CONFIG\"" EXIT; trap "exit 1" HUP INT TERM
  kc() { verb=$1; shift; ./kcadm.sh "$verb" "$@" --config "$KCADM_CONFIG" -r nava </dev/null; }
  KC_CLI_PASSWORD="$KC_BOOTSTRAP_ADMIN_PASSWORD" ./kcadm.sh config credentials --config "$KCADM_CONFIG" \
    --server http://localhost:8080 --realm master --user "$KC_BOOTSTRAP_ADMIN_USERNAME" </dev/null >/dev/null 2>&1 || { echo "sign-in failed"; exit 1; }
  org=$(kc get organizations -q "search=t-$1" -q exact=true --fields id --format csv --noquotes)
  linked=$(kc get users -q "idpAlias=idp-$1" -q max=100000 --fields id --format csv --noquotes) &&
  members=$(kc get "organizations/${org:?no such customer}/members" -q max=100000 --fields id --format csv --noquotes) || exit 1
  accounts=$(printf "%s\n%s\n" "$linked" "$members" | sort -u | grep .)
  <commands>
' sh <tenant id>
```

- **End the sessions:**

  ```sh
  for id in $accounts; do kc create "users/$id/logout" && echo "signed out $id" || echo "FAILED $id"; done
  ```

  Every account must say `signed out`. An access token that was already issued works for up to 5 more minutes; the suspension refuses it meanwhile.

- **List the accounts linked through this provider:**

  ```sh
  for id in $linked; do kc get "users/$id" --fields username,email,firstName,lastName,enabled,createdTimestamp; kc get "users/$id/federated-identity" --fields identityProvider,userId,userName; done
  ```

  `createdTimestamp` is in milliseconds since 1970. `userId` is the person's identifier in the login system.

Go through the list with Security and the customer. The customer checks from its own system that every person is one of its people and that `userId` is that person's identifier. **Delete every account that isn't right** (**Users** > the person > **Action** > **Delete**). A right account may have been used through the wrong server as well, and nothing in Keycloak shows that. So the customer also looks in its audit log for changes that its people didn't make.

**4. Repeat the whole check** against the new settings, with a new form and a new fingerprint. The operator who does the handover check does this, not the person who entered the values. If one person could do both, the Technical Lead names a second.

**5. Lift the suspension only after the check has passed:** `nava-operator tenant reactivate <tenant id> --reason incident_resolved --reference <issue>`.
