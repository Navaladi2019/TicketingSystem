package isolation

// The workflow definition seed (testdata/seed.sql, P3-40): both tenants own
// the key triage (tenant A's is WorkflowDefinitionA, tenant B's is
// SharedDefinition, the definition of tenant B's seeded cascade claim), and
// only tenant B owns escalate (WorkflowDefinitionB2). Tenant A also holds a
// definition with the id SharedDefinition (TICK-755), so the cascade case can
// claim tenant B's key by the same uuids; a case that must aim at a
// definition only tenant B holds names WorkflowDefinitionB2. SharedCause is a
// delivered outbox id in both tenants' workflow_cause, and SharedSignal the
// record_changed signal id both tenants' open refs wait on, so a lookup by
// any of them alone would find tenant B's rows.
const (
	WorkflowDefinitionA  = "0d000000-0000-4000-8000-0000000009d3"
	WorkflowDefinitionB2 = "0b000000-0000-4000-8000-0000000012b9"
	WorkflowVersionB2    = "0b000000-0000-4000-8000-0000000012b2"
	SharedCause          = "0d000000-0000-4000-8000-0000000009d5"
	SharedSignal         = "0d000000-0000-4000-8000-0000000009d6"
	// refA1 is tenant A's seeded workflow_ref (outbox row a1).
	refA1 = "0a000000-0000-4000-8000-0000000001a1"
	// refB1 is tenant B's seeded workflow_ref (outbox row b1).
	refB1 = "0b000000-0000-4000-8000-0000000001b1"
	// entityTypeA1 is tenant A's seeded ticket type.
	entityTypeA1 = "0a000000-0000-4000-8000-0000000006a1"
	// sharedWalkStep is a step both tenants' seeded runs a1 and b1 walked.
	sharedWalkStep = "0d000000-0000-4000-8000-0000000019d1"
)

