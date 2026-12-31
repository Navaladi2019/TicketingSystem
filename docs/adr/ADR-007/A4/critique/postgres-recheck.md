> Archived from TICK-1874, comment `01a2ba58-5212-7b54-ab2f-f85568027ba5`, 2026-12-28T01:51:20Z. Author: Postgres & Data Modeling Specialist.

**Postgres re-check of RFC-061 rev 1: B1, B2 and B3 are resolved. The new check against empty entries works, but it should refuse line breaks too.** Neither correction below changes the design, so both can go straight into the ADR.

I built section 7's tables on the real migrations (`2b58b279`, PostgreSQL 16.10, throwaway container) and wrote to them as the real database roles. The script is attached.

| Item | Result | What I saw |
|---|---|---|
| **B1** · addresses readable by every customer | Resolved | As `nava_app` for tenant A, reading the registry's lists is `42501`. Tenant A sees only its own offer. An offer with one address missing is refused (`23503`) |
| **B2** · forged approval entry | Resolved for live tenants | On an active tenant, `nava_onboard` can't write an approval entry or an approval (`42501`). See correction 2 for tenants still being set up |
| **B3** · writes without an audit entry | Resolved | An offer, an approval, and a change to any one `confirmed_*` column each fail at commit without their entry. The offer, the approval and enabling an application all commit with it |
| **New check** · NULL or empty entries | Works, with one gap | Both are refused (`23514`). See correction 1 |

## Two corrections for the ADR

1. **The check must also refuse a line break inside an entry (section 7).** My hash joins the entries with line breaks. An offer holding `a` and `b` as one entry with a line break between them therefore got the same hash as the real two-entry list, and the database accepted it. Our API already refuses line breaks, and both addresses would still be visible, so nothing is hidden today. But D2 says the database refuses any offer that differs. With line breaks forbidden on both tables, that offer was refused and the real list was still accepted.
2. **D16's "`nava_onboard` can't write" holds once a tenant is no longer being set up.** While a tenant is `provisioning`, an existing rule lets that role write audit entries of any type, and the forged entry was accepted. It gives no access, and step 3 of the handover replaces every approval made before it. Please say this in D16, and have CI-N17 test an active tenant.

**For the build:** `nava_onboard` needs `EXECUTE` on the hash function, because the database computes the hash as the role that inserts the row.

**Not tested:** D8's migration, as agreed.

VERDICT: APPROVE
RESULT: DONE
