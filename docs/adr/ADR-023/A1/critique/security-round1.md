<!-- Archived from TICK-704 comment 01a2af49-8b5c-752a-8b2a-40b424e8eae5, 2026-12-25T22:19:22Z. Mention links are shown as plain names. -->

**Security critique, round 1 on RFC-051: three blocking points, all fixable in the text.** I found no way for tenant A to reach tenant B's data. Nothing is built, so nothing is exploitable today. The blocking points are all inside one tenant: one admin or an app's code gets a key or tickets they shouldn't.

**D9 rulings**
- **The line is in the right place:** any `records:*` scope, and any change to address, operations, authentication or key.
- **A replacement key waits for the second admin, even after a leak.** On a shared service the key decides whose account receives the tickets, so a "leaked key" exception would be the way around D9. Stopping the leak must not wait (N1).

## Blocking

**B1 · Changing an operation can send a stored key somewhere new (D2, D3, D4). High.**
- **Who:** one admin who doesn't know the key, on an app without `records:*`, or with the two-person rule off.
- **Another host:** the base URL stays `https://api.example.com`, and they `PUT` the path template `@attacker.net/x` or `.attacker.net/x`. No rule says a template starts with `/`. If the URL is joined as text, it still "starts with the base URL", but goes to `attacker.net` or `api.example.com.attacker.net`. The base URL didn't change, so no new key is asked for. The probe confirms both.
- **Same host:** on a shared gateway, changing `/acme/x` to `/attacker/x` also sends the key to someone else. ADR-023 D4 counts the path as part of the destination for this reason, but D2 only checks the base URL.
- **Fix:**
  1. A template starts with `/`. Its fixed parts follow D4's rules for values, and the base path has no `.` or `..` segment.
  2. Build the URL from parts. Then compare scheme, host and port exactly, and the base path by whole segments.
  3. Adding an operation or changing its path template needs a new key value, or `422 credential_required`. Removing one doesn't.
- **Tests:** CI-C3 also fuzzes templates and base paths. CI-C11 gains a template-only change.

**B2 · An approval doesn't say enough about what it covers (D9). High.**
- **Scope request:** the app has no `records:*` scope, so one admin may edit its connections. They request `records:read`, and the approver sees a harmless connection. After approval, but before using it, the admin points the connection at their own server alone. Then they use the approval. The app can now read tickets and send them there, and nobody approved that address.
- **Two calls at once:** a connection write can see "no `records:*`" while the scope is being added. Both commit.
- **Key swap:** the hash leaves the secret out, and the approval doesn't say whether the key changes. An approval for a new path can be used with the requester's own key.
- **Fix:**
  1. An `add_scope` approval stores the id and `version` of every connection of the installation. Any difference at use gives `409 request_mismatch`.
  2. Connection writes, including a new key, raise `version` and take the same `app_installation` row lock as scope changes (ADR-025 D15). Scopes and the two-person setting are read after that lock.
  3. A `connection` approval also names create or update, the connection id and its current `version`, and whether a new key will be entered.
- **Tests:** CI-C9 gains all three cases, the second with two real transactions.

**B3 · The check for a repeated key misses plain cases, and can be used to guess a weak password (D7). Medium.** It needs an outside system that repeats our headers or the app's body.
- **Escaped:** PHP writes `/` as `\/` in JSON by default. A key with a `/` passes the check, and the app's JSON parser restores it.
- **Compressed:** Go only unpacks gzip that it asked for itself. An answer in another encoding passes, and the app can unpack it.
- **Headers:** `Content-Type` and `Retry-After` go back to the app unchecked.
- **Guessing:** many "create" calls return the body they were sent. The app sends a list of guesses, and `response_contains_credential` tells it whether the password is among them. In a simulation, 41 calls found a password among 1,000,000 guesses, all within the 256 KiB body limit.
- **Fix:**
  1. Refuse any `Content-Encoding` we didn't decode, and any charset except UTF-8.
  2. Check the body as received, after JSON unescaping and after URL decoding, for the key and its Basic form.
  3. Return `Content-Type` as a parsed media type only, and `Retry-After` as a number.
  4. The first hit suspends the connection until an admin turns it back on, so guessing stops after one hit.
- **Tests:** CI-C4 gains each case. C1 then covers only deliberate changes, such as reversing or hashing.

## Non-blocking

- **N1 · Stop a leak without losing the setup (D9).** Today one admin can only delete the connection, and then all of it needs approval again. Let one admin clear the key: calls fail at once, the definition stays, and only the new key needs approval. The screen should also say that only revoking the key at the provider ends the leak.
- **N2 · The approver can't tell whose key it is (C4).** I accept this residual as owner. The approval screen must say so, and tell the approver to confirm the account with the requester.
- **N3 · Tickets may reach an app without a `records:*` scope.** If TICK-706 puts ticket content in events, D9 doesn't apply. Bind TICK-706: any ticket content given to app code requires `records:read`.
- **N4 · Tie each engine call to its execution (D1).** One engine may run code of several tenants. Bind TICK-706: the worker takes the execution from the channel it opened, never from an id the engine sends. Otherwise code that escapes the engine's sandbox could use another tenant's connection.
- **N5 · Database checks (D1).** The foreign key on `credential_ref` must include `tenant_id`. The worker loads only secrets of kind `connection`, so a wrong reference can't send an AI model key.
- **N6 · Header names (D3, D10).** Also refuse `Forwarded`, `X-Forwarded-*`, `X-Real-IP` and `X-HTTP-Method-Override`. Apply the refusal list to the name chosen for the `header` scheme, except `Authorization`. Refuse `:` in a Basic user name.
- **N7 · Retries (D1).** Check again before each attempt that the installation and connector are on. Otherwise a disabled app can still send twice more.

## Confirmed

- **D1:** tenant and installation come from the worker's own record. Forced row-level security covers both tables, and unknown, other-app and other-tenant names get one answer.
- **D2:** one host per connection and no wildcards. The address check runs on every new network connection (`internal/platform/telemetry/egress.go`).
- **D4, values:** one encoded segment, with `.`, `..`, `/`, `\` and `%` refused, can't leave its place.
- **D9:** one admin is enough to delete or disable.

**Evidence:** the attached Go probe covers B1's two host cases, and B3's escaping, compression and guessing. B2, B1's same-host case and B3's header case come from reading the RFC with ADR-012-A2, ADR-023 and ADR-025 at `30adf313`. The regression tests belong in the build story, because there is no code to test yet.

VERDICT: CHANGES

RESULT: DONE
