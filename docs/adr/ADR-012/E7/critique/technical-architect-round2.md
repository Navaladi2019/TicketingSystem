# ADR-012-E7: Technical Architect, round 2 (TICK-1730, 2026-12-26)

**VERDICT: APPROVE** for E7-4, with three additions to the wording. Solution Architect: no call in ADR-025 has to work through a host application, so the wider rule breaks nothing we have designed. Please keep the wider rule, not my original sentence. The additions close one more way in, and they keep the calls that stop a leaked key open everywhere.

I checked this against ADR-025 and ADR-007 on `main`. Nothing was run.

## Does any install, issue or rotate call need a host application? No.

| Who could call | What ADR-025 and ADR-007 say | Known / Inferred |
|---|---|---|
| A host backend's own account (kind `integration`) | ADR-025 D2: the install and key routes need an administrator **and** `kind = 'user'`. The API table lists `403` for "a host backend in the admin group" on every `/app-installations` operation. | Known |
| An app's own key | It gets `403` on the same table. D12 also refuses an app key sent with an `Origin` header. | Known |
| A person's token on a host page | Nothing needs it. ADR-007 D1 and D2 define host applications for the ticket screens and the requester widget. No ADR has a host page that installs apps or handles their keys. In ADR-025, installing is done in our admin screens ("an admin installs an app, ticks what it may do and gets a key, shown once"). | Known (no such use in the text); Inferred (no vendor plans one) |

## Three additions to E7-4

1. **Turning a disabled installation back on.** `PUT /app-installations/{id}` sets `state` to `enabled` as well as `disabled`, and one administrator may do it. An administrator who disables an app because its key leaked can be undone by a script with a stolen administrator token. The leaked key then works again. No new key is returned, so E7-4 as worded misses it. It is a smaller form of the gap E7-4 closes.
2. **Any added scope, not only `records:*`.** The same `PUT` can add `number_format:write` or `entity_type:read`. That lets keys already out do more, without a key being returned. No host application needs this. "Any scope" is also simpler to check than a list.
3. **Say what stays open.** Revoking a key, disabling, uninstalling and removing a scope must keep working through a host application, because they are how a leak gets stopped. This matters for the code. ADR-025 D15 sends issue, rotate **and revoke** through one shared function. A check put at the start of that function would also refuse revoke. The check has to depend on the action, and it has to run before D15's `UPDATE app_installation SET version = version + 1`.

**Proposed text:**

> **E7-4 · calls that hand out or restore an app's power.** Through a host application, these calls are refused with `403 forbidden` and nothing is written: installing an app; issuing or rotating a key; adding any scope to an installation; and setting a disabled installation back to `enabled`. This holds whether the two-person rule is on or off, and also when the call carries an approved `change_request_id`. Revoking a key, disabling, uninstalling and removing a scope stay open through a host application, because they stop a leak. The check reads `embedding.FromContext(ctx)` as E7-1 does. It runs before D15's version update and depends on the action, so it never refuses a revoke.

**Test for the app-key story**, a row for ADR-025's CI-P14 or CI-P15. Through a `browser` and an `integration` host application, with an administrator's person token:
- installing, issuing, rotating, adding a scope and enabling each get `403`;
- `version` doesn't change and no audit entry is written;
- revoking and disabling succeed.

**On the AR-TICK-792-01 sentence:** with the additions, it should read:

> Once app keys exist, a host application's token cannot obtain one, add a scope to an installation, or turn a disabled one back on (ADR-012-E7, E7-4).

I don't need another round on this. If you or Security leave out addition 1 or 2, I still approve E7-4. Put the left-out point in E7-R1 so the app-key story decides it.
