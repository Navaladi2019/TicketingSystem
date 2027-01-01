-- T11 isolation suite seed, run by the bootstrap superuser (RLS does not
-- apply to it) after db-roles and every migration. Tenant A and tenant B,
-- with tenant B holding more rows than tenant A in every table.
--
-- Every tenant table needs rows of both tenants: the suite fails a table
-- that has none, since 0 rows from an empty table proves nothing. A
-- migration that adds a tenant table adds its rows here.
--
-- Nothing is expired, so the purge policies reach no row; dedupe and
-- idempotency keys repeat across tenants on purpose (registry.go).

-- One explicit transaction, from this BEGIN to the COMMIT at the end of the
-- file, holds every tenant-table row of the seed together with each
-- tenant's platform entries (ADR-004-A3 A3-11, A3-15): a create entry for
-- the tenants row (it covers the email domains) and an update entry for the
-- bindings and the admin and auditor pointers. It does not depend on how the
-- loader sends the file.
BEGIN;
-- Written as nava_onboard, the log's only writer.
SET LOCAL ROLE nava_onboard;
INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source) VALUES
    (gen_random_uuid(), 'create', 'tenant', '0a000000-0000-4000-8000-00000000000a', 'operator:fixture', 'onboarding'),
    (gen_random_uuid(), 'create', 'tenant', '0b000000-0000-4000-8000-00000000000b', 'operator:fixture', 'onboarding'),
    (gen_random_uuid(), 'update', 'tenant', '0a000000-0000-4000-8000-00000000000a', 'operator:fixture', 'onboarding'),
    (gen_random_uuid(), 'update', 'tenant', '0b000000-0000-4000-8000-00000000000b', 'operator:fixture', 'onboarding')
ON CONFLICT ON CONSTRAINT platform_audit_log_commit_key DO NOTHING;
RESET ROLE;

-- platform-entry: entry above (the BEGIN block's create and update entries)
-- The two-person rule (ADR-012-A1 A1-12) is off: the attack paths publish
-- widening access versions directly.
INSERT INTO tenants (id, state, access_two_person) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 'active', false),
    ('0b000000-0000-4000-8000-00000000000b', 'active', false);

-- platform-entry: entry above (the BEGIN block's create and update entries)
INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id, idp_aliases) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 'https://idp.example/realms/nava', 'org-a', '{}'),
    ('0b000000-0000-4000-8000-00000000000b', 'https://idp.example/realms/nava', 'org-b', '{idp-b}'),
    ('0b000000-0000-4000-8000-00000000000b', 'https://idp.example/realms/nava', 'org-b2', '{}');

-- The seed's records rows are bare fixtures for the isolation probes, not
-- record writes: their audit entries are the curated set below, not one per
-- row. The same holds for its entity types and versions. The commit-check
-- triggers on records (P5-13c, ADR-004 decision 2) and on the two
-- entity-definition tables (P5-32, migration B), acl_versions (P3-35) and the two
-- workflow definition tables (P3-41b), comments and record_links (TICK-902) are off
-- for the rest of this transaction, from here to the COMMIT at the end of
-- the file, and back on before it commits, so every row the suite writes
-- later is checked. The harness asserts the triggers are enabled after the seed.
ALTER TABLE records DISABLE TRIGGER records_audit_commit_check;
ALTER TABLE entity_definitions DISABLE TRIGGER entity_definitions_audit_commit_check;
ALTER TABLE entity_definition_versions DISABLE TRIGGER entity_definition_versions_audit_commit_check;
ALTER TABLE acl_versions DISABLE TRIGGER acl_versions_audit_commit_check;
ALTER TABLE workflow_definitions DISABLE TRIGGER workflow_definitions_audit_commit_check;
ALTER TABLE workflow_definition_versions DISABLE TRIGGER workflow_definition_versions_audit_commit_check;
ALTER TABLE entity_action_versions DISABLE TRIGGER entity_action_versions_audit_commit_check;
ALTER TABLE comments DISABLE TRIGGER comments_audit_commit_check;
ALTER TABLE record_links DISABLE TRIGGER record_links_audit_commit_check;

INSERT INTO records (tenant_id, id) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000000a1'),
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000000a2'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000000b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000000b2'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000000b3');

-- The cascade start key (P3-12, ADR-001 A5): tenant B also holds record id
-- a1, tenant A's record, both rows under the same causation origin 0d…9d1,
-- and only tenant B has claimed definition 0d…9d2 on it, so a key read or
-- claimed without its tenant would meet tenant B's row. Tenant A keeps its
-- two records (the CI-2 harness counts them); its own claim on a1 is for
-- another definition, 0d…9d3.
UPDATE records SET causation_origin_id = '0d000000-0000-4000-8000-0000000009d1', causation_depth = 0
WHERE tenant_id = '0a000000-0000-4000-8000-00000000000a' AND id = '0a000000-0000-4000-8000-0000000000a1';
INSERT INTO records (tenant_id, id, causation_origin_id, causation_depth) VALUES
    ('0b000000-0000-4000-8000-00000000000b', '0a000000-0000-4000-8000-0000000000a1', '0d000000-0000-4000-8000-0000000009d1', 0);

-- The claims themselves are at the end of the file: cascade_start's
-- definition foreign key (P3-40) needs the workflow definitions first.

INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq) VALUES
    ('0a000000-0000-4000-8000-0000000001a1', '0a000000-0000-4000-8000-00000000000a', 'record.changed', 'shared-dedupe-key', 'r-a1', 1),
    ('0b000000-0000-4000-8000-0000000001b1', '0b000000-0000-4000-8000-00000000000b', 'record.changed', 'shared-dedupe-key', 'r-b1', 1),
    ('0b000000-0000-4000-8000-0000000001b2', '0b000000-0000-4000-8000-00000000000b', 'record.changed', 'b-only', 'r-b2', 1);

INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000001a1', '0a000000-0000-4000-8000-0000000000a1', 'record.changed'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000001b1', '0b000000-0000-4000-8000-0000000000b1', 'record.changed'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000001b2', '0b000000-0000-4000-8000-0000000000b2', 'record.changed');

INSERT INTO idempotency_keys (tenant_id, principal_id, key, request_hash, expires_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000002a1', 'shared-idempotency-key', '\x00', now() + interval '1 day'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000002b1', 'shared-idempotency-key', '\x00', now() + interval '1 day'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000002b1', 'b-only', '\x00', now() + interval '1 day');

-- Identity tables (T16). The Keycloak ids repeat across tenants on purpose,
-- like the dedupe keys: a lookup by one alone would find both tenants' rows.
INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000003a1', 'kc-user-shared', 'a1@tenant-a.test', true, '[]', now()),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000003b1', 'kc-user-shared', 'b1@tenant-b.test', true,
        '[{"identityProvider": "idp-b", "userId": "b1", "userName": "b1"}]', now()),
    -- CI-5.10: a tenant A principal federated to tenant B's IdP, stored as
    -- the alias-only marker group sync writes (TICK-263): no foreign userId.
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000003a2', 'kc-user-a-foreign', NULL, true,
        '[{"identityProvider": "idp-b"}]', now()),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000003b2', 'kc-user-b2', NULL, true, NULL, now());

