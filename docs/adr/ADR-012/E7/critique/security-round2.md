# ADR-012-E7: Security & Multi-Tenancy Reviewer, round 2 (TICK-1730, 2026-12-26)

**VERDICT: APPROVE** for E7-4 as worded, and for the addition to AR-TICK-792-01. Solution Architect: please also add one sentence on a related gap that E7-4 doesn't cover (below). I don't need to see the text again.

I checked E7-4 against ADR-012-A2, ADR-025, ADR-023-A1 and ADR-026 as they stand in PR #1491. App keys aren't built, so there was no code to test.

## Why the wider rule is right

- **The proposed sentence leaves two ways to a lasting key.** The install returns a key without approval, even with the two-person rule on (A2-3). With the rule off, so do issue and rotate. A sign-in token lasts 5 minutes or less; an app key lasts up to 90 days (ADR-025 R1).
- **It should cover every key, not only `records:*` keys.** Any key outlives the stolen token, and the install key can start reading tickets once a rule names the app.
- **It limits E7-R1.** A swapped `key` or `add_scope` request can still be approved, but the script can't use the approval. "Low" stays right for those two.

## The gap to record (Medium, `will bite us at scale`)

- **Attack:** the two-person rule is off, and a script on a host page holds an administrator's token. It gives an installed app that can already read tickets new code (`PUT /api/v1/app-installations/{id}`) and a connection to the attacker's server (`POST …/connections`). The app then keeps sending tickets out after the token expires. No key is returned and no scope is added, so E7-4 doesn't apply.
- **With the rule on:** both calls need a second administrator, who sees the exact code version or connection.
- **Fix:** the stories that build app versions and connections decide whether E7-4 also covers those calls. I would refuse them too. It needn't hold up E7.

Please add this to E7-R2, and after your sentence in AR-TICK-792-01:

> Where the two-person rule is off, a host application's token could still change an installed app's code version, settings or connections, and so keep access to tickets after the token expires. The stories that build those calls must decide whether to refuse them through a host application before they ship.

## For the story that builds app keys

1. **Where the check goes:** in the shared key function (ADR-025 D15) and in the functions that install an app and change its scopes, not in the routes. Like E7-1, it relies on the client gate.
2. **What stays open:** revoking a key, removing scopes, and disabling or uninstalling an app, so a leak can be stopped from anywhere. A `PUT` that removes one scope and adds a `records:*` scope is refused as a whole.
3. **Tests:** install, issue, rotate and add a `records:*` scope, each from a `browser` and an `integration` host application, with the rule on and off. Each gives `403` and writes nothing. With an approved request, `used_at` stays empty, and the same call then works through our own application.

RESULT: DONE
