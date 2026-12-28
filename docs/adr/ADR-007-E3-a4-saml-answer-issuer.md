---
type: adr-erratum
id: ADR-007-E3
title: "Erratum E3 to ADR-007 (corrects amendment A4): the SAML handover check also compares who issued the sign-in answer"
status: PROPOSED
date: 2026-12-28
issue: TICK-1934
rfc: "none (corrects the settings table of ADR-007-A4)"
supersedes: none
amends: "[[ADR-007-A4-customer-approves-sign-in-addresses]] \"The handover check\" and \"Risks and residuals\"; docs/delivery/plan-adr-007-a3.md, \"Handover check\""
source: "Security review of PR #1555 (TICK-1899), 2026-12-28; CTO decision on TICK-1899 the same day"
evidence: "Keycloak 26.8.1 source, read and not run: SAMLEndpoint.java lines 596 and 640"
---

# ADR-007 erratum E3: the SAML check also compares who issued the sign-in answer

**Status: PROPOSED, 2026-12-28.** Waiting for the Security & Multi-Tenancy Reviewer. The CTO has already decided E3-1 and E3-2 (TICK-1899). **E3-3 is new and needs Security's answer.**

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9: this strengthens I1, the wall between customers, and changes none.

**What changes:** before a customer goes live, we compare its staff sign-in settings with its own system. For customers whose login system uses SAML, a common sign-in standard, we now also compare the name of the system that issues the sign-in answers, the messages that tell us who a person is.
**Why:** if that name isn't set, our sign-in system doesn't check who issued an answer. Each answer carries a signature, a digital seal that proves which key made it. If a login provider seals the answers of all its customers with one key, the seal doesn't show which customer an answer came from. Someone at another company with the same provider could then sign in as one of our customer's people.
**What you'll see when it's done:** the record of the check has one more line for a SAML customer: the issuer's name in the file that the customer sent us from its login system, the name in our system, and whether they are the same. A customer without a match doesn't go live.