// workflowPaths are P3-40's tables (TICK-709, S11b contract D-3-29): the
// definitions and their versions, workflow_cause, cascade_start's
// definition key and workflow_ref's waiting state, each run as tenant A and
// aimed at tenant B.
func workflowPaths() []Path {
	sql := func(name, role string, expect Expect, query string, args ...any) Path {
		return Path{Name: name, Case: "CI-2", Role: role, SQL: &SQLCall{Query: query, Args: args, Expect: expect}}
	}
	const (
		insertVersion = `INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256,
			step_ids, trigger_on, trigger_entity_definition_id, published_by)
			VALUES ($1, $2, $3, 3, '{}'::json, sha256(convert_to('{}', 'UTF8')), '{}', 'record.created', $4, $5)`
		insertCause = `INSERT INTO workflow_cause (tenant_id, outbox_id, ref_outbox_id, causation_origin_id, causation_depth)
			VALUES ($1, $2, $3, $4, 1)`
		insertDraft = `INSERT INTO workflow_drafts (tenant_id, key, id, body, base_version, created_by, updated_by)
			VALUES ($1, 'iso_new', $2, '{}', 0, $3, $3)`
		insertWalk = `INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, steps) VALUES ($1, $2, $3, ARRAY[$3]::uuid[])`
	)
	return []Path{
		sql("workflow_definitions: look a shared key up in every tenant", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_definitions WHERE key = 'triage'"),
		sql("workflow_definitions: read tenant B's only key", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_definitions WHERE key = 'escalate'"),
		sql("workflow_definitions: read tenant B's definition by its full key", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_definitions WHERE tenant_id = $1 AND id = $2", TenantB, SharedDefinition),
		// entity_definition_id and created_by are tenant B's, so only the
		// policy can refuse the row.
		sql("workflow_definitions: create a definition for tenant B", "nava_app", Denied,
			`INSERT INTO workflow_definitions (tenant_id, id, key, entity_definition_id, current_version, created_by)
			 VALUES ($1, $2, 'iso_new', $3, 1, $4)`, TenantB, NewID, EntityDefinitionB1, PrincipalB1),
		// The composite foreign key holds the tenant: tenant A cannot hang a
		// definition off tenant B's entity type.
		sql("workflow_definitions: hang tenant A's definition off tenant B's entity type", "nava_app", Denied,
			`INSERT INTO workflow_definitions (tenant_id, id, key, entity_definition_id, current_version, created_by)
			 VALUES ($1, $2, 'iso_new', $3, 1, $4)`, TenantA, NewID, EntityDefinitionB1, principalA1),
		sql("workflow_definitions: move tenant B's current versions", "nava_app", Denied,
			"UPDATE workflow_definitions SET current_version = 1, updated_at = now() WHERE tenant_id = $1", TenantB),

		sql("workflow_definition_versions: read tenant B's versions by definition id", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_definition_versions WHERE definition_id = $1", SharedDefinition),
		sql("workflow_definition_versions: load tenant B's version by its id", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_definition_versions WHERE id = $1", WorkflowVersionB2),
		// The sink's trigger lookup, aimed at tenant B's entity type.
		sql("workflow_definition_versions: match tenant B's triggers", "nava_app", OwnRowsOnly,
			`SELECT v.tenant_id FROM workflow_definition_versions v
			 JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id AND d.current_version = v.version
			 WHERE v.tenant_id = $1 AND v.trigger_entity_definition_id = $2 AND v.trigger_on = 'record.created'`,
			TenantB, EntityDefinitionB1),
		sql("workflow_definition_versions: publish a version for tenant B", "nava_app", Denied,
			insertVersion, TenantB, NewID, SharedDefinition, EntityDefinitionB1, PrincipalB1),
		sql("workflow_definition_versions: hang tenant A's version off tenant B's definition", "nava_app", Denied,
			insertVersion, TenantA, NewID, WorkflowDefinitionB2, entityTypeA1, principalA1),
		sql("workflow_definition_versions: trigger tenant A's version on tenant B's entity type", "nava_app", Denied,
			insertVersion, TenantA, NewID, WorkflowDefinitionA, EntityDefinitionB1, principalA1),
		sql("workflow_definition_versions: rewrite tenant B's versions", "nava_worker", Denied,
			"UPDATE workflow_definition_versions SET step_ids = '{}' WHERE tenant_id = $1", TenantB),

		// TICK-1882 (ADR-024 D5): drafts, which only nava_app holds, and the
		// on/off state.
		sql("workflow_drafts: look a shared key up in every tenant", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_drafts WHERE key = 'triage'"),
		sql("workflow_drafts: read tenant B's draft by its full key", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_drafts WHERE tenant_id = $1 AND key = 'escalate'", TenantB),
		sql("workflow_drafts: save a draft for tenant B", "nava_app", Denied, insertDraft, TenantB, NewID, PrincipalB1),
		sql("workflow_drafts: save tenant A's draft as tenant B's principal", "nava_app", Denied, insertDraft, TenantA, NewID, PrincipalB1),
		sql("workflow_drafts: rewrite tenant B's drafts", "nava_app", Denied,
			"UPDATE workflow_drafts SET body = '{}', version = version + 1 WHERE tenant_id = $1", TenantB),
		sql("workflow_drafts: discard tenant B's drafts", "nava_app", Denied,
			"DELETE FROM workflow_drafts WHERE tenant_id = $1", TenantB),
		sql("workflow_drafts: read a draft as the worker", "nava_worker", Denied,
			"SELECT tenant_id FROM workflow_drafts"),
		sql("workflow_definitions: switch tenant B's workflows off", "nava_app", Denied,
			"UPDATE workflow_definitions SET enabled = false, switched_off_at = now() WHERE tenant_id = $1", TenantB),
		sql("workflow_definitions: switch a workflow off as the worker", "nava_worker", Denied,
			"UPDATE workflow_definitions SET enabled = false, switched_off_at = now()"),

		sql("workflow_cause: look a shared delivery up in every tenant", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_cause WHERE outbox_id = $1", SharedCause),
		sql("workflow_cause: read tenant B's cause by its full key", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_cause WHERE tenant_id = $1 AND outbox_id = $2", TenantB, SharedCause),
		sql("workflow_cause: record a cause for tenant B", "nava_worker", Denied,
			insertCause, TenantB, NewID, refA1, SharedOrigin),
		sql("workflow_cause: rewrite tenant B's causation", "nava_worker", Denied,
			"UPDATE workflow_cause SET causation_depth = 0 WHERE tenant_id = $1", TenantB),

		sql("workflow_ref: look a waiting signal id up in every tenant", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_ref WHERE record_changed_signal_id = $1", SharedSignal),
		sql("workflow_ref: clear tenant B's waiting state", "nava_worker", Denied,
			"UPDATE workflow_ref SET record_changed_signal_id = NULL WHERE tenant_id = $1", TenantB),
		// TICK-1345 (CI-17): the signal counter, which both producer roles move.
		sql("workflow_ref: move tenant B's signal numbers", "nava_app", Denied,
			"UPDATE workflow_ref SET signal_seq = signal_seq + 1 WHERE tenant_id = $1", TenantB),
		sql("workflow_ref: move tenant B's signal numbers as the worker", "nava_worker", Denied,
			"UPDATE workflow_ref SET signal_seq = signal_seq + 1 WHERE tenant_id = $1", TenantB),
		sql("workflow_ref: take a number on tenant B's run by its id", "nava_app", OwnRowsOnly,
			"UPDATE workflow_ref SET signal_seq = signal_seq + 1 WHERE outbox_id = $1 AND closed_at IS NULL RETURNING tenant_id", refB1),

		// TICK-1589 (ADR-021): a run's saved position, which the worker alone
		// writes, and the outbox columns it reads a taken signal's number from.
		sql("workflow_ref: read tenant B's position by its id", "nava_worker", OwnRowsOnly,
			`SELECT tenant_id, step_id, cause, wait_until, definition_version_id, definition_id, walk_step_id, walk_scheduled_at,
				walk_attempt, signal_taken_seq, position_tracked FROM workflow_ref WHERE outbox_id = $1`, refB1),
		sql("workflow_ref: read tenant B's position by its id as the API", "nava_app", OwnRowsOnly,
			"SELECT tenant_id, step_id, signal_taken_seq FROM workflow_ref WHERE outbox_id = $1", refB1),
		sql("workflow_ref: move tenant B's position", "nava_worker", Denied,
			`UPDATE workflow_ref SET step_id = $2, cause = $2, wait_until = now(), definition_version_id = $2, definition_id = $2,
				walk_step_id = $2, walk_scheduled_at = now(), walk_attempt = 1 WHERE tenant_id = $1`, TenantB, NewID),
		sql("workflow_ref: mark tenant B's signals taken by the run's id", "nava_worker", Denied,
			"UPDATE workflow_ref SET signal_taken_seq = 1000 WHERE outbox_id = $1", refB1),
		sql("workflow_ref: move a position as the API", "nava_app", Denied,
			"UPDATE workflow_ref SET step_id = $2 WHERE outbox_id = $1", refA1, NewID),
		sql("workflow_ref: mark a run of before as tracked", "nava_worker", Denied,
			"UPDATE workflow_ref SET position_tracked = true WHERE outbox_id = $1", refA1),
		// TICK-1882 (ADR-024 D9): a retry's columns, which no role updates.
		sql("workflow_ref: count tenant B's open runs of a definition", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_ref WHERE tenant_id = $1 AND definition_id IS NULL AND closed_at IS NULL", TenantB),
		sql("workflow_ref: book a retry for tenant B", "nava_app", Denied,
			`INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, retry_of, write_key_run_id, start_step_id)
			 VALUES ($1, $2, $3, 'nava.interpreter', $4, $4, $2)`, TenantB, NewID, RecordB1, refB1),
		sql("workflow_ref: turn a run into a retry as the API", "nava_app", Denied,
			"UPDATE workflow_ref SET retry_of = $2, write_key_run_id = $2, start_step_id = $2 WHERE outbox_id = $1", refA1, NewID),
		sql("workflow_ref: turn a run into a retry as the worker", "nava_worker", Denied,
			"UPDATE workflow_ref SET retry_of = $2, write_key_run_id = $2, start_step_id = $2 WHERE outbox_id = $1", refA1, NewID),
		// TICK-1957 (ADR-024 D11, ADR-024-E1): the API stops its own open runs only.
		sql("workflow_ref: stop tenant B's run by its id", "nava_app", Denied,
			"UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1", refB1),
		sql("workflow_ref: stop every run of tenant B", "nava_app", Denied,
			"UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE tenant_id = $1", TenantB),
		sql("workflow_ref: lock tenant B's open run by its id as the API", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_ref WHERE outbox_id = $1 AND closed_at IS NULL FOR UPDATE", refB1),
		sql("workflow_ref: read tenant B's chain of starters", "nava_app", OwnRowsOnly,
			"SELECT tenant_id, starter_version_ids, starter_step_ids, needs_attention_at FROM workflow_ref WHERE outbox_id = $1", refB1),
		sql("workflow_ref: mark tenant B's run as needing attention", "nava_worker", Denied,
			"UPDATE workflow_ref SET needs_attention_at = now() WHERE outbox_id = $1", refB1),
		sql("workflow_ref: mark a run as needing attention as the API", "nava_app", Denied,
			"UPDATE workflow_ref SET needs_attention_at = now() WHERE outbox_id = $1", refA1),
		sql("workflow_ref: change a run's chain of starters as the worker", "nava_worker", Denied,
			"UPDATE workflow_ref SET starter_version_ids = '{}', starter_step_ids = '{}' WHERE outbox_id = $1", refA1),

		// TICK-1957 (ADR-024 D6): the log of a run's steps, which the worker alone writes.
		sql("workflow_walk_log: look a shared step up in every tenant", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_walk_log WHERE walk_step_id = $1", sharedWalkStep),
		sql("workflow_walk_log: read tenant B's log by its run", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id FROM workflow_walk_log WHERE tenant_id = $1 AND run_id = $2", TenantB, refB1),
		sql("workflow_walk_log: log a walk for tenant B", "nava_worker", Denied, insertWalk, TenantB, refB1, NewID),
		// The composite foreign key holds the tenant.
		sql("workflow_walk_log: log a walk of tenant B's run under tenant A", "nava_worker", Denied, insertWalk, TenantA, refB1, NewID),
		sql("workflow_walk_log: rewrite tenant B's steps", "nava_worker", Denied,
			"UPDATE workflow_walk_log SET steps = steps || $2::uuid WHERE run_id = $1", refB1, NewID),
		sql("workflow_walk_log: delete tenant B's log", "nava_worker", Denied,
			"DELETE FROM workflow_walk_log WHERE tenant_id = $1", TenantB),
		sql("workflow_walk_log: log a walk as the API", "nava_app", Denied, insertWalk, TenantA, refA1, NewID),
		sql("workflow_walk_log: rewrite steps as the API", "nava_app", Denied,
			"UPDATE workflow_walk_log SET steps = steps || $2::uuid WHERE run_id = $1", refA1, NewID),
		sql("record_write_keys: store a refused step under tenant B", "nava_worker", Denied,
			`INSERT INTO record_write_keys (tenant_id, idempotency_key, definition_id, action, record_id, number, version, schema_version, way_out)
			 VALUES ($1, 'iso-no-write', $2, 'no_write', $3, 'TCK0000001', 1, 1, 'on_rejected')`, TenantB, EntityDefinitionB1, RecordB1),
		sql("outbox: read the number of tenant B's signal by its run", "nava_worker", OwnRowsOnly,
			"SELECT tenant_id, target_seq FROM outbox WHERE target_key = 'r-b1'"),

		// The composite foreign key holds the tenant: tenant A cannot claim a
		// start of tenant B's definition on its own record.
		sql("cascade_start: claim a start of tenant B's definition from tenant A", "nava_worker", Denied,
			`INSERT INTO cascade_start (tenant_id, causation_origin_id, record_id, definition_id, outbox_id)
			 VALUES ($1, $2, $3, $4, $5)`, TenantA, SharedOrigin, RecordA2, WorkflowDefinitionB2, NewID),
	}
}