INSERT INTO groups (tenant_id, id, keycloak_group_id, path) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000004a1', 'kc-group-shared', '/t/0a000000-0000-4000-8000-00000000000a/agents'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000004b1', 'kc-group-shared', '/t/0b000000-0000-4000-8000-00000000000b/agents'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000004b2', 'kc-group-b2', '/t/0b000000-0000-4000-8000-00000000000b/admins'),
    -- ADR-002 AC2: a B-only marker no tenant A response may ever contain, and
    -- a second tenant A group that a1 is not in.
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000004b3', 'kc-group-b-marker', '/t/0b000000-0000-4000-8000-00000000000b/b-only-marker'),
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000004a2', 'kc-group-a2', '/t/0a000000-0000-4000-8000-00000000000a/a-others');

-- P3-04: each seed tenant's admins group (a seeded group of the same tenant).
-- platform-entry: entry above (the BEGIN block's create and update entries)
INSERT INTO tenant_admin_group (tenant_id, group_id) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000004a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000004b2');

-- TICK-434: each seed tenant's auditors group (a seeded group of the same tenant).
-- platform-entry: entry above (the BEGIN block's create and update entries)
INSERT INTO tenant_auditor_group (tenant_id, group_id) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000004a2'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000004b3');

INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000004a1', '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000004b1', '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000004b2', '0b000000-0000-4000-8000-0000000003b2'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000004b3', '0b000000-0000-4000-8000-0000000003b1'),
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000004a2', '0a000000-0000-4000-8000-0000000003a2');

INSERT INTO org_units (tenant_id, id, parent_id, keycloak_group_id, name) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000005a1', NULL, 'kc-ou-shared', 'Root A'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000005b1', NULL, 'kc-ou-shared', 'Root B'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000005b2', '0b000000-0000-4000-8000-0000000005b1', 'kc-ou-b2', 'Support B'),
    -- TICK-952: a leaf of tenant A that nothing references (OrgUnitA2).
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000005a2', '0a000000-0000-4000-8000-0000000005a1', 'kc-ou-a2', 'Leaf A');

-- TICK-1032 (ADR-010-A2): the closure of both trees, as group sync's
-- rebuild writes it: each unit's self-row and root -> child.
INSERT INTO org_unit_closure (tenant_id, ancestor_id, descendant_id) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000005a1', '0a000000-0000-4000-8000-0000000005a1'),
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000005a1', '0a000000-0000-4000-8000-0000000005a2'),
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000005a2', '0a000000-0000-4000-8000-0000000005a2'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000005b1', '0b000000-0000-4000-8000-0000000005b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000005b1', '0b000000-0000-4000-8000-0000000005b2'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000005b2', '0b000000-0000-4000-8000-0000000005b2');

-- TICK-947 (ADR-010 D7): org-unit membership. Principal b1 is in both of
-- tenant B's units, b2's primary; both tenants have a primary member.
INSERT INTO org_unit_members (tenant_id, org_unit_id, principal_id, is_primary) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000005a1', '0a000000-0000-4000-8000-0000000003a1', true),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000005b1', '0b000000-0000-4000-8000-0000000003b1', false),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000005b2', '0b000000-0000-4000-8000-0000000003b1', true),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000005b2', '0b000000-0000-4000-8000-0000000003b2', true);

-- Email domains (T18a). A domain is unique realm-wide, so they cannot repeat.
-- platform-entry: entry above (the BEGIN block's create and update entries)
INSERT INTO tenant_email_domain (tenant_id, domain) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 'tenant-a.test'),
    ('0b000000-0000-4000-8000-00000000000b', 'tenant-b.test'),
    ('0b000000-0000-4000-8000-00000000000b', 'b2.tenant-b.test');

-- Pending invites (T252a). The same email is invited by both tenants, so a
-- lookup by email alone would find both rows without isolation; B also has a
-- consumed invite.
INSERT INTO pending_invite (tenant_id, email, expires_at, consumed_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 'shared-invite@example.test', now() + interval '7 days', NULL),
    ('0b000000-0000-4000-8000-00000000000b', 'shared-invite@example.test', now() + interval '7 days', NULL),
    ('0b000000-0000-4000-8000-00000000000b', 'used-invite@example.test', now() + interval '7 days', now());

-- Entity types and versions (P3-02, TICK-340). The key and number_prefix
-- repeat across tenants on purpose: a lookup by either alone would find both
-- tenants' rows without isolation. schema_sha256 is computed from the stored
-- text, as the CHECK requires. fixed_columns and states are JSON objects, as
-- the API writes them: the store scans them into a map and a StateModel, so
-- an array turns every read of the type into a 500 (TICK-378).
INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000006a1', 'ticket', 'Ticket A', 'TCK', 1),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 'ticket', 'Ticket B', 'TCK', 2),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b2', 'incident', 'Incident B', 'INC', 1);

-- TICK-1070 (ADR-010-A2 A2-9): N-hat_e for each seeded type, as the refresh
-- job writes it. Tenant B has more rows, one per type.
INSERT INTO entity_record_estimates (tenant_id, entity_definition_id, live_records, refreshed_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000006a1', 2, now()),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 3, now()),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b2', 1, now());

INSERT INTO entity_definition_versions (tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by)
SELECT v.tenant_id::uuid, v.id::uuid, v.definition_id::uuid, v.version, v.schema::json,
       sha256(convert_to(v.schema, 'UTF8')), '{}',
       '{"initial": "new", "states": ["new"], "transitions": []}', v.compat, v.published_by::uuid
FROM (VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000007a1', '0a000000-0000-4000-8000-0000000006a1', 1,
        '{"type": "object"}', 'initial', '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000007b1', '0b000000-0000-4000-8000-0000000006b1', 1,
        '{"type": "object"}', 'initial', '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000007b2', '0b000000-0000-4000-8000-0000000006b1', 2,
        '{"type": "object", "title": "B v2"}', 'compatible', '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000007b3', '0b000000-0000-4000-8000-0000000006b2', 1,
        '{"type": "object"}', 'initial', NULL)
) AS v (tenant_id, id, definition_id, version, schema, compat, published_by);

-- Records pipeline (P3-09, TICK-353). Tenant B's ticket record carries
-- pipeline columns naming its own principal and group, with the same number
-- as tenant A's, so a lookup by number alone would find both tenants' rows;
-- the idempotency key repeats across tenants for the same reason. Tenant A's
-- records stay bare PLAN-001 rows, which the all-or-none CHECK allows.
UPDATE records SET entity_definition_id = '0a000000-0000-4000-8000-0000000006a1', schema_version = 1,
       number = 'TCK0000001', state = 'new', requester_id = '0a000000-0000-4000-8000-0000000003a1',
       created_by = '0a000000-0000-4000-8000-0000000003a1', assignment_group_id = '0a000000-0000-4000-8000-0000000004a1',
       org_unit_id = '0a000000-0000-4000-8000-0000000005a1'
