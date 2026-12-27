# Connect a company's sign-in system

With a connection, people at one company sign in to a tenant's support page with their work account (ADR-017 D11, ADR-017-E3). Only the operator adds or changes one. The tenant's administrators see a list of them, without the technical settings.

A session through a company lasts at most 8 hours; one through an emailed code lasts 7 days.

## Which kind

| | A customer company's own | The tenant's own |
|---|---|---|
| `customer_id` | the customer company's id | left out |
| Who uses it | people at that company's accepted mail domains | anyone the button is shown to |
| `listed`: show the button to everyone | not allowed | your choice, off by default |
| `sso_only`: no more emailed codes for that company | your choice, off by default | not allowed |
| `admits_new_people`: let in someone who was never invited | not allowed; the accepted domains decide | required, `true` or `false` |

A customer company has one enabled connection at a time.

## Add one

You need the operator's token ([onboarding.md](onboarding.md)) and `nava-onboard`'s address.

1. **The tenant needs a support address first** ([support-portal.md](support-portal.md)); the callback address is built from it.
2. **Ask the company** for its issuer address and a client id, and for a client secret if its system gives one.
3. **Create the connection:**

   ```sh
   curl -sS -X POST "$ONBOARD/api/v1/operator/external-connections" \
     -H "Authorization: Bearer $OPERATOR_TOKEN" -H 'Content-Type: application/json' -d '{
       "tenant_id": "<tenant id>",
       "customer_id": "<customer company id>",
       "label": "Sign in with Example Ltd",
       "issuer": "https://login.example.com/tenant",
       "client_id": "<client id>",
       "client_secret_ref": "example-ltd"
     }'
   ```

4. **Give the company the `callback_url` from the answer** as the redirect address. It is null while the tenant has no live support address, and changes when the tenant gets another one.
5. **Try one sign-in.** Nothing before it checks the issuer, the client id or the secret. If it fails, the reason is in `nava-portal`'s log ([support-portal.md](support-portal.md#why-a-company-sign-in-was-refused)).

If the company gave you a client secret, put its file in place before step 3 ([support-portal.md](support-portal.md#5-secrets-of-connected-companies)).

Repeating the same call is safe: it answers 200 and writes nothing.

- **`issuer`** is stored exactly as you send it, and must be exactly what the company's system calls itself, trailing slash included. Copy the `issuer` value from its `/.well-known/openid-configuration` page. It must be `https`, in ASCII characters only, with no query, fragment or user name, on a host with public addresses only, port 443 or 8443. We don't read the company's settings here, so a wrong address shows at the first sign-in.
- **`client_secret_ref` is the secret's name, never the secret:** lower-case letters, digits, `.`, `_` and `-`, at most 100. The API answers and stores that name. The audit log says only that it changed.
- **Who can see what in the audit log:** people in the tenant with `audit.read` can see a connection's issuer and client id there, but never the secret's name.

## Issuers shared by many organisations

Google (`https://accounts.google.com`) and Microsoft personal accounts sign in people of every organisation. So these are refused with 422 `shared_issuer`:

| | Google | Microsoft personal accounts |
|---|---|---|
| A customer company's own | allowed | refused |
| The tenant's own, `admits_new_people` false | allowed | allowed |
| The tenant's own, `admits_new_people` true | refused | refused |

For a company on Microsoft Entra ID, use the issuer with that company's own tenant id.

**You can always switch a connection off.** A `PUT` that leaves it disabled is never refused with `shared_issuer`, also when its issuer joined our list of shared ones after you made it. Switching it on again is refused, and so is any change that leaves it on. An upgrade that adds an issuer to the list doesn't switch connections off: read the upgrade note, find them in the list and disable them.

## Change one

`PUT /api/v1/operator/external-connections/{id}` takes the whole document, with `If-Match` set to the `ETag` you last got. **A field you leave out goes back to its default:** leaving out `client_secret_ref` removes it, and leaving out `enabled` turns the connection on.

| To | Do | Effect |
|---|---|---|
| Stop a company's sign-in | `"enabled": false` | Everyone signed in through it is out at their next request |
| End emailed codes for a company | `"sso_only": true` | Everyone at its domains who signed in with a code is out at their next request |
| Move to another issuer or client id | Possible until someone has signed in; then 409 `connection_in_use` | Disable this one and add another |

**Disabling an `sso_only` connection lets that company's people use emailed codes again.** To cut everyone at the company off, switch the customer company off.

A connection never moves to another customer company, and is never deleted.

## If it is refused

| Code | Meaning |
|---|---|
| 422 `invalid_external_connection` | `errors[].pointer` names the field. `/issuer`: not public `https`, not ASCII, or the name did not resolve within 5 seconds |
| 422 `shared_issuer` | See above |
| 409 `connection_exists` | The same customer company, issuer and client id are there with other values. Change that one with `PUT` |
| 409 `connection_already_enabled` | Disable the company's other connection first |
| 409 `connection_in_use` | Someone has signed in through it |
| 412 `version_conflict` | Someone changed it since. Read the list again; `version` is there |
| 501 | You called `nava-core`; the routes are on `nava-onboard` |
