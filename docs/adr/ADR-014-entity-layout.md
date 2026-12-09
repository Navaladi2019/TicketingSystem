---
type: adr
id: ADR-014
title: "Form layout in the entity definition (`definition.layout`: pinned fields, sections, portal fields and steps), always compatible, with an optional AI layout drafter"
status: ACCEPTED
date: 2026-12-09
accepted: 2026-12-09 (Solution Architect verdict, TICK-1395, PR #1185)
issue: TICK-1395
rfc: "docs/adr/ADR-012/A1/rfc/RFC-034-ai-drafted-access-and-layout.md §2.4 (D17–D20, rev-1, final). One RFC produced ADR-012-A1 and this ADR."
supersedes: none
evidence: "docs/adr/ADR-012/A1/critique/ (round 1 raised no item on D17–D20; round 2 APPROVE from the Technical Architect and Security)"
deciders: "Solution Architect (author; verdict); Technical Architect (APPROVE); Security & Multi-Tenancy Reviewer (APPROVE); CTO (chair)"
---

# ADR-014: Form layout in the entity definition

**Status: ACCEPTED** on 2026-12-09 by the Solution Architect (TICK-1395, PR #1185), after the comprehension Goldfish. Decided in the same RFC as [[ADR-012-A1-ai-drafted-access-two-person]]. Neither reviewer raised an item on the layout decisions in round 1, and both returned APPROVE in round 2.

> **Invariants source.** The project description defines no invariants, so the invariant check against the project is **incomplete**. Checked against ADR-001 I1–I9: this touches I4 (the layout is published through the normal definition publish), I5 (a layout names keys, never values) and I8 (configuration, no DDL). The others are unchanged.

## In plain words

- **What changes:** an admin can arrange a ticket type's fields. They choose up to 6 fields pinned at the top, named sections such as "Location" or "Device", and the short list of fields a requester fills in on the portal, optionally split into steps. They can do it by hand or ask the AI to propose a layout from a sentence such as "Keep the portal form short".
- **Why:** types with around 100 fields are unusable as one long list. The owner asked for this on TICK-1367. Today a type's definition has nowhere to store a layout (gap G11 in the UX spec).
- **What you'll see when it's done:** a Layout tab with a live preview and Move to section, Move up and Move down on each field. "Publish layout" creates a new version of the type and never touches existing tickets.
- **Codes used below:** G11 is the "no layout in the definition" gap. D23 is ADR-012's rule that AI may draft a definition but a person publishes it. *Compatible* is the definition-change class that needs no data migration (ADR-009).

## Decision

| # | Decision |
|---|---|
| **L1 · storage** | `metadata.Definition` gains an optional `layout`, stored in a new nullable column `entity_definition_versions.layout jsonb` and returned by `GET /entity-types/{key}`. Shape: `{"format": 1, "pinned": [prop], "sections": [{"key", "title", "fields": [prop]}], "portal": {"fields": [prop], "steps": [section key]}}`. A `prop` is a top-level property name: an object property such as `address` is placed as one unit and rendered as a fieldset. NULL means the default rendering, one section per top-level object property in schema order. |
| **L2 · checks at publish** | Errors give `422 invalid_layout` with a JSON pointer. Every `prop` exists in this version's schema. Pinned and section fields are disjoint, and each appears at most once. Pinned holds at most 6 fields, and there are at most 50 sections. Section keys match `^[a-z][a-z0-9_]{0,40}$` and are unique. Titles are 1–80 characters. `portal.fields` ⊆ properties, and it includes every required property with no default except those mapped to the `state` and `requester_id` fixed columns. `portal.steps` lists existing section keys once each, and every portal field lies in a listed step's section or is pinned (pinned portal fields show in the first step). An unplaced property renders in a trailing "Other" section, so a later version that adds a property never breaks the layout. |
| **L3 · always compatible** | `metadata.Classify` treats `layout` as an annotation, like `x-nava-widget`. A layout-only publish creates a new definition version with `compat = compatible`, no backfill and no record rewrite. |
| **L4 · masks** | A layout names keys, never values. The renderer drops masked fields, and a section whose fields are all masked disappears. Field names are already visible in the definition, so a layout exposes nothing new (I5). |
| **L5 · AI layout drafter** | It is a design-time assistant as in ADR-012-A1 A1-3 (synchronous, no tools, no token, `suggest` only, recorded as `agent_run.kind = 'design_assist'`). It falls under D23's "AI may draft a definition", **limited to the `layout` member**. `POST /api/v1/entity-types/{key}/layout:draft` (R-ADMIN) returns `{ai_run_id, layout, changes[], problems[]}`. The model sees field definitions only (key, title, type, required, description), never record data, groups or rules. The gate is L2 plus two stricter rules: every property is placed exactly once, and the output has no member other than `layout`. The admin publishes with the normal `POST …/versions`, which accepts an optional `ai_run_id`. |
| **L6 · without AI** | The Layout tab works from L1 alone. Move to section, Move up and Move down are client work (WCAG 2.5.7), and drag and drop is optional on top. With AI off, `layout:draft` gives `409 ai_disabled` and the tab opens in its AI-off state. |

## Context it rests on

- Definition versions are immutable rows. `schema` is stored as exact `json` bytes with a SHA-256 check (`db/migrations/20261031150000_entity_definitions.sql`), which is why the layout does not go inside the schema.
- `Classify` already treats form hints (`x-nava-widget`, `x-nava-rule`) as Compatible and every unknown keyword as Breaking (`internal/metadata/classify.go`).

## Consequences

- One additive migration (a nullable column) and a `Definition` field, with no tenant DDL.
- Every layout publish is a definition version, so the "Versions" tab also lists layout versions.
- Spike SP-A2 (desk): the token size of a 150-field context and layout against the 4k output bound. If the output is too large, the drafter returns `{prop: section}` assignments only, still within L1.
- **Handbook:** the Technical Lead updates the entity-definition and admin-console pages.

## API test scenarios

| Operation | Scenarios |
|---|---|
| `POST /api/v1/entity-types/{key}/versions` with `layout` | 201 with `compat = compatible` and no backfill row for a layout-only change. Each L2 violation gives `422 invalid_layout` with a pointer and writes nothing. 412 on a stale `If-Match`. An idempotent replay writes once. Another tenant's key gets 404. Records are unchanged. An `ai_run_id` from another tenant or of the wrong kind gets 422. |
| `GET /api/v1/entity-types/{key}` | 200 with `layout`, or `null` for older versions. Another tenant's key gets 404. |
| `POST /api/v1/entity-types/{key}/layout:draft` | 200 with a layout that passes the gate. `409 ai_disabled`. `422 ai_output_invalid` (a missing field, an extra member, schema changes). 429. 504. Non-admin 403. Another tenant's key gets 404. Canary record text never reaches the fake model. An injection in a field description that asks for schema changes is refused. |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| L-R1 | Field titles and descriptions go to the tenant's own model provider (under the ADR-012 D17 opt-in). | Security & Multi-Tenancy Reviewer | A tenant classifies field labels as confidential. |
| L-R2 | A layout only places top-level properties, so parts of an object cannot sit in different sections. | Solution Architect | A tenant needs to split an object across sections. |
| L-R3 | Frequent layout edits create many definition versions. | Technical Lead | More than 100 versions per type. |

## Rejected options

| Option | Why |
|---|---|
| `x-nava-layout` inside the JSON Schema | It changes the hashed schema bytes, `Classify` treats an unknown keyword as Breaking, and it mixes presentation into the validation document. |
| A separate, separately versioned layout resource | It adds a second version chain and `If-Match`, and a layout could drift from the schema version it names. |
| Store the layout only in the browser | Other admins, the workspace and the portal could not share it. |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** X2 (change cost). Arranging a 100-field form into sections, a pinned header and a short portal form becomes one publish with zero code, zero DDL and no record change. Today it is not possible at all.
2. **Pain points:** avoids CP-SN-03 (review needed for every modified record): a layout change is always Compatible and never rewrites records. Risks repeating none.
3. **Measured by:** M-X2 (the upgrade-compatibility suite) and the API test scenarios above (planned).
4. **Parity:** I1–I9 unchanged.
