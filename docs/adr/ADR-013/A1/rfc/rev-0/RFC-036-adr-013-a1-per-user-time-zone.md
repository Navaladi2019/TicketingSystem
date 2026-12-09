---
type: rfc
id: RFC-036
title: "Per-user display time zone with tenant fallback; business time uses a calendar zone (ADR-013-A1)"
status: ACCEPTED as ADR-013-A1 (rev 0; revision 1 is in the ADR)
date: 2026-12-09
issue: TICK-1448
---

# RFC-036: per-user display time zone

**Recommendation.** Adopt the three-layer model the reference products use (ADR-013-A1 "Reference products"):
display in the person's own zone, else the tenant zone; business time in a zone stored on the calendar, numbering
format or ticket; storage in UTC. Store the person's zone in a new tenant-scoped table `principal_preferences`
(per principal, per tenant), expose it as `Me.time_zone` plus a self-service `GET`/`PUT /api/v1/me/time-zone` with
`If-Match`.

**Context.** ADR-013 D6 shows every time in the tenant zone; E2 made that zone readable by every role through
`Me.tenant_time_zone`. The owner asked (TICK-1440, 16:39 and 16:44) how a tenant serving several countries handles
time zones. The Technical Lead framed the answer on TICK-1448.

**Domain model.** A *display zone* is a presentation preference of one principal inside one tenant. A *business-time
zone* belongs to configuration (calendar, numbering format) or to a stored ticket attribute. The two never feed each
other.

**Candidates.** A: new table (chosen). B: column on `principals` (rejected: first `nava_app` write on the identity
mirror). C: Keycloak attribute / OIDC `zoneinfo` per identity (rejected: admin write rights, token staleness,
crosses tenants). D: keep D6. E: browser zone. Full reasoning in ADR-013-A1.

**Invariants touched.** I1, I2, I3, I4, I5 (new tenant-scoped write path). Checked in ADR-013-A1.

**Not verified.**
1. Zoho Desk's per-agent display zone: not found in vendor docs on 2026-12-09; not cited as evidence.
2. Forced-RLS policy shape for `INSERT ... ON CONFLICT DO UPDATE` as `nava_app` (needs SELECT + INSERT + UPDATE
   policies): Postgres specialist to confirm, or the implementing task proves it with a test.
3. Whether `isValidZone` (browser `Intl`) and the Go tzdata in the binary agree on every zone name: a mismatch only
   falls back to the tenant zone and says so (A1-6a); no spike needed.

**Sources checked (2026-12-09):** ServiceNow docs "Time zones" and "Time zones in SLAs"; Freshdesk help "How do I
change my Agent Profile's TimeZone?" and multiple business hours; Zoho Desk help "Defining Business Hours and
Holidays"; SAP knowledge base articles on SLA operating-hours zone and V2 browser time zone.
