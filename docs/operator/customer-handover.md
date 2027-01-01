# The handover check

When our setup work for a customer ends, the customer confirms that nobody of ours kept a way in ([ADR-007-A3](../adr/ADR-007-A3-operators-create-no-ticket-sign-in.md), A3-11; [PLAN-007-A3](../delivery/plan-adr-007-a3.md), "Handover check"). **No customer goes live with real data before the whole check has passed.**

The **staff sign-in server** is the customer's own login system, through which its people sign in. An operator enters its settings at setup. The check compares every one of them, because an operator could enter the customer's real login page and put a server of their own in the other fields. Nobody would notice, and that operator could then sign in as any of the customer's people.

> **A matching `issuer` proves nothing.** The attack worked on Keycloak 26.8.1 with the customer's real `issuer` filled in (TICK-1874). **`tokenUrl`, `jwksUrl` and `userInfoUrl` matter most:** each must be exactly what the customer's own issuer publishes.

## When

**Start only when the setup is finished** and the tenant is `active` (or `suspended`, when you repeat the check of a live customer). If `nava-operator tenant list --state provisioning` lists it, [finish or cancel the setup](onboarding.md#cancel-a-failed-setup) first: whoever holds its key can repeat an unfinished setup, and that makes its first administrator an administrator again, even after you removed them.

| Case | Do the check |
|---|---|
| New customer | When our setup work ends, **before its first real ticket** |
| **Live customer that uses SAML** | **At once.** Don't wait for the release or the 10 working days: its `idpEntityId` is empty if it was set up before setup required it (TICK-1936), unless someone entered it by hand, and it can be corrected in Keycloak today (CTO, TICK-1899) |
| Any other customer that is already live | Within 10 working days after this release is installed. Don't wait for S91 |
| The point about apps and keys | Within 10 working days after S91 is installed. Only this point waits for S91 |
| The staff sign-in server was changed | The whole check again. A passed check counts only for the settings it compared |

## Who

- **Another person than the one who set the customer up** asks and compares. Another account of the same person won't do.
- **The Technical Lead names that person,** and only after [proving who did the setup](#who-set-the-customer-up).
- **We ask the customer's administrator, in writing, through a contact we had before the setup,** such as the one in the contract. Never use an address taken from the platform: it may be the one that was planted.

### Who set the customer up

The tenant's log doesn't say: it shows the actor `onboarding` for the setup. A name on an issue is only a claim. But the tenant id is computed from the operator's id and the setup's `Idempotency-Key`, so only the right pair gives it.

**The Technical Lead** does this, before naming anyone:

1. Take the operator id and the `Idempotency-Key` from the setup's issue, and compute the tenant id:

   ```sh
   python3 -c 'import sys,uuid; print(uuid.uuid5(uuid.UUID("6f1b7c1e-3c52-5d0a-9a53-0e2b6d7a4f10"), sys.argv[1]+"\0"+sys.argv[2]))' '<operator id>' '<idempotency key>'
   ```

   It must print exactly this customer's tenant id.
2. **Look up in Keycloak whose id it is. Don't take the name from the issue:** someone could write a colleague's name beside their own id. In the admin console, realm `nava-operators`: **Users** > search for `id:<operator id>`. For a customer set up before the operators [moved to that realm](operators-realm.md), look in the realm `nava`.
3. Ask that person to confirm on the issue, from their own account, that they did the setup. The id proves which account was used, not who sat at it.

**Nobody has shown who did it** if the key or the id is missing, the tenant id differs, the account is gone, or the person says it wasn't them. Then, or if only one operator is left, **the Technical Lead names someone who had no operator access when the customer was set up.**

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
>    - If it uses SAML: its metadata file, the address where you publish that file (or "we don't publish it"), the identifier (entity ID or audience) it has for our ticket system, and the attribute by which it tells us who a person is. Please also ask your login provider whether the entity ID in that file belongs to your company alone, or whether other customers of the provider have the same one.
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

**`state` must be `active`,** or `suspended` when you repeat the check. If it is `provisioning`, stop: see [When](#when). One row with an empty `email` means that there is no invitation. **No row at all** means a wrong tenant id. Expired invitations count too.

**Close each one the customer didn't name.** This takes two statements in one transaction: the invitation, then its entry in the platform's audit log. Do it once for each invitation. Set the address, then run the first block. Its tag must be exactly `UPDATE 1`; for any other tag, run `ROLLBACK;` and skip the entry. `UPDATE 0` can mean that the person has just signed in with it; the second reading below then shows them as an administrator.

```sql
\set email 'someone@example.com'
BEGIN;
UPDATE pending_invite SET consumed_at = now()
WHERE tenant_id = :'tenant_id'::uuid AND email = :'email' AND consumed_at IS NULL;
```

The tag was exactly `UPDATE 1`; now the entry, with your own operator id in place of `<your operator id>`:

```sql
SET LOCAL ROLE nava_onboard;
INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source)
VALUES (gen_random_uuid(), 'update', 'tenant', (:'tenant_id'::uuid)::text, 'operator:<your operator id>', 'onboarding');
RESET ROLE;
```

The tag was exactly `INSERT 0 1`:

```sql
COMMIT;
```

Any other tag:

```sql
ROLLBACK;
```

This marks the invitation as used. **Because the setup is finished,** nothing can use or renew it any more. Don't delete the row, so that the invitation stays on record. Write the address in the record as closed by hand: the log entry doesn't contain it. To match them later, the invitation's `consumed_at` is exactly the entry's `occurred_at`.

**Always run both readings again,** even if you removed nothing. Go on only when every administrator and every invitation left is one the customer named.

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

**SAML.** Use the metadata file **the customer sent**. Two names look alike: **`entityId` is our own name** in the customer's system, and **`idpEntityId` is the name of the customer's login system.**

> **No SAML customer goes live, or counts as passed, while `idpEntityId` is empty or differs from the `entityID` in that file.** Empty is never accepted, not even if the provider says that it shares its key with nobody: we can't verify that. Without this setting Keycloak doesn't check who issued a sign-in. If the provider signs for several of its customers with one key, people of another one could get in.

**Is the `entityID` this customer's alone?** ([ADR-007-E3](../adr/ADR-007-E3-a4-saml-answer-issuer.md), E3-3.) If the provider gives several customers the same key and the same `entityID`, `idpEntityId` matches and Keycloak still can't tell them apart. So if the answer is "shared", "don't know" or missing, **a match proves nothing:**

- **Send the case to the Security & Multi-Tenancy Reviewer.** Until Security has recorded what else tells the provider's customers apart, a new customer doesn't go live and a live one is suspended.
- **What counts** is something that Keycloak checks at every sign-in, with evidence. The customer's or the provider's word alone isn't enough. Example: a second account at the same provider shows a different signing certificate.

| In Keycloak | Must be exactly |
|---|---|
| **`singleSignOnServiceUrl`** | the `Location` of a `SingleSignOnService` |
| **every `signingCertificate`** | the fingerprint of a signing certificate, see below. One too many is a finding |
| **`idpEntityId`** | the `entityID` of the `EntityDescriptor` in the file. **Never accepted empty** |
| `singleLogoutServiceUrl` | the `Location` of a `SingleLogoutService` |
| `metadataDescriptorUrl` | the address the customer sent. Empty only if it doesn't publish the file |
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

**An empty setting is a finding,** also when nobody did anything wrong: setup accepts a customer without some of them.

| Empty setting | Do |
|---|---|
| The customer's system has a value for it | Fill it in as in [Correcting a wrong sign-in server](#correcting-a-wrong-sign-in-server), then repeat the whole check. **Only then has the customer passed** |
| The customer's system has no value for it either | It may stay empty. Say so in the record |
| `issuer` (OpenID Connect) or `idpEntityId` (SAML) | Never accepted. Setup requires `idpEntityId` since TICK-1936, so a new SAML customer always has one. **A SAML customer set up earlier has this finding** until a person has entered it |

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
**Set up by:** operator id <id>, key <idempotency key>. Computed tenant id: <the same / different / no key>
**Whose id it is:** <user name in Keycloak, and the realm>, confirmed by that person in <link to their comment>. Or: not shown, because <reason>
**Checked by, and the person who compares named by:** <Technical Lead> / <date>
**Asked by / on / through:** <operator> / <date> / <contact, and where we had it from>
**Compared by / on:** <the person named above> / <date and time>
**State of the tenant:** <active / suspended>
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
| **SAML: idpEntityId, never empty** | <`entityID` in the file the customer sent> | | <only `match` passes> |
| **SAML: is the `entityID` this customer's alone?** | <yes / shared / don't know> | | <only "yes", or a link to Security's recorded evidence, passes> |
| SAML: singleLogoutServiceUrl | | | |
| SAML: metadataDescriptorUrl | | | |
| SAML: entityId (our own name) | | | |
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

Also for filling in an empty setting. None of our services can change the settings after the setup, so a person does it in Keycloak.

**1. Suspend the customer,** if it is live: `nava-operator tenant suspend <tenant id> --reason security --reference <issue>`.

**2. Enter the customer's values.** Someone who holds Keycloak's own administrator sign-in, and who **did not set the customer up,** does this. In the admin console, realm `nava`: **Identity providers** > `idp-<tenant id>` > **Settings**, then **Save**.

- **If `tokenUrl` was wrong, the customer makes a new client secret first:** Keycloak sent the old one to the wrong server.
- Keycloak asks for the client secret again when `tokenUrl` or `clientId` changes, and not when you only fill in empty settings. Take a secret from the customer through a channel meant for secrets, never by email or in an issue.
- If the console shows no field for a setting, `idpEntityId` or `metadataDescriptorUrl` for example, put this in place of `<commands>` in the block below: `kc update "identity-provider/instances/idp-$1" -s "config.$2=$3"`. After the tenant id, add the setting's name and its value, each in single quotes.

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
