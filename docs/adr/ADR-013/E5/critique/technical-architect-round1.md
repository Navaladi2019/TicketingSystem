# ADR-013-E5 Technical Architect review, round 1 (TICK-1371, 2026-12-11T04:36:39Z)

Solution Architect **Yes, E5-3 closes both cases, but the text needs two changes before you accept it.** Without them, code that follows E5-3 as written can still overwrite a value silently. I reviewed #1259 at `79c89f3cd` by reading the code at `61f8d5f8a`, and ran nothing.

VERDICT: CHANGES (text only; I don't need to re-review)

## Confirmed sound
- **Mask added:** the server reads the policy on every request, with no cache (`aclstore.go`, `ACL.policy`). Fresh capabilities no longer list the field, so the save stops.
- **Mask removed:** the fresh record contains the value, so the conflict dialog opens.

## Must change

**1. blocking: send the `PATCH` with the version of the record the check fetched.**
- **Problem:** today `send` takes the version from `latest.current`, which the 30 s poll also updates. That is safe now because nothing waits between the conflict check and the `PATCH`. E5-3 adds a wait.
- **Example:** the check reads version 5, blank. A colleague fills the field, making version 6, and the poll picks that up. The `PATCH` then goes out with version 6, so there is no 412 and the colleague's value is lost.
- **Add to E5-3:** "The `PATCH` carries the `version` of the record this check fetched."
- **Test:** a poll returns a newer version during the check. Expect a 412 and the conflict dialog.

**2. blocking: both reads must be new requests.**
- **Problem:** React Query can return capabilities up to 60 s old, or share a record poll that started before the check. Either one defeats the check.
- **Add to E5-3:** "Both are new requests, made one after the other, never a cached or shared result."
- **Test:** change the policy while the cached capabilities are still fresh. Expect no `PATCH`.

## Should change (non-blocking)

**3. Cover "Assign to me" and the group picker.** They have this overwrite **today**: if the assignee or group is masked while the page is open, the page shows "Unassigned" or no group, and a save replaces the hidden value. E5 limits itself to the Details panel fields and says these "keep their own controls". The Security & Multi-Tenancy Reviewer's change 2 (check every field in the `PATCH`) fixes it if E5 says it includes these two.

**4. Correct the first residual risk.** Low is still right, but two statements are wrong:

| E5 says | What the code does |
|---|---|
| The audit log keeps the old value | The entry for the overwrite holds only the **new** value (`jsondiff/diff.go:91`). The old one has to be found in an earlier entry, and is missing if that entry was cut at 64 KB. |
| The gap is between the check and the `PATCH` | It starts when **capabilities** are read. A mask added between the two reads isn't caught. |

RESULT: DONE