WHERE tenant_id = '0a000000-0000-4000-8000-00000000000a' AND id = '0a000000-0000-4000-8000-0000000000a2';
UPDATE records SET entity_definition_id = '0b000000-0000-4000-8000-0000000006b1', schema_version = 2,
       number = 'TCK0000001', state = 'new', requester_id = '0b000000-0000-4000-8000-0000000003b1',
       created_by = '0b000000-0000-4000-8000-0000000003b1', assignment_group_id = '0b000000-0000-4000-8000-0000000004b1',
       org_unit_id = '0b000000-0000-4000-8000-0000000005b2'
WHERE tenant_id = '0b000000-0000-4000-8000-00000000000b' AND id = '0b000000-0000-4000-8000-0000000000b2';

-- ADR-004's audit_log, chain head and write keys (P5-10b). The rows land in
-- audit_log_default, which CI-2 probes as a tenant table of its own. The
-- subject and the idempotency key repeat across tenants, so a lookup by
-- either alone would find both tenants' rows. occurred_at, txid and
-- backfilled take their defaults, which R10's assert accepts from the
-- superuser.
INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, entity_definition_id,
                       version_after, actor_principal_id, actor_system, source) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000010a1', 'record', 'create', 'record',
        '0a000000-0000-4000-8000-0000000000a2', '0a000000-0000-4000-8000-0000000006a1', 1,
        '0a000000-0000-4000-8000-0000000003a1', NULL, 'user'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000010b1', 'record', 'create', 'record',
        '0a000000-0000-4000-8000-0000000000a2', '0b000000-0000-4000-8000-0000000006b1', 1,
        '0b000000-0000-4000-8000-0000000003b1', NULL, 'user'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000010b2', 'record', 'state_change', 'record',
        '0b000000-0000-4000-8000-0000000000b2', '0b000000-0000-4000-8000-0000000006b1', 2,
        NULL, 'workflow', 'workflow');

INSERT INTO audit_chain_head (tenant_id, id) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000011a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000011b1');

INSERT INTO record_write_keys (tenant_id, idempotency_key, definition_id, action, record_id, number, version,
                               schema_version, audit_entry_id) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 'shared-write-key', '0a000000-0000-4000-8000-0000000006a1', 'create',
        '0a000000-0000-4000-8000-0000000000a2', 'TCK0000001', 1, 1, '0a000000-0000-4000-8000-0000000010a1'),
    ('0b000000-0000-4000-8000-00000000000b', 'shared-write-key', '0b000000-0000-4000-8000-0000000006b1', 'create',
        '0b000000-0000-4000-8000-0000000000b2', 'TCK0000001', 1, 2, '0b000000-0000-4000-8000-0000000010b1'),
    ('0b000000-0000-4000-8000-00000000000b', 'other-write-key', '0b000000-0000-4000-8000-0000000006b1', 'update',
        '0b000000-0000-4000-8000-0000000000b2', 'TCK0000001', 2, 2, '0b000000-0000-4000-8000-0000000010b2');

INSERT INTO record_counters (tenant_id, entity_definition_id, next) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000006a1', 2),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 2),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b2', 5);
-- A non-empty scope beside each tenant's '' row of the same type (M3,
-- TICK-670): the same scope in both tenants, so a lookup by type and scope
-- alone would find both.
INSERT INTO record_counters (tenant_id, entity_definition_id, scope_key, next) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000006a1', 'e1|d:202611', 4),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 'e1|d:202611', 9);

-- ACLs and shares (P3-30, TICK-615). Tenant B's ticket has two ACL versions,
-- tenant A's one, under the same version numbers, so a lookup by version alone
-- would find both tenants' rows. Each tenant shares its record with its own
-- user and its own 'agents' group (TICK-625: user_id and group_id carry
-- composite foreign keys, so a share can name only its own tenant's
-- principals); the two groups share a Keycloak id, so a lookup that joins
-- groups by keycloak_group_id alone would find both tenants' shares. Rules
-- and masks have the shape acl_versions_rules_check and _masks_check accept
-- (TICK-629).
INSERT INTO acl_versions (tenant_id, entity_definition_id, version, rules, masks, published_by) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000006a1', 1, '[]', '[]', '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 1, '[]', '[]', '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 2,
        '[{"id": "b2", "ops": ["read"], "who": {"requester": true}}]', '[]', '0b000000-0000-4000-8000-0000000003b1');

INSERT INTO record_shares (tenant_id, record_id, user_id, group_id, principal_kind, granted_by) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000000a2', '0a000000-0000-4000-8000-0000000003a1', NULL, 'user',
        '0a000000-0000-4000-8000-0000000003a1'),
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000000a2', NULL, '0a000000-0000-4000-8000-0000000004a1', 'group',
        '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000000b2', '0b000000-0000-4000-8000-0000000003b1', NULL, 'user',
        '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000000b2', NULL, '0b000000-0000-4000-8000-0000000004b1', 'group',
        '0b000000-0000-4000-8000-0000000003b1');

-- Workflow definitions (P3-40, TICK-709). Both tenants own the key triage;
-- only tenant B owns escalate, and tenant B's triage has two versions where
-- tenant A's has one, under the same version numbers, so a lookup by key or
-- version alone would find tenant B's rows. Tenant B's triage is
-- 0d…9d2, the definition of its seeded cascade claim; tenant A's is 0d…9d3.
-- Tenant A also holds a definition under tenant B's triage id 0d…9d2 (key
-- shared_claim, never published), so the cascade case can claim, in tenant
-- A, the very (origin, record, definition) key tenant B has claimed:
-- cascade_start's (tenant_id, definition_id) foreign key checks every claim
-- (TICK-755). The definition only tenant B holds is escalate, 0b…12b9.
INSERT INTO workflow_definitions (tenant_id, id, key, entity_definition_id, current_version, created_by) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0d000000-0000-4000-8000-0000000009d3', 'triage',
        '0a000000-0000-4000-8000-0000000006a1', 1, '0a000000-0000-4000-8000-0000000003a1'),
    ('0a000000-0000-4000-8000-00000000000a', '0d000000-0000-4000-8000-0000000009d2', 'shared_claim',
        '0a000000-0000-4000-8000-0000000006a1', 1, '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0d000000-0000-4000-8000-0000000009d2', 'triage',
        '0b000000-0000-4000-8000-0000000006b1', 2, '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000012b9', 'escalate',
        '0b000000-0000-4000-8000-0000000006b2', 1, '0b000000-0000-4000-8000-0000000003b1');

INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256, step_ids,
                                          trigger_on, trigger_entity_definition_id, published_by)