**Codes used below:**
- **Handover check** = the comparison above, defined in [ADR-007-A4](ADR-007-A4-customer-approves-sign-in-addresses.md). **Keycloak** = our sign-in system. **Metadata file** = the file in which a SAML login system describes itself; its **`entityID`** is the system's name.
- **`idpEntityId`** = Keycloak's setting for the name of the customer's login system. **`entityId`** = Keycloak's setting for **our own** name, as the customer's system knows us. The two are easy to mix up.
- **Setup** = the service with which our staff create a customer. **S95** (TICK-1731) builds the record of each customer's sign-in settings (table `tenant_idp_settings`) and the **drift check**, which compares Keycloak with that record.
- **TICK-1899** (PR #1555) builds the tool, the staff guide and the form for the record of the check. **TICK-1914** builds the page on which administrators read their settings. **AR-…** = a row in the [accepted risks register](../security/accepted-risks.md).

## The error

ADR-007-A4 says that the check compares every setting that matters, but its SAML row leaves out `idpEntityId`.

- **What Keycloak does:** it compares the issuer of the response and of the assertion (the signed statement of who the person is) with `idpEntityId`. If the setting is missing, it skips both comparisons.
- **Setup can't store it.** The list of SAML settings that setup accepts (`samlConfigKeys` in `internal/identity/keycloak/directory.go`) doesn't include it, so it is missing for every customer unless someone entered it in Keycloak by hand.
- **The attack:** the login provider of customer B signs for all its customers with one key. Someone with an account at another customer of that provider starts a sign-in at B, and answers it with a statement that names one of B's people. The signature is valid, so Keycloak signs them in as that person.
- **When it doesn't work:** if the provider uses a separate key for B, because the signature must match B's certificate.
- **Not known:** whether any of our customers uses SAML, and whether its provider shares a key. Nobody has run the attack.

## Decision

| # | Rule |
|---|---|
| **E3-1 · compare it** | `idpEntityId` joins the SAML row, under "Decides who can sign in: compare first". It must equal, character by character, the `entityID` in the metadata file **the customer sent**. **Empty is never accepted,** even if the provider says that its key isn't shared, because we can't verify that. |
| **E3-2 · no match, no go-live** | No SAML customer goes live, or counts as passed, until the value is in Keycloak and the whole check has passed with it. The [plan](../delivery/plan-adr-007-a3.md) gives customers that are already live 10 working days to pass the check. One that uses SAML is checked **at once**, by an operator (one of our staff) who didn't set it up. The CTO has asked the owner whether there is one. If its value is missing or wrong, it is suspended (its people are locked out) until it is corrected. |
| **E3-3 · a name that isn't the customer's alone** | The customer is also asked whether its provider gives that `entityID` to it alone. If other customers of the provider have the same one, or nobody can say, a match proves nothing. **The customer then doesn't go live until Security has recorded, in the record of the check, what else tells the provider's customers apart,** for example a signing certificate used for this customer only. If nothing does, it doesn't go live with SAML. We can't verify the customer's answer either, but it can only add a stop, never replace the comparison. |

**Until setup can store the setting,** a person enters it in Keycloak, following "Correcting a wrong sign-in server" in the [plan](../delivery/plan-adr-007-a3.md). That procedure starts by suspending the customer; one that isn't live yet doesn't need that. Then the whole check is repeated. Once S95 is built, the value is also recorded in `tenant_idp_settings`; otherwise the drift check would report it as a difference.

## What this touches

| Where | Effect |
|---|---|
| ADR-007-A4, "The handover check" and its risks | Corrected in the same pull request |
| [PLAN-007-A3](../delivery/plan-adr-007-a3.md), "Handover check" | Corrected in the same pull request, with the deadline for live SAML customers |
| TICK-1899 (PR #1555) | Builds E3-1 and E3-2 already. E3-3 adds one question to the message to the customer and one line to the form |
| TICK-1914 | **No change.** It returns "every setting of the ADR's table for that type", and one that isn't set as `null`. So it shows `idpEntityId`, as `null` until it is recorded |
| Setup | Must accept `idpEntityId` and require it for SAML. The CTO asked the Technical Lead on TICK-1899 to create that issue ("the setup issue" below). It didn't exist yet on 2026-12-28 |

## Tests

| Test | Built in |
|---|---|
| The tool prints a missing `idpEntityId` as `(empty)` and a set one as it is (`TestShowStaffSignInSAML`) | TICK-1899 |
| Real Keycloak, right certificate and wrong issuer: sign-in is refused. With the right issuer it works | The setup issue |
| Setup refuses a SAML customer without `idpEntityId`, and nothing is saved | The setup issue |

This erratum adds or changes no API operation. The setup issue will change the operation that creates a customer, and list its test cases.

## Risk

**E3-R1 (AR-TICK-1934-01), Medium. Owner: Security & Multi-Tenancy Reviewer.** Until setup requires the setting, only the check done by people makes sure that it is there. If they miss it, and the provider signs for several customers with one key, someone at another of those customers can sign in as our customer's staff. **Open until** setup requires `idpEntityId` for SAML.

**What stays after that:** if a provider gives several customers the same key **and** the same `entityID`, Keycloak can't tell them apart by this setting. E3-3 is the only thing that finds such a case.

## Rejected options

| Option | Why |
|---|---|
| Accept an empty value if the provider says that its key isn't shared | We can't verify that, and it can change without our knowing. Entering the value costs one step |
| Rely on the audience, the field that says whom an answer is meant for | Security expects that an attacker may be able to set it in their own account at the provider. Not tested |
| Wait until setup can store it | Customers could go live with the gap in the meantime |

**Dissent:** none so far.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) asks of every decision whether it makes us measurably better than our competitors.

**Result:** N/A. It adds a setting to a check before go-live. No limit or feature that a customer is sold changes.
