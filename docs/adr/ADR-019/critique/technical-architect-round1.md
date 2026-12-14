<!-- TICK-1558 comment 01a272c4-fc99-764a-8e1a-1cb409c63946, 2026-12-14T04:17:22Z -->

## RFC-043 critique, round 1 (Technical Architect)

**VERDICT: REVISE.** The direction holds: actions as the only write verb, one expression tree, and Go-only strategies. One D7 mechanism breaks as written (B1). Fixing it also settles Q2 more simply than the RFC proposes. I checked everything against `main` @ `d2a679918`: Temporal Go SDK v1.49.0, santhosh-tekuri/jsonschema v6.0.3, pgx v5.11.0.

### Findings

| # | Verdict | Mechanism | Evidence | Known / Inferred |
|---|---|---|---|---|
| B1 | **blocking** | D7: a "rules" activity returns `(rule_name, action_key, params)` and the workflow then runs the action as a *separate* activity | The worker guard records an activity result only if it is "references only" (UUIDs, as `outbox.ValidatePayload` checks). `Directive` is the one exception, and it is limited to `nava.interpreter.NextStep` (`internal/workerguard/results.go:49-69`, `directive.go:15-52`). Tenant-authored keys and a free-text `reason` param are not references, so the guard withholds the result and the step fails. Widening the guard instead would break ADR-001 R1 ("the interpreter holds no record data"). Second break: D7 has the strategy fill `user` in the evaluation activity, but D8 updates the round-robin cursor "in the action's transaction". Two runs evaluated before either commits read the same cursor and pick the same member. The RFC's own CI-10 would catch this. | Guard rejection: **Known** (code). Cursor race: **Inferred**, falsified by CI-10 |
| N1 | non-blocking | D5's authorization order ("caller needs `write` … per field masks") for workflow invocations | A workflow write runs as `identity.Principal{TenantID}` with no subject (`internal/workflow/recordports/recordports.go:179`). `Source=workflow` **skips the authorizer and the mask check** (contract A1, `internal/records/pipeline/pipeline.go:131-141`). So D5's authorization step does not apply to workflow-sourced actions, and `caller` / `caller.id` (D4 `set ← caller.id`, D6 criteria over `caller`) has no value there. AI is different: `SourceAI` is authorized as its principal. | **Known** |
| N2 | non-blocking | D10 "same checks as a human's" | This holds only if the AI path writes with `Source=ai` plus the ADR-012 D9 agent principal. If an implementer reuses the existing workflow write port (`recordports.Writer`), it hardcodes `SourceWorkflow`, and the authorizer is silently skipped for AI writes. | **Known** (code); the risk is **Inferred** |
| N3 | non-blocking | D9 new step kinds in a mixed-version fleet | `Workflow` rejects any unknown `Kind` with the non-retryable `RejectDirective`, and the guard's `directiveRules` table refuses unknown kinds (`interp/workflow.go:162-166`, `workerguard/directive.go:86-91`). An old worker that picks up a run using the new kinds fails that run for good. ADR-012 D1 already requires "new kinds first, publishing second" (two releases). RFC-043 should adopt the same rule. | **Known** |
| N4 | non-blocking | D4/D10 `format: nava-group` / `nava-principal` as a tenant check | `AssertFormat()` is on (`internal/metadata/compile.go:51`), but in v6 a format validator is `func(any) error`, with no context, tenant or transaction. So "the group is this tenant's" cannot be a format. It has to be a Go semantic check after schema validation and before criteria (CI-7 already tests this). Use plain `format: uuid` in the schema. | Format signature: **Known** (v6 API). Placement: **Inferred** |
| N5 | non-blocking | D10 tool names `propose_<action_key>` | Providers limit tool names to roughly `[a-zA-Z0-9_-]{1,64}`. At publish, constrain action keys to `^[a-z][a-z0-9_]{0,47}$` so the prefixed name always fits. | **Inferred** (provider docs, version not pinned here) |
| C1 | **confirmed sound** | D6 "evaluation in Go, in an activity" is replay-safe | Condition and branch steps are already resolved inside `NextStep`, against a record read on every call (`interp/activities.go:200-256`). Workflow code never sees record data. A `field`/`param`/`linked` leaf evaluated there has the same property. | **Known** |
| C2 | **confirmed sound** | D5 idempotency on workflow-sourced actions | The existing key is `wf:<workflow id>:<step id>` (`interp/interp.go:150`). The workflow id survives continue-as-new, and the graph is acyclic (`def.MaxSteps`), so a step runs at most once per run. `call_no` is needed only inside ADR-012 agent loops. Keep the existing key format for `action`/`rules` steps. | **Known** |