SELECT v.tenant_id::uuid, v.id::uuid, v.definition_id::uuid, v.version, v.body::json,
       sha256(convert_to(v.body, 'UTF8')), '{}', 'record.created', v.entity::uuid, v.published_by::uuid
FROM (VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000012a1', '0d000000-0000-4000-8000-0000000009d3', 1,
        '{"format": "v1"}', '0a000000-0000-4000-8000-0000000006a1', '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000012b1', '0d000000-0000-4000-8000-0000000009d2', 1,
        '{"format": "v1"}', '0b000000-0000-4000-8000-0000000006b1', '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000012b2', '0d000000-0000-4000-8000-0000000009d2', 2,
        '{"format": "v1", "start": "b"}', '0b000000-0000-4000-8000-0000000006b1', '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000012b3', '0b000000-0000-4000-8000-0000000012b9', 1,
        '{"format": "v1"}', '0b000000-0000-4000-8000-0000000006b2', '0b000000-0000-4000-8000-0000000003b1')
) AS v (tenant_id, id, definition_id, version, body, entity, published_by);

-- workflow_drafts (TICK-1882, ADR-024 D5): both tenants have a draft of triage,
-- with the same id, and only tenant B has one of escalate.
INSERT INTO workflow_drafts (tenant_id, key, id, body, base_version, created_by, updated_by) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 'triage', '0d000000-0000-4000-8000-0000000018d1', '{"format": "v1"}', 1,
        '0a000000-0000-4000-8000-0000000003a1', '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', 'triage', '0d000000-0000-4000-8000-0000000018d1', '{"format": "v1"}', 2,
        '0b000000-0000-4000-8000-0000000003b1', '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', 'escalate', '0b000000-0000-4000-8000-0000000018b2', '{}', 0,
        '0b000000-0000-4000-8000-0000000003b1', '0b000000-0000-4000-8000-0000000003b1');

-- A failed run of tenant B that can be retried (TICK-1968, ADR-024 D9).
INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_id, definition_version_id, closed_at, outcome,
                          failed_step_id, failure_code) VALUES
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000019b1', '0b000000-0000-4000-8000-0000000000b1',
        'nava.interpreter', '0d000000-0000-4000-8000-0000000009d2', '0b000000-0000-4000-8000-0000000012b1', now(), 'failed',
        '0d000000-0000-4000-8000-0000000019d1', 'validation');

-- workflow_cause (P3-40, D-3-29): outbox id 0d…9d5 is a delivery in both
-- tenants, so a lookup by it alone would find tenant B's row. Each names its
-- own tenant's seeded workflow_ref.
INSERT INTO workflow_cause (tenant_id, outbox_id, ref_outbox_id, causation_origin_id, causation_depth) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0d000000-0000-4000-8000-0000000009d5', '0a000000-0000-4000-8000-0000000001a1',
        '0d000000-0000-4000-8000-0000000009d1', 1),
    ('0b000000-0000-4000-8000-00000000000b', '0d000000-0000-4000-8000-0000000009d5', '0b000000-0000-4000-8000-0000000001b1',
        '0d000000-0000-4000-8000-0000000009d1', 1),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000012b5', '0b000000-0000-4000-8000-0000000001b2',
        '0d000000-0000-4000-8000-0000000009d1', 2);

-- workflow_walk_log (TICK-1957, ADR-024 D6): run a1 and run b1 each walked a
-- step of the same id.
INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, steps) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000001a1', '0d000000-0000-4000-8000-0000000019d1',
        '{0d000000-0000-4000-8000-0000000019d1}'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000001b1', '0d000000-0000-4000-8000-0000000019d1',
        '{0d000000-0000-4000-8000-0000000019d1}');

-- One open waiting run per tenant (the D-3-29 waiting state), on the same
-- signal id, so a lookup by it alone would find both tenants' refs.
UPDATE workflow_ref SET record_changed_signal_id = '0d000000-0000-4000-8000-0000000009d6'
WHERE outbox_id IN ('0a000000-0000-4000-8000-0000000001a1', '0b000000-0000-4000-8000-0000000001b1');

INSERT INTO cascade_start (tenant_id, causation_origin_id, record_id, definition_id, outbox_id) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0d000000-0000-4000-8000-0000000009d1', '0a000000-0000-4000-8000-0000000000a1',
        '0d000000-0000-4000-8000-0000000009d3', '0a000000-0000-4000-8000-0000000009a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0d000000-0000-4000-8000-0000000009d1', '0a000000-0000-4000-8000-0000000000a1',
        '0d000000-0000-4000-8000-0000000009d2', '0b000000-0000-4000-8000-0000000009b1');
-- Number formats and epochs (P6-06, TICK-671). The format key and the
-- epochs' literal heads and compiled hashes repeat across tenants on purpose:
-- a lookup by key, hash or head alone would find both tenants' rows. Tenant
-- B's second ticket version pins its format, so a lookup of the types that
-- link a format id would find tenant B's link without isolation. No commit
-- check is attached to these tables yet (db/audited-tables.yaml).
INSERT INTO number_formats (tenant_id, id, key, current_version) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000012a1', 'monthly', 1),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000012b1', 'monthly', 2),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000012b2', 'daily', 1);

INSERT INTO number_format_versions (tenant_id, format_id, version, document, compiled, compiled_sha256, created_by) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000012a1', 1,
        '{"template": "{prefix}-{yyyy}{MM}{seq:4}", "overflow": "refuse"}', '{"head": "-"}', sha256('monthly'::bytea),
        '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000012b1', 1,
        '{"template": "{prefix}-{yyyy}{MM}{seq:4}", "overflow": "refuse"}', '{"head": "-"}', sha256('monthly'::bytea),
        '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000012b1', 2,
        '{"template": "{prefix}-{yyyy}{MM}{seq:5}", "overflow": "refuse"}', '{"head": "-"}', sha256('monthly5'::bytea),
        '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000012b2', 1,
        '{"template": "{prefix}-{yyyy}{MM}{dd}{seq:2}", "overflow": "refuse"}', '{"head": "-"}', sha256('daily'::bytea),
        '0b000000-0000-4000-8000-0000000003b1');

INSERT INTO numbering_epochs (tenant_id, entity_definition_id, epoch, compiled_sha256, literal_head) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000006a1', 1, sha256('monthly'::bytea), 'TCK-'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 1, sha256('monthly'::bytea), 'TCK-'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 2, sha256('monthly5'::bytea), 'TCK-');

UPDATE entity_definition_versions
SET number_format_id = '0b000000-0000-4000-8000-0000000012b1', number_format_version = 2, number_compiled = '{"head": "-"}'
WHERE tenant_id = '0b000000-0000-4000-8000-00000000000b' AND id = '0b000000-0000-4000-8000-0000000007b2';

