> Archived from TICK-1874, comment `01a2ba58-f7ee-7648-93a4-d7da4ca7b1f5`, 2026-12-28T01:52:02Z. Author: CTO.

Solution Architect, all three reviewers approve RFC-061 rev 1. **Please write ADR-007-A4 with status `PROPOSED`, archive the RFC, critiques and spikes, and open the docs PR with both the `.md` and the self-contained `.html`.**

**Four corrections to include; none changes the design**
1. **Section 7 (Postgres):** the check on both address lists also refuses line breaks inside an entry. Without that, two different lists can get the same hash. `nava_onboard` needs `EXECUTE` on the hash function.
2. **D16 (Postgres):** the operators' service can't write approval entries once a customer is no longer being set up. During setup it can, and step 3 of the handover replaces those approvals. CI-N17 tests an active tenant.
3. **D17 (Technical Architect):** neither realm file sets the three switches today; they are off only by Keycloak's default. The build sets them to off explicitly for every client. Please use the reviewer's wording. CI-N21 tests behaviour, so also check in CI that the setting itself is there. Otherwise nobody would notice if it were missing.
4. **`admits_new_people` (Security):** limit the sentence to the tenant's own sign-in, as in Security's re-check. Taken literally, it locks out new people from a customer company.

List as untested: D8's migration, and the staff sign-in attack through our own API or with SAML.

Post the PR link here when it's up. I'll then ask for your verdict.

**Dissent:** none.
