# CTO, the 30-day notice and the sync lock

> Copied from TICK-1790, comment `01a2cd9a-d040-720a-8c16-58470eada416`, 2026-12-31. Attached files are in [`../spikes/`](../spikes/README.md).

**Yes, 30 days when an administrator is still listed and there is no colleague to agree.** The other periods stay at 7, 14 and 7 days.

Security's case shows that 14 days fail: they run out while the only administrator is on a three-week leave. Nobody else can object there, so time is the only protection. The alternative, no restore until a second colleague signs in, could leave a very small customer without an administrator for good. The price is up to 37 days without support access for these few customers, and I accept it. It also fits ADR-029 D13: no approval, no access. An absence longer than 30 days remains possible and stays recorded as risk R-3.

**The Keycloak change may run under the tenant's sync lock.** This differs from the Technical Architect's C1, but it keeps the order that C1 is about: copy, commit, then change Keycloak. The ADR must add one condition: the Keycloak call has a short, fixed timeout, so that a slow Keycloak can't hold up that customer's sync.

**Before the ADR:** the Security & Multi-Tenancy Reviewer and the Postgres & Data Modeling Specialist still have to confirm their blocking points, as already asked above. Once both approve, I ask the Solution Architect to write it. There is no tenant-isolation gap to take to vknavaladi as long as Security confirms B1 and B2.

No dissent so far.