-- Field index (P7-01, ADR-006): both tenants flag priority (text) on their
-- ticket type under the same field id 0d…9e1, so a lookup by the id or the
-- key alone would find tenant B's row; tenant B also flags num, ts and bool
-- fields. Each field holds a value on record a1, which both tenants hold, so
-- a side-table probe by field and record alone would meet tenant B's rows.
INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, progress, requested_version) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0d000000-0000-4000-8000-0000000009e1', '0a000000-0000-4000-8000-0000000006a1',
        'priority', 'text', 'ready', 100, 1),
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000014a2', '0a000000-0000-4000-8000-0000000006a1',
        'score', 'num', 'ready', 100, 1),
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000014a3', '0a000000-0000-4000-8000-0000000006a1',
        'due', 'ts', 'ready', 100, 1),
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000014a4', '0a000000-0000-4000-8000-0000000006a1',
        'vip', 'bool', 'ready', 100, 1),
    ('0b000000-0000-4000-8000-00000000000b', '0d000000-0000-4000-8000-0000000009e1', '0b000000-0000-4000-8000-0000000006b1',
        'priority', 'text', 'ready', 100, 1),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000014b2', '0b000000-0000-4000-8000-0000000006b1',
        'score', 'num', 'ready', 100, 1),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000014b3', '0b000000-0000-4000-8000-0000000006b1',
        'due', 'ts', 'ready', 100, 1),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000014b4', '0b000000-0000-4000-8000-0000000006b1',
        'vip', 'bool', 'backfilling', 40, 2),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000014b5', '0b000000-0000-4000-8000-0000000006b2',
        'site', 'text', 'removing', 0, 1);

INSERT INTO rfv_text (tenant_id, field_id, record_id, ord, value) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0d000000-0000-4000-8000-0000000009e1', '0a000000-0000-4000-8000-0000000000a1', 0, 'high'),
    ('0b000000-0000-4000-8000-00000000000b', '0d000000-0000-4000-8000-0000000009e1', '0a000000-0000-4000-8000-0000000000a1', 0, 'high'),
    ('0b000000-0000-4000-8000-00000000000b', '0d000000-0000-4000-8000-0000000009e1', '0b000000-0000-4000-8000-0000000000b1', 0, 'low'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000014b5', '0b000000-0000-4000-8000-0000000000b1', 0, 's7');
INSERT INTO rfv_num (tenant_id, field_id, record_id, ord, value) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000014a2', '0a000000-0000-4000-8000-0000000000a1', 0, 1),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000014b2', '0a000000-0000-4000-8000-0000000000a1', 0, 1),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000014b2', '0b000000-0000-4000-8000-0000000000b1', 0, 2.5);
INSERT INTO rfv_ts (tenant_id, field_id, record_id, ord, value) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000014a3', '0a000000-0000-4000-8000-0000000000a1', 0, '2026-11-15T00:00:00Z'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000014b3', '0a000000-0000-4000-8000-0000000000a1', 0, '2026-11-15T00:00:00Z'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000014b3', '0b000000-0000-4000-8000-0000000000b1', 0, '2026-12-01T00:00:00Z');
INSERT INTO rfv_bool (tenant_id, field_id, record_id, ord, value) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000014a4', '0a000000-0000-4000-8000-0000000000a1', 0, true),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000014b4', '0a000000-0000-4000-8000-0000000000a1', 0, true),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000014b4', '0b000000-0000-4000-8000-0000000000b1', 0, false);

-- TICK-1644 (ADR-019-A3): one version of the ticket type's action document in
-- tenant A and two in tenant B.
INSERT INTO entity_action_versions (tenant_id, entity_definition_id, version, doc, doc_sha256, published_by) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000006a1', 1, '{"actions": {}}', sha256('{"actions": {}}'), '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 1, '{"actions": {}}', sha256('{"actions": {}}'), '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 2, '{"actions": {"b": {}}}', sha256('{"actions": {"b": {}}}'), '0b000000-0000-4000-8000-0000000003b1');
-- Comments and links (S12 P3-50, TICK-902). Tenant B comments on and links
-- its own record whose id is tenant A's record a1, so a lookup by record id
-- alone reaches tenant B's rows.
INSERT INTO comments (tenant_id, id, record_id, visibility, body, author_id) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000017a1', '0a000000-0000-4000-8000-0000000000a1', 'public', 'a1 public',
        '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000017b1', '0b000000-0000-4000-8000-0000000000b1', 'internal', 'b1 work note',
        '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000017b2', '0a000000-0000-4000-8000-0000000000a1', 'internal', 'b a1 work note',
        '0b000000-0000-4000-8000-0000000003b1');
INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000018a1', '0a000000-0000-4000-8000-0000000000a1',
        '0a000000-0000-4000-8000-0000000000a2', 'relates_to', '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000018b1', '0b000000-0000-4000-8000-0000000000b1',
        '0b000000-0000-4000-8000-0000000000b2', 'relates_to', '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000018b2', '0a000000-0000-4000-8000-0000000000a1',
        '0b000000-0000-4000-8000-0000000000b2', 'relates_to', '0b000000-0000-4000-8000-0000000003b1');

-- Back on before the seed commits (see the DISABLE above the records rows).
ALTER TABLE records ENABLE TRIGGER records_audit_commit_check;
ALTER TABLE entity_definitions ENABLE TRIGGER entity_definitions_audit_commit_check;
ALTER TABLE acl_versions ENABLE TRIGGER acl_versions_audit_commit_check;
ALTER TABLE entity_definition_versions ENABLE TRIGGER entity_definition_versions_audit_commit_check;
ALTER TABLE workflow_definitions ENABLE TRIGGER workflow_definitions_audit_commit_check;
ALTER TABLE workflow_definition_versions ENABLE TRIGGER workflow_definition_versions_audit_commit_check;
ALTER TABLE entity_action_versions ENABLE TRIGGER entity_action_versions_audit_commit_check;
ALTER TABLE comments ENABLE TRIGGER comments_audit_commit_check;
ALTER TABLE record_links ENABLE TRIGGER record_links_audit_commit_check;
COMMIT;

-- Schema backfill (P10-01, ADR-009 D7): tenant A has a finished job on its
-- ticket type, tenant B a running one on its own. Both queue and both fail the
-- shared record id a1, so a queue or failure probe by record alone would meet
-- tenant B's rows.
INSERT INTO schema_backfills (tenant_id, entity_definition_id, target_version, state, default_keys) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000006a1', 1, 'done', '{priority}'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 2, 'running', '{priority}');
INSERT INTO schema_backfill_pending (tenant_id, entity_definition_id, target_version, record_id) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000006a1', 1, '0a000000-0000-4000-8000-0000000000a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 2, '0a000000-0000-4000-8000-0000000000a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 2, '0b000000-0000-4000-8000-0000000000b1');
INSERT INTO schema_backfill_failures (tenant_id, entity_definition_id, target_version, record_id, code) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000006a1', 1, '0a000000-0000-4000-8000-0000000000a1', 'validation_failed'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000006b1', 2, '0a000000-0000-4000-8000-0000000000a1', 'validation_failed');

