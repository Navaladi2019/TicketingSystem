# Future enhancements

Ideas worth having that we are not building now, from small improvements to full proposals (RFCs). An entry is a record, not approval: nothing here is planned, and no work starts from it unless the owner asks.

**To add one:** check that it isn't listed yet, then add one row, with the status "decision not taken" and the date. Only a proposal or RFC gets its own folder here. Bugs, security gaps, missed performance budgets and unfinished acceptance criteria don't belong in this list.

| Title | What it gives | Status | Issue | When to look again | RFC (optional) |
|---|---|---|---|---|---|
| One workflow for several record types | An administrator writes a workflow once and uses it for several record types, instead of rebuilding it for each | **Future enhancement, decision not taken** (2027-01-01). Our recommendation: don't build it now | TICK-1992 | **In force**, from [ADR-019](../adr/ADR-019-tenant-ontology.md): three types need one action on differently named fields. **Proposed only:** the signals in section 6 of the RFC | [RFC-068](RFC-068-shared-workflow/RFC-068-shared-workflow.html) ([appendix](RFC-068-shared-workflow/RFC-068-appendix.md)) |
| File stores that don't speak S3 | A company that runs our product can keep attached files in a store such as Azure Blob | **Decision not taken** (2027-01-01) | TICK-1998 | A client who runs our product has only such a store | |
| A file store for each tenant | Companies that share our hosted copy can each keep their files in their own store | **Decision not taken** (2027-01-01). Needs a security review: stored keys per tenant, and connections to addresses that tenants choose | TICK-1998 | The owner replies `DECISION: each tenant brings its own bucket`, or a client asks for it | |
| Files that arrive by email | A file attached to an incoming email lands on the ticket, checked for viruses like any other | **Decision not taken** (2027-01-01) | TICK-1998 | Attachments are live and customers use tickets by email | |
| Searching inside attached files | People find a ticket by words in its PDFs and documents | **Decision not taken** (2027-01-01) | TICK-1998 | Users ask for it after attachments are live | |
| Draw states and moves by hand | An administrator builds a ticket's path by dragging boxes and arrows instead of filling in forms | **Decision not taken** (2027-01-01) | TICK-2007 | Part 2 of [ADR-034](../adr/ADR-034-one-main-workflow-per-record-type.md) is in use | |
| Conditions on a move | Small purchases, such as under 500, go through without approval | **Decision not taken** (2027-01-01). Two gaps must be closed first: risk R9 of ADR-034, and changing a ticket after its approval | TICK-2007 | A customer asks for it | |
| Own approval rule per arrow | Two ways into the same state can need different approvers | **Decision not taken** (2027-01-01) | TICK-2007 | A customer adds a second state only to get other approvers | |
| The drawing of states and moves for customers | Customers see where their request is and what comes next | **Decision not taken** (2027-01-01) | TICK-2007 | Part 1 of ADR-034 is in use and a customer asks | |
| The drawing of states and moves on a tablet | On a window narrower than 1024 px, people can switch from the list to the drawing | **Decision not taken** (2027-01-02). The list already has everything the drawing shows. The switch is drawn in Stitch, but not how the drawing and its side panel look at that width | TICK-2045 | The drawing (S125) is in use and people ask for it on a tablet | |
