# Future enhancements

Ideas worth having that we are not building now, from small improvements to full proposals (RFCs). An entry is a record, not approval: nothing here is planned, and no work starts from it unless the owner asks.

**To add one:** check that it isn't listed yet, then add one row, with the status "decision not taken" and the date. Only a proposal or RFC gets its own folder here. Bugs, security gaps, missed performance budgets and unfinished acceptance criteria don't belong in this list.

| Title | What it gives | Status | Issue | When to look again | RFC (optional) |
|---|---|---|---|---|---|
| A tenant's own logic for who gets asked to approve | A company decides with its own app who is asked first for an approval, for example by shift or region, instead of "take turns" or "least busy" | **Future enhancement, decision not taken** (2027-01-01). The port is shaped for it in [ADR-032](../adr/ADR-032-approvals-on-tickets.md). **Three conditions for its design:** (1) The answer is checked again when it arrives, under the ticket's lock, against candidates worked out then, not against the list that was sent. (2) It is bound to the request and the stage, and accepted only while the request is `pending` at that stage, and only once: the first valid answer wins. (3) The app adapter never sees `tx`; for example `Pick` only reads, and the core writes `approval_turn` | TICK-1997 | Installed apps (ADR-026) are built, or a tenant asks for it | [RFC-066, section 18](../adr/ADR-032/rfc/RFC-066-approvals-on-tickets.md#18-who-gets-asked) |