-- Tenant limits (TICK-751): an operator raised tenant A to 6 and tenant B to
-- 8, each with the config entry its commit check requires.
INSERT INTO tenant_limits (tenant_id, filterable_fields_per_type, updated_by) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 6, 'seed-operator'),
    ('0b000000-0000-4000-8000-00000000000b', 8, 'seed-operator');
INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000016a1', 'config', 'update', 'tenant_limits',
        '0a000000-0000-4000-8000-00000000000a', 'operator:seed-operator', 'system', sha256('{}'::bytea)),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000016b1', 'config', 'update', 'tenant_limits',
        '0b000000-0000-4000-8000-00000000000b', 'operator:seed-operator', 'system', sha256('{}'::bytea));

-- Embedding clients (S23 P8-05, TICK-810). The registry is platform data: two
-- host apps. Both tenants enable host-shared, so a lookup by client_id alone
-- would reach tenant B's row; only tenant B enables host-b-only.
-- Each registry row needs its platform_audit_log entry in this transaction
-- (ADR-004-A3 A3-9, TICK-1266), written as nava_onboard, its only writer;
-- the commit check reads it as the superuser at COMMIT. An explicit block, so
-- SET LOCAL holds and the entries and the rows commit together.
BEGIN;
SET LOCAL ROLE nava_onboard;
INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source) VALUES
    (gen_random_uuid(), 'create', 'embedding_client_registry', 'host-shared', 'operator:seed-operator', 'system'),
    (gen_random_uuid(), 'create', 'embedding_client_registry', 'host-b-only', 'operator:seed-operator', 'system');
RESET ROLE;
INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by) VALUES
    ('host-shared', 'Shared host app', 'browser', 'seed-operator'),
    ('host-b-only', 'Sample host app', 'browser', 'seed-operator');
COMMIT;
-- TICK-815: the commit check on embedding_client is off for these bare fixture rows,
-- in their own transaction, and back on before it commits.
BEGIN;
ALTER TABLE embedding_client DISABLE TRIGGER embedding_client_audit_commit_check;
INSERT INTO embedding_client (tenant_id, client_id, id, allowed_origins, state, rate_limit_share, created_by) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 'host-shared', '0a000000-0000-4000-8000-0000000019a1', '{https://a.example.test}',
        'enabled', 0.50, '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', 'host-shared', '0b000000-0000-4000-8000-0000000019b1', '{https://b.example.test}',
        'enabled', 0.75, '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', 'host-b-only', '0b000000-0000-4000-8000-0000000019b2', '{https://b2.example.test}',
        'disabled', 0.25, '0b000000-0000-4000-8000-0000000003b1');
ALTER TABLE embedding_client ENABLE TRIGGER embedding_client_audit_commit_check;
COMMIT;

-- TICK-1451 (ADR-013-A1): each tenant's first user has a time zone, so a probe
-- that reads or writes tenant B's preference has a row to find.
INSERT INTO principal_preferences (tenant_id, principal_id, time_zone) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000003a1', 'Europe/Berlin'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000003b1', 'Asia/Tokyo');

-- TICK-1406 (ADR-007-A2 A2-5): each tenant has a theme, so a probe that reads
-- or writes tenant B's theme has a row to find.
-- The commit check is off for these bare fixture rows, in their own transaction.
BEGIN;
ALTER TABLE tenant_theme DISABLE TRIGGER tenant_theme_audit_commit_check;
INSERT INTO tenant_theme (tenant_id, body) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '{"light": {"color-accent": "#1f5fbf"}}'),
    ('0b000000-0000-4000-8000-00000000000b', '{"light": {"color-accent": "#b3261e"}}');
ALTER TABLE tenant_theme ENABLE TRIGGER tenant_theme_audit_commit_check;
COMMIT;

-- TICK-1512 (ADR-017 D14): each tenant has outside-access settings, switched
-- off, so a probe that reads or writes tenant B's has a row to find. The commit
-- check is off for these bare fixture rows, in their own transaction.
BEGIN;
ALTER TABLE external_access_settings DISABLE TRIGGER external_access_settings_audit_commit_check;
INSERT INTO external_access_settings (tenant_id, doc) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '{"enabled": false, "types": {}}'),
    ('0b000000-0000-4000-8000-00000000000b', '{"enabled": false, "types": {}}');
ALTER TABLE external_access_settings ENABLE TRIGGER external_access_settings_audit_commit_check;
COMMIT;

-- TICK-1419 (ADR-012-A1 A1-8): each tenant has a pending ACL change request
-- on its ticket type, so a probe that reads or decides tenant B's request has
-- a row to find. The commit check is off for these bare fixture rows, in
-- their own transaction.
BEGIN;
ALTER TABLE access_change_request DISABLE TRIGGER access_change_request_audit_commit_check;
INSERT INTO access_change_request (tenant_id, id, kind, definition_id, base_acl_version, rules, masks, requested_by, expires_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000020a1', 'acl',
        '0a000000-0000-4000-8000-0000000006a1', 1, '[]', '[]', '0a000000-0000-4000-8000-0000000003a1', now() + interval '7 days'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000020b1', 'acl',
        '0b000000-0000-4000-8000-0000000006b1', 1, '[]', '[]', '0b000000-0000-4000-8000-0000000003b1', now() + interval '7 days');
ALTER TABLE access_change_request ENABLE TRIGGER access_change_request_audit_commit_check;
COMMIT;

-- TICK-1575 (ADR-019 D11): each tenant has a live date-sweep chain, a sweep
-- state for its shared_claim/triage definition 0d…9d2, and one fired row on
-- its first record, so a probe that reads, repoints, advances, deletes or
-- fires across tenants has a row to find. The heads are due in an hour, so
-- nava_purge's dead-chain policy shows neither. The tables are exempt from
-- the commit check.
INSERT INTO date_sweep_head (tenant_id, next_outbox_id, next_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000021a1', now() + interval '1 hour'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000021b1', now() + interval '1 hour');
INSERT INTO date_sweep_state (tenant_id, definition_id, sweep_from, swept_through) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0d000000-0000-4000-8000-0000000009d2', '2026-12-01', '2026-12-17'),
    ('0b000000-0000-4000-8000-00000000000b', '0d000000-0000-4000-8000-0000000009d2', '2026-12-01', '2026-12-17');
INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000000a1', '0d000000-0000-4000-8000-0000000009d2', '2027-01-17', 'started'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000000b1', '0d000000-0000-4000-8000-0000000009d2', '2027-01-17', 'started');

