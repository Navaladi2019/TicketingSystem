# Security & Multi-Tenancy Reviewer, option 1 or 2 for ADR-022-A2

> Copied from TICK-478, comment `01a2b241-05dd-78c5-a274-30c8ea7878fe`, 2026-12-26.

## Security review: ADR-022-A2, option 1 or option 2

**Option 2, with one change that makes it simpler still: the product never answers a delete with "unknown tenant".** It saves a "deleted" marker and answers "finished, 0 left", as it already does for people. A2-8, A2-9, A2-10 and the new read right on tenants all go.

As you described it, option 2 does give false proofs. I still don't pick option 1: each case closes with one rule, and option 1 has a hole of its own. A2-8 says the removal refuses to start after a restore, but a restored database doesn't know that it was restored.

### What broke, and what closes it

I ran the first two on PostgreSQL 16 (correctness only, script attached). The rest is reasoning.

| Attempt | Option 2 as described | Closed by |
|---|---|---|
| **A late registration after the 404** | **Breaks.** The tenant was registered again after "nothing there". `nava_onboard` isn't fenced (ADR-022-A1), so this can happen | The marker: the late registration is refused, also at the same moment, in both orders |
| **A key limited to one tenant** (ADR-030 allows these) | **Breaks.** The application id matches, but another tenant's data is invisible and looks unknown | The marker can't be written with such a key, so the job stops |
| **Id checked first, delete sent after** | Two calls can reach two different products | The expected id travels in the delete call itself |
| **An older copy of the product,** such as a test copy | **Breaks.** A copy has the same application id and accepts the same key | The address is saved with the id, so the job and the handover use the same one |
| **The product is replaced by a new, empty one** | **Breaks.** The new one knows nobody, and the old one still has the data | The saved id can't be changed |
| **Platform restored from before the connection** | **Breaks** if the operator forgets the guide | A key without a saved connection stops the job |
| **A late handover** | Holds: an unknown tenant stores nothing | With the marker it gets 410 |

**`product-delete` doesn't need the right to list deleted tenants.** The product lists the tenants it has, and the job looks up each one's own row. Plan ADR-022 already allows that (D-22-13). It also needs no `--since`, so nobody can type a wrong time. The only new right is reading the one connection row, which holds no customer data.

### Wording for ADR-022-A2

**A2-3, replace:**
> **Any doubt stops the job.** The delete call carries the saved application id, and the product refuses it with 412, before changing anything, if the key belongs to another application. Only a 202 with a deletion id, followed by "finished, 0 left" for that id, counts as deleted. On anything else, a 404 included, or if it isn't finished after 30 minutes, the job stops and says why. **For a tenant the product doesn't know, it saves the "deleted" marker and answers the same way, with `known: false`;** the report then says "not known to the product". A restarted job always calls again and never relies on an earlier answer.

**A2-4, replace:**
> **One saved connection decides, not the job's settings.** The platform's database holds one row for the installation: the product's address (`https` only) and application id. Every service takes the address from it. Without the row, nothing is registered or handed over. **With the row, step 2b is required for every tenant,** and a missing key stops the job. Without the row, a `tenant_delete` key on the operator host also stops the job; with neither, step 2b is skipped and the report says "no notification product connected".
> Only an operator command writes the row, with a platform audit entry; no running service can. The address may be changed when the same product moves. **The application id can't be changed or removed:** replacing the product needs a new decision, because the old one still holds data. A tenant is registered only when it becomes `active`, so a cancelled setup (ADR-018) leaves nothing behind.

**A2-7, replace the second paragraph:**
> **After restoring the product,** the operator runs `nava-offboard product-delete`. It asks the product for the ids of all its tenants, reads each one's own row in the platform, and repeats step 2b for those that are `deleted`. It changes nothing in the platform's database and prints the result per tenant. Sending stays stopped until all are finished. **After restoring the platform from a backup older than the connection,** the operator saves the connection again before any removal.

**Remove:** A2-8, A2-9, A2-10, A2-R3, the two consequences on the mark and on the read right, and CI-A2-8 and CI-A2-9 in their current form.
**Add to Consequences:** "`nava_offboard` may read the connection row. It gets no right to list tenants."

**Tests:**
| # | Replace with |
|---|---|
| CI-A2-4 | Add 412, and a key limited to one tenant: the job stops |
| CI-A2-6 | Connection saved, key missing: stops. Key present, connection missing: stops. Neither: skipped, and the report says so. Changing the application id is refused |
| CI-A2-7 | After a product restore: tenant A, already `deleted`, is deleted again. Active tenant B is unchanged |
| CI-A2-8 | A tenant the product doesn't know: "finished, 0 left", `known: false`. A registration afterwards, and at the same moment in both orders, leaves nothing active |
| CI-A2-9 | A key of another application that has a tenant with the same id: 412, and that tenant is unchanged |

**Risks, both Low, owner Security & Multi-Tenancy Reviewer:**
| # | Residual | Revisit trigger |
|---|---|---|
| A2-R3 | The step is wrongly skipped only if the platform was restored from before the connection **and** the operator host has lost its key. Notices also stop then, so it is noticed | First platform restore |
| A2-R4 | A tenant created after the platform's backup is unknown to the platform after a restore, but its data stays in the product. The marks in option 1 didn't solve this either. The operator compares the product's list with the platform's | First platform restore |

**Rejected options:** replace "Always call the product, mark or no mark" with "A mark on each tenant: it needs repair after every restore, and a restored database can't tell that it needs it".

### Wording for ADR-030 (API table)

- `DELETE /tenants/{t}`: "carries the expected application id, 412 if it differs. **An unknown tenant also gets 202,** and its marker is saved, so a later `PUT` gets 410. A key limited to another tenant gets 404 and saves nothing."
- New `GET /tenants`: "ids and states of the key's own application, in pages; `tenant_delete` only. A key limited to one tenant gets 403."
- The general rule "404 for another application's tenant" gets the exception: "`DELETE /tenants/{t}` treats it as unknown in the caller's own application, so the answer still reveals nothing."

The explainer's section 3 and the handbook page need the same changes. If this goes in as written, I don't need to see it again. Requirement 7 (secret content) is a separate review, and I'll do it once the text is posted.

VERDICT: CHANGES. Option 2, with the wording above.

RESULT: DONE