### Fix for B1 (proposed D7/D9 text)

> A `rules` step and an `action` step are each resolved by **one** activity, `ApplyStep`, in **one** pipeline transaction. That transaction reads the record, evaluates the rule set (first match), runs the strategy (including the cursor `SELECT … FOR UPDATE`), applies the action's edits, writes the audit row (`rule_set@rule_name`, `action_key`, params masked) and writes the outbox rows. The activity returns only a step UUID: `next`, `on_rejected` or `on_no_match`, taken from the version's step-id map. A new Directive kind `apply` `{step, next, on_rejected}` carries the branch targets. Rule names, action keys and params never enter history.

Consequences: no guard change, no TOCTOU between evaluation and edit, exact round robin, and CI-10 becomes passable. The explain-routing trace comes from the audit row, not from history.

### Q2: pin the ontology version, or resolve the current one?

**Answer: pin it, but on the workflow *definition version*, not per run. Authorization and masks stay current (ADR-010 D9, unchanged).**

- Temporal does not force this choice. Every evaluation runs in an activity (C1), so pinning, resolving per run and resolving per step are all replay-safe. Pinning is about keeping a run's behaviour stable, not about I6. The RFC's I6 justification in §6 should say that.
- Runs already pin `definition_version_id` in the start payload (`interp/workflow.go:50-55`). Add `ontology_version` as a column on the definition-version row and validate it at workflow publish: every action and rule-set key resolves, and step params type-check against the action schema. The pin then follows from the existing one: no payload change, no history change, no workflow-code change.
- Do **not** put the ontology version in the start payload. `startPayload` is decoded with `DisallowUnknownFields` (`workflow.go:81-88`), so a new field fails old workers with `RejectInput` during a rolling deploy.
- Required companions:
  - An FK from the definition version to `ontology_versions (tenant_id, version)`, so a pinned version can never be purged. This covers R3.
  - Ontology publish lists the published workflows that reference changed keys, and the console offers a re-pin (a new definition version).
  - A pinned action that refers to a group or principal deleted since is a typed non-retryable rejection, as D9 already says.

### SP-3: tool count vs. model context

**Verdict (analytic, no model run): it fits at N ≤ 20, with two conditions.** I measured the serialized size of the RFC's own `assign_to_group` as a tool: 545 bytes, about 136–156 tokens at 3.5–4 bytes/token. Token counts are estimated, not measured with a tokenizer.

| Tools | Approx. tokens | Share of ADR-012's 32k-per-turn input |
|---|---|---|
| 6 (seeded templates) | ~930 | 2.9 % |
| 20 | ~3,100 | 9.7 % |
| 50 | ~7,800 | 24 % |
| 1 tool with 200 group UUIDs inlined as `enum` | ~2,400 | 7.5 % for one tool |

Conditions:
1. Cap `apply.actions` at **20 per AI step**, enforced at publish.
2. Publish refuses `enum` params larger than 25 values. The model gets ids from read tools.

The tool schema sent to the model is a **projection** of the action's params schema (`type`/`required`/`description`/`format: uuid`). Go's validation (D10) stays the authoritative check, because providers' strict modes reject or ignore keywords such as `maxLength` and custom formats. Context size is not the binding constraint. Tool-selection accuracy with many similar tools is, and that needs real models, so it folds into ADR-012 SP-1 (CPU slot). Pass criterion for that run: on the triage fixture set, wrong-tool rate ≤ 2 % at N = 20.

### Q1 (scope)

No technical objection to Milestone 1 being tickets, people, teams and assets. D2 makes an object type an overlay keyed by entity-type key, so the scope limit is a publish-time allow-list, not a storage decision, and widening it later costs no migration. One gap: no seeded `asset` entity type exists on `main` (asset appears only in test fixtures). Milestone 1 needs one seeded, or must state that assets are tenant-defined.

### Requested revisions (one round)

1. Replace D7's two-activity split with the single-activity `apply` (B1). Update the sequence diagram.
2. In D5, state that `Source=workflow` skips the authorizer (A1), that criteria are the only gate there, and that `caller` is undefined for workflow sources: refuse `caller.*` at publish for actions referenced by workflows (N1).
3. In D10, require `Source=ai` plus the agent principal, and add **CI-11**: an AI `apply` of an action whose edited field is outside the agent role's write mask is refused with 403 (N2).
4. In D9, add ADR-012 D1's two-release rollout for the new kinds (N3), and the Q2 pinning text above.
5. In D4, make tenant-reference checks a Go semantic step, not a format (N4). Add the key regex, tool cap and enum cap (N5, SP-3).