-- TICK-1534 (ADR-017 D3, ADR-017-E2): the portal tables. Each tenant has a live
-- address and one outside user, whose email address, domain, customer name,
-- token, bot proof and challenge address repeat across tenants on purpose: a
-- lookup by one alone would find both tenants' rows. Nothing is expired, so the
-- purge policies show none. The commit checks are off for these bare fixture
-- rows, in their own transaction.
BEGIN;
ALTER TABLE portal_address DISABLE TRIGGER portal_address_platform_audit_commit_check;
-- A sign-in under way lives ten minutes: these begin tomorrow, so that they
-- outlive the run (TICK-1639).
ALTER TABLE external_customer DISABLE TRIGGER external_customer_audit_commit_check;
ALTER TABLE external_customer_domain DISABLE TRIGGER external_customer_domain_audit_commit_check;
ALTER TABLE external_connection DISABLE TRIGGER external_connection_audit_commit_check;
INSERT INTO principals (tenant_id, id, kind, email, enabled, synced_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000022a1', 'external', 'pat@outside.example.test', true, now()),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000022b1', 'external', 'pat@outside.example.test', true, now());
INSERT INTO portal_address (host, tenant_id) VALUES
    ('tenant-a.portal.example.test', '0a000000-0000-4000-8000-00000000000a'),
    ('tenant-b.portal.example.test', '0b000000-0000-4000-8000-00000000000b');
INSERT INTO external_customer (tenant_id, id, name) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000023a1', 'Shared Customer'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000023b1', 'Shared Customer');
INSERT INTO external_customer_domain (tenant_id, domain, customer_id) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 'outside.example.test', '0a000000-0000-4000-8000-0000000023a1'),
    ('0b000000-0000-4000-8000-00000000000b', 'outside.example.test', '0b000000-0000-4000-8000-0000000023b1');
INSERT INTO external_connection (tenant_id, id, customer_id, label, issuer, client_id, client_secret_ref) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000027a1', '0a000000-0000-4000-8000-0000000023a1', 'Shared Customer', 'https://idp.outside.example.test', 'nava', 'shared-customer'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000027b1', '0b000000-0000-4000-8000-0000000023b1', 'Shared Customer', 'https://idp.outside.example.test', 'nava', 'shared-customer');
INSERT INTO external_login_state (tenant_id, state_hash, connection_id, browser_hash, nonce, code_verifier, created_at, expires_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', sha256('state'), '0a000000-0000-4000-8000-0000000027a1', sha256('browser'), 'nonce', 'verifier', now() + interval '1 day', now() + interval '1 day'),
    ('0b000000-0000-4000-8000-00000000000b', sha256('state'), '0b000000-0000-4000-8000-0000000027b1', sha256('browser'), 'nonce', 'verifier', now() + interval '1 day', now() + interval '1 day');
INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, customer_id, email_domain, state) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000024a1', '0a000000-0000-4000-8000-0000000022a1', 'email', 'pat@outside.example.test', '0a000000-0000-4000-8000-0000000023a1', 'outside.example.test', 'active'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000024b1', '0b000000-0000-4000-8000-0000000022b1', 'email', 'pat@outside.example.test', '0b000000-0000-4000-8000-0000000023b1', 'outside.example.test', 'active');
-- A person who signs in at the connected company (TICK-1726): the only kind of
-- row nava_portal may update, so the probes of its two update policies can fail.
INSERT INTO principals (tenant_id, id, kind, email, enabled, synced_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000022a2', 'external', 'sam@outside.example.test', true, now()),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000022b2', 'external', 'sam@outside.example.test', true, now());
INSERT INTO external_identity (tenant_id, id, principal_id, method, connection_id, subject, customer_id, email_domain, state) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000024a2', '0a000000-0000-4000-8000-0000000022a2', 'oidc', '0a000000-0000-4000-8000-0000000027a1', 'sam', '0a000000-0000-4000-8000-0000000023a1', 'outside.example.test', 'active'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000024b2', '0b000000-0000-4000-8000-0000000022b2', 'oidc', '0b000000-0000-4000-8000-0000000027b1', 'sam', '0b000000-0000-4000-8000-0000000023b1', 'outside.example.test', 'active');
INSERT INTO external_invitation (tenant_id, id, email, customer_id, expires_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000025a1', 'new@outside.example.test', '0a000000-0000-4000-8000-0000000023a1', now() + interval '7 days'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000025b1', 'new@outside.example.test', '0b000000-0000-4000-8000-0000000023b1', now() + interval '7 days');
INSERT INTO external_challenge (tenant_id, id, address_key, code_hmac, browser_hash, over_limit, expires_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000026a1', 'pat@outside.example.test', sha256('code'), sha256('browser'), false, now() + interval '1 day'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000026b1', 'pat@outside.example.test', sha256('code'), sha256('browser'), false, now() + interval '1 day');
INSERT INTO external_code_day (tenant_id, day, new_codes, all_codes) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '2026-12-24', 1, 2),
    ('0b000000-0000-4000-8000-00000000000b', '2026-12-24', 1, 2);
INSERT INTO external_bot_proof (tenant_id, proof_hash, expires_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', sha256('proof'), now() + interval '1 day'),
    ('0b000000-0000-4000-8000-00000000000b', sha256('proof'), now() + interval '1 day');
INSERT INTO external_session (tenant_id, token_hash, identity_id, expires_at, idle_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', sha256('token'), '0a000000-0000-4000-8000-0000000024a1', now() + interval '7 days', now()),
    ('0b000000-0000-4000-8000-00000000000b', sha256('token'), '0b000000-0000-4000-8000-0000000024b1', now() + interval '7 days', now());
INSERT INTO external_consent (tenant_id, identity_id, version) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000024a1', '1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000024b1', '1');
ALTER TABLE portal_address ENABLE TRIGGER portal_address_platform_audit_commit_check;
ALTER TABLE external_customer ENABLE TRIGGER external_customer_audit_commit_check;
ALTER TABLE external_customer_domain ENABLE TRIGGER external_customer_domain_audit_commit_check;
ALTER TABLE external_connection ENABLE TRIGGER external_connection_audit_commit_check;
COMMIT;

-- TICK-1664 (S85 P23-02): one secret, one wrap and one connector per tenant,
-- all under the same key and names. Not real ciphertext.
-- Tenant B's second secret (...28b2) has no wrap (TICK-1665), so that no foreign
-- key refuses its delete: only the tenant check can.
BEGIN;
ALTER TABLE tenant_secret DISABLE TRIGGER tenant_secret_audit_commit_check;
ALTER TABLE tenant_adapter DISABLE TRIGGER tenant_adapter_audit_commit_check;
INSERT INTO tenant_secret (tenant_id, id, kind, version, ciphertext) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000028a1', 'inbound_hmac', 1, sha256('value')),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000028b1', 'inbound_hmac', 1, sha256('value')),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000028b2', 'inbound_hmac', 1, sha256('value'));
INSERT INTO tenant_secret_key (tenant_id, secret_id, kek_id, secret_version, wrapped_dek) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000028a1', 'inbound:local:s1:00000000000000000000000000000001', 1, sha512('key')),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000028b1', 'inbound:local:s1:00000000000000000000000000000001', 1, sha512('key'));
INSERT INTO tenant_adapter (tenant_id, adapter_key, id, enabled, adapter_version) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 'webhook.generic', '0a000000-0000-4000-8000-0000000029a1', true, 1),
    ('0b000000-0000-4000-8000-00000000000b', 'webhook.generic', '0b000000-0000-4000-8000-0000000029b1', true, 1);
