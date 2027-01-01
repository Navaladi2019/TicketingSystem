# Future enhancements

Ideas worth having that we are not building now, from small improvements to full proposals (RFCs). An entry is a record, not approval: nothing here is planned, and no work starts from it unless the owner asks.

**To add one:** check that it isn't listed yet, then add one row, with the status "decision not taken" and the date. Only a proposal or RFC gets its own folder here. Bugs, security gaps, missed performance budgets and unfinished acceptance criteria don't belong in this list.

| Title | What it gives | Status | Issue | When to look again | RFC (optional) |
|---|---|---|---|---|---|
| File stores that don't speak S3 | A company that runs our product can keep attached files in a store such as Azure Blob | **Decision not taken** (2027-01-01) | TICK-1998 | A client who runs our product has only such a store | |
| A file store for each tenant | Companies that share our hosted copy can each keep their files in their own store | **Decision not taken** (2027-01-01). Needs a security review: stored keys per tenant, and connections to addresses that tenants choose | TICK-1998 | The owner replies `DECISION: each tenant brings its own bucket`, or a client asks for it | |
| Files that arrive by email | A file attached to an incoming email lands on the ticket, checked for viruses like any other | **Decision not taken** (2027-01-01) | TICK-1998 | Attachments are live and customers use tickets by email | |
| Searching inside attached files | People find a ticket by words in its PDFs and documents | **Decision not taken** (2027-01-01) | TICK-1998 | Users ask for it after attachments are live | |