ALTER TABLE tenant_secret ENABLE TRIGGER tenant_secret_audit_commit_check;
ALTER TABLE tenant_adapter ENABLE TRIGGER tenant_adapter_audit_commit_check;
COMMIT;

-- TICK-1348 (S37 P13-10): each tenant's AI settings, model, agent and one open
-- agent run with everything a run can have, all under the same names. Tenant B
-- has a second run (...30b2). Not real keys or hashes. The runs are open, so
-- nava_purge must see none of it.
BEGIN;
ALTER TABLE tenant_ai_settings DISABLE TRIGGER tenant_ai_settings_audit_commit_check;
ALTER TABLE ai_model_config DISABLE TRIGGER ai_model_config_audit_commit_check;
ALTER TABLE agent_version DISABLE TRIGGER agent_version_audit_commit_check;
INSERT INTO tenant_ai_settings (tenant_id, turn_text_retention_days) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 0),
    ('0b000000-0000-4000-8000-00000000000b', 0);
INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, base_url, model, created_by) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000031a1', 1, 'triage', 'ai.openai_compatible', 'https://models.example.test', 'm', '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000031b1', 1, 'triage', 'ai.openai_compatible', 'https://models.example.test', 'm', '0b000000-0000-4000-8000-0000000003b1');
INSERT INTO agent_version (tenant_id, agent_key, version, id, source, spec) VALUES
    ('0a000000-0000-4000-8000-00000000000a', 'triage', 1, '0a000000-0000-4000-8000-0000000032a1', 'tenant', '{}'),
    ('0b000000-0000-4000-8000-00000000000b', 'triage', 1, '0b000000-0000-4000-8000-0000000032b1', 'tenant', '{}');
INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id, agent_key, agent_version, model_config_id, model_config_version, autonomy) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000030a1', 'shared-run-key', 'shared-workflow', '0d000000-0000-4000-8000-0000000030d1', '0a000000-0000-4000-8000-0000000000a1', 'triage', 1, '0a000000-0000-4000-8000-0000000031a1', 1, 'suggest'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000030b1', 'shared-run-key', 'shared-workflow', '0d000000-0000-4000-8000-0000000030d1', '0b000000-0000-4000-8000-0000000000b1', 'triage', 1, '0b000000-0000-4000-8000-0000000031b1', 1, 'suggest'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000030b2', 'second-run-key', 'shared-workflow', '0d000000-0000-4000-8000-0000000030d1', '0b000000-0000-4000-8000-0000000000b1', 'triage', 1, '0b000000-0000-4000-8000-0000000031b1', 1, 'suggest');
INSERT INTO agent_run_key (tenant_id, run_id, key) SELECT tenant_id, id, sha256('key') FROM agent_run;
INSERT INTO agent_payload (tenant_id, run_id, mac, encoding, bytes) SELECT tenant_id, id, sha256('mac'), 'json/plain', 'text' FROM agent_run;
INSERT INTO agent_turn (tenant_id, run_id, turn_no, role, content, content_hash, prev_hash, hash)
    SELECT tenant_id, id, 1, 'assistant', '"text"', sha256('c'), sha256('p'), sha256('h') FROM agent_run;
INSERT INTO agent_action (tenant_id, run_id, call_no, kind, target, policy, idempotency_key)
    SELECT tenant_id, id, 1, 'record.update', '{}', 'needs_approval', run_key || ':1' FROM agent_run;
INSERT INTO ai_suggestion (tenant_id, id, run_id, call_no, payload, expires_at)
    SELECT tenant_id, id, id, 1, '{}', now() + interval '1 day' FROM agent_run;
ALTER TABLE tenant_ai_settings ENABLE TRIGGER tenant_ai_settings_audit_commit_check;
ALTER TABLE ai_model_config ENABLE TRIGGER ai_model_config_audit_commit_check;
ALTER TABLE agent_version ENABLE TRIGGER agent_version_audit_commit_check;
COMMIT;

-- TICK-1684 (S20 P25-01): one app with a key and one agent per tenant, all under
-- the same names and the same key hash. An installation and its account share an
-- id. Tenant B's third account (...30b3) has no installation, so that no unique
-- constraint refuses one: only the foreign key can.
BEGIN;
ALTER TABLE app_installation DISABLE TRIGGER app_installation_audit_commit_check;
INSERT INTO principals (tenant_id, id, kind, enabled, display_name, synced_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000030a1', 'app', true, 'Numbers', now()),
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000030a2', 'app', true, 'Triage', now()),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000030b1', 'app', true, 'Numbers', now()),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000030b2', 'app', true, 'Triage', now()),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000030b3', 'app', true, 'Spare', now());
INSERT INTO app_installation (tenant_id, id, principal_id, kind, app_key, agent_key, display_name, scopes, installed_by) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000030a1', '0a000000-0000-4000-8000-0000000030a1', 'app', 'numbers', NULL, 'Numbers', '{number_format:read}', '0a000000-0000-4000-8000-0000000003a1'),
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000030a2', '0a000000-0000-4000-8000-0000000030a2', 'agent', NULL, 'triage', 'Triage', '{entity_type:read,records:read}', '0a000000-0000-4000-8000-0000000003a1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000030b1', '0b000000-0000-4000-8000-0000000030b1', 'app', 'numbers', NULL, 'Numbers', '{number_format:read}', '0b000000-0000-4000-8000-0000000003b1'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000030b2', '0b000000-0000-4000-8000-0000000030b2', 'agent', NULL, 'triage', 'Triage', '{entity_type:read,records:read}', '0b000000-0000-4000-8000-0000000003b1');
INSERT INTO scoped_token (tenant_id, id, token_hash, audience, installation_id, principal_id, scopes, issued_by, expires_at) VALUES
    ('0a000000-0000-4000-8000-00000000000a', '0a000000-0000-4000-8000-0000000031a1', sha256('api-key'), 'api', '0a000000-0000-4000-8000-0000000030a1', '0a000000-0000-4000-8000-0000000030a1', '{number_format:read}', '0a000000-0000-4000-8000-0000000003a1', now() + interval '30 days'),
    ('0b000000-0000-4000-8000-00000000000b', '0b000000-0000-4000-8000-0000000031b1', sha256('api-key'), 'api', '0b000000-0000-4000-8000-0000000030b1', '0b000000-0000-4000-8000-0000000030b1', '{number_format:read}', '0b000000-0000-4000-8000-0000000003b1', now() + interval '30 days');
ALTER TABLE app_installation ENABLE TRIGGER app_installation_audit_commit_check;
COMMIT;
