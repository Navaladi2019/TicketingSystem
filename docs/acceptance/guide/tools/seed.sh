#!/bin/sh
# Acceptance guide (TICK-287): seeds the two demo tenants of realm `nava` into
# the platform database and runs one group sync cycle, so the seeded Keycloak
# users (alice, admin-a, bob) resolve in GET /api/v1/me.
#
# S8 (TICK-346) adds what onboarding gives every new tenant, which these two
# tenants never went through: tenant A's `admins` group (Keycloak group
# /t/<A>/admins with admin@tenant-a.test in it, its `groups` row from group
# sync, and the `tenant_admin_group` row; TODO-S8-01), and the `incident`,
# `request` and `change` types at version 1 in both tenants, from
# internal/metadata/templates/. The version 1 schema is the template's
# `schema` member as written in the file (json `->` keeps its bytes), so its
# schema_sha256 is the SHA-256 of those bytes, as onboarding writes it.
#
# The stack has no seed command or onboarding of the realm's fixed tenants, so
# this writes what S3 and S5's acceptance kits wrote by hand: tenants A and B
# (`active`), their identity binding under the pinned issuer, and their email
# domains, as the bootstrap superuser over the postgres container's Unix
# socket, each tenant's rows with their platform entry (see platform_entry).
# Idempotent: run it again at any time.
#
# Usage, from anywhere, with the stack up:  sh docs/acceptance/guide/tools/seed.sh
set -eu
cd "$(dirname "$0")/../../../.."

# Git Bash would rewrite /run/... in the container command. Only for docker:
# exported for the whole script it also stops Git Bash from mapping curl's
# `-o /dev/null`, and curl fails with exit 23 on a Windows host (TICK-623).
dc() { MSYS_NO_PATHCONV=1 docker compose "$@"; }

# .env applies as it does to compose (KEYCLOAK_PUBLIC_URL, COMPOSE_PROJECT_NAME).
if [ -f .env ]; then set -a; . ./.env; set +a; fi

ISSUER="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}/realms/nava"
A=00000000-0000-4000-8000-0000000000a1
B=00000000-0000-4000-8000-0000000000b1

# Platform entries (ADR-004-A3 A3-11, A3-15; TICK-1289): since migration
# 20261205120000 a COMMIT that inserts a tenants, tenant_identity_binding,
# tenant_email_domain, tenant_admin_group or tenant_auditor_group row fails
# with 23514 (platform_audit_commit_check) unless the same transaction holds a
# platform_audit_log entry for subject tenant, key = the tenant id. Superusers
# get no exception. platform_entry ACTION TENANT CONDITION is the psql text
# that writes that entry as nava_onboard (the one role with an INSERT policy),
# as scripts/dev/demo-outbox.sh and platformtest.TenantSQL do, but only when
# CONDITION (SQL, run as the superuser before the switch) says this
# transaction really inserts a checked row: a re-run inserts nothing and so
# writes no entry, and the audit log never says `create` for a tenant that
# already existed. The commit check runs as the committing superuser, which
# reads the log past RLS. Every caller runs it inside BEGIN ... COMMIT.
platform_entry() {
  cat <<EOF
SELECT ($3) AS seed_entry \gset
\if :seed_entry
SET LOCAL ROLE nava_onboard;
INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source)
  VALUES (gen_random_uuid(), '$1', 'tenant', '$2', 'operator:fixture', 'onboarding')
  ON CONFLICT ON CONSTRAINT platform_audit_log_commit_key DO NOTHING;
RESET ROLE;
\endif
EOF
}

# One tenant's onboarding rows in one transaction, as onboarding writes them
# (internal/onboard): `create` covers the tenants row and its domain, `update`
# the identity binding (and a domain added to a tenant that already exists).
seed_tenant() { # tenant id, IdP alias, email domain
  cat <<EOF
BEGIN;
$(platform_entry create "$1" "NOT EXISTS (SELECT 1 FROM tenants WHERE id = '$1')")
$(platform_entry update "$1" "NOT EXISTS (SELECT 1 FROM tenant_identity_binding WHERE tenant_id = '$1' AND issuer = '$ISSUER' AND org_id = '$1')
  OR (EXISTS (SELECT 1 FROM tenants WHERE id = '$1')
      AND NOT EXISTS (SELECT 1 FROM tenant_email_domain WHERE tenant_id = '$1' AND domain = '$3'))")
-- platform-entry: entry above (platform_entry in this transaction)
-- access_two_person off: the kits before S53 publish widening access with one
-- admin (ADR-012-A1 A1-12). A kit that tests the rule turns it on.
INSERT INTO tenants (id, state, access_two_person) VALUES ('$1', 'active', false) ON CONFLICT (id) DO NOTHING;
-- platform-entry: entry above (platform_entry in this transaction)
INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id, idp_aliases)
  VALUES ('$1', '$ISSUER', '$1', '{$2}') ON CONFLICT DO NOTHING;
-- platform-entry: entry above (platform_entry in this transaction)
INSERT INTO tenant_email_domain (tenant_id, domain) VALUES ('$1', '$3') ON CONFLICT DO NOTHING;
COMMIT;
EOF
}

echo "seed: tenants A and B, issuer $ISSUER"
dc exec -T postgres sh -c \
  'PGPASSWORD=$(cat /run/pg_superuser_password) psql -q -v ON_ERROR_STOP=1 -U pgadmin -d nava' <<SQL
$(seed_tenant "$A" idp-tenant-a tenant-a.test)
$(seed_tenant "$B" idp-tenant-b tenant-b.test)
SELECT t.id AS tenant, t.state, b.issuer FROM tenants t JOIN tenant_identity_binding b ON b.tenant_id = t.id
 WHERE t.id IN ('$A', '$B') ORDER BY 1;
SQL

# The audit chain head and first audit.seal start row of each tenant
# (ADR-001-A6.2, ADR-004 R16; TICK-794): onboarding writes them
# (onboard.PGStore.SeedAuditChain) and migration B wrote them for the tenants
# that existed then, but A and B are inserted here, after the migrations.
# Without a head, GET /api/v1/audit/entries:export answers 500 and nothing is
# ever sealed. These are the rows of migration B's audit_seed_chain_heads(),
# with its UUIDv7 ids (audit_seed_uuidv7()), for A and B only. The head is the
# idempotency record: when the tenant has one, nothing else is written, so a
# re-run leaves one head and one seal lineage. No ON CONFLICT on the outbox: a
# seal row with no head would be corruption, and the unique dedupe key fails
# the script on it. The post-check counts only the seal rows this run wrote,
# never the outbox as a whole: nava-purge deletes a dispatched seal row after 7
# days (MinOutboxDispatchedRetention), so on an older stack the tenant's
# audit.seal:1 row is gone and a re-run correctly writes nothing.
echo "seed: audit chain head and first seal row in A and B"
dc exec -T postgres sh -c \
  'PGPASSWORD=$(cat /run/pg_superuser_password) psql -q -v ON_ERROR_STOP=1 -U pgadmin -d nava' <<SQL
DO \$\$
DECLARE
  tid uuid;
  seal_id uuid;
  n bigint;
  heads bigint := 0;
  seals bigint := 0;
BEGIN
  FOR tid IN SELECT unnest(ARRAY['$A', '$B']::uuid[]) LOOP
    PERFORM set_config('app.tenant_id', tid::text, true);
    seal_id := audit_seed_uuidv7();
    INSERT INTO audit_chain_head (tenant_id, id, next_seal_outbox_id, next_seal_at)
    VALUES (tid, audit_seed_uuidv7(), seal_id, now())
    ON CONFLICT DO NOTHING;
    GET DIAGNOSTICS n = ROW_COUNT;
    CONTINUE WHEN n = 0;
    heads := heads + 1;
    INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq,
        causation_id, causation_depth, payload, trace_context)
    VALUES (seal_id, tid, 'audit.seal', 1, 'audit.seal:1', 'audit.seal:' || seal_id::text, 1,
        seal_id, 0, '{}', NULL);
    GET DIAGNOSTICS n = ROW_COUNT;
    seals := seals + n;
  END LOOP;
  PERFORM set_config('app.tenant_id', '', true);
  IF (SELECT count(*) FROM audit_chain_head WHERE tenant_id IN ('$A', '$B')) <> 2 THEN
    RAISE EXCEPTION 'a seeded tenant has no audit chain head';
  END IF;
  IF seals <> heads THEN
    RAISE EXCEPTION 'wrote % audit chain heads but % first audit.seal rows', heads, seals;
  END IF;
  RAISE NOTICE 'seed: % new audit chain heads, % first audit.seal rows', heads, seals;
END \$\$;
SELECT h.tenant_id AS tenant, h.version AS head_version, h.seq AS sealed_seq
  FROM audit_chain_head h WHERE h.tenant_id IN ('$A', '$B') ORDER BY 1;
SQL

# Tenant A's admins group in Keycloak, with admin@tenant-a.test in it
# (onboarding creates it for a new tenant). Idempotent: 409 means it exists.
KC="http://127.0.0.1:${KEYCLOAK_PORT:-18081}"
kc_token=$(curl -fsS -X POST "$KC/realms/master/protocol/openid-connect/token" \
  -d grant_type=password -d client_id=admin-cli \
  --data-urlencode "username=${KEYCLOAK_ADMIN:-admin}" \
  --data-urlencode "password=${KEYCLOAK_ADMIN_PASSWORD:-dev-only-admin}" |
  sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p')
[ -n "$kc_token" ] || { echo "seed: no Keycloak admin token from $KC" >&2; exit 1; }
kc() { curl -fsS -H "Authorization: Bearer $kc_token" -H 'Content-Type: application/json' "$@"; }
first_id() { sed -n 's/^[^{]*{"id":"\([^"]*\)".*/\1/p' | head -n 1; }
parent=$(kc "$KC/admin/realms/nava/group-by-path/t/$A" | first_id)
[ -n "$parent" ] || { echo "seed: no group /t/$A in realm nava" >&2; exit 1; }
# The status code goes on its own last line after the body: no `-o /dev/null`,
# which the native curl.exe cannot open under MSYS_NO_PATHCONV (TICK-609).
code=$(curl -sS -w '\n%{http_code}' -X POST -H "Authorization: Bearer $kc_token" \
  -H 'Content-Type: application/json' -d '{"name":"admins"}' "$KC/admin/realms/nava/groups/$parent/children" |
  tail -n 1)
case $code in 201|409) ;; *) echo "seed: creating /t/$A/admins answered HTTP $code" >&2; exit 1 ;; esac
admins=$(kc "$KC/admin/realms/nava/group-by-path/t/$A/admins" | first_id)
user=$(kc "$KC/admin/realms/nava/users?username=admin%40tenant-a.test&exact=true" | sed 's/^\[//' | first_id)
[ -n "$admins" ] && [ -n "$user" ] || { echo "seed: no admins group or no admin@tenant-a.test" >&2; exit 1; }
kc -X PUT "$KC/admin/realms/nava/users/$user/groups/$admins" >/dev/null
echo "seed: admin@tenant-a.test is in /t/$A/admins"
# Tenant B's admins group too, with no member: the default incident ACL names
# the tenant's admins group, and a tenant with none gets no default (A5), so
# both seeded tenants need the row. B has no admin user in the realm.
parentb=$(kc "$KC/admin/realms/nava/group-by-path/t/$B" | first_id)
[ -n "$parentb" ] || { echo "seed: no group /t/$B in realm nava" >&2; exit 1; }
code=$(curl -sS -w '
%{http_code}' -X POST -H "Authorization: Bearer $kc_token"   -H 'Content-Type: application/json' -d '{"name":"admins"}' "$KC/admin/realms/nava/groups/$parentb/children" |
  tail -n 1)
case $code in 201|409) ;; *) echo "seed: creating /t/$B/admins answered HTTP $code" >&2; exit 1 ;; esac
echo "seed: /t/$B/admins exists"

echo "seed: one group sync cycle (nava-groupsync --once)"
dc run --rm --no-deps nava-groupsync --once

# The admins group's platform id, the entity types at version 1. Template
# bytes go in as dollar-quoted literals, so a template holding "$tpl$" would
# end the literal early: refuse before it is used.
#
# The definition and version ids are deliberately random (gen_random_uuid()),
# where onboarding uses UUIDv5 over tenant, key and version
# (onboard.EntityDefinitionID / EntityVersionID). Onboarding needs fixed ids
# so that a retry after a crash names the same rows. This script gets its
# idempotency from ON CONFLICT on the unique keys instead: (tenant_id, key) for
# a type, (tenant_id, definition_id, version) for a version. Nothing can
# observe the difference: no API response carries either id (EntityTypeVersion
# and EntityTypeSummary are addressed by key and version number), and every
# reader, publish included, finds a type by key and joins on whatever id it
# has.
for t in incident request change; do
  if grep -q '\$tpl\$' "internal/metadata/templates/$t.json"; then
    echo "seed: internal/metadata/templates/$t.json contains \$tpl\$, the dollar-quote delimiter; change the delimiter" >&2
    exit 1
  fi
done
tpl() { cat "internal/metadata/templates/$1.json"; }
# pointer_missing TENANT: SQL that is true when the pointer inserts below give
# TENANT a new tenant_admin_group or tenant_auditor_group row (both keyed by
# tenant_id alone).
pointer_missing() {
  printf '%s' "(NOT EXISTS (SELECT 1 FROM tenant_admin_group WHERE tenant_id = '$1')
    AND EXISTS (SELECT 1 FROM groups WHERE tenant_id = '$1' AND path = '/t/$1/admins'))
  OR (NOT EXISTS (SELECT 1 FROM tenant_auditor_group WHERE tenant_id = '$1')
    AND EXISTS (SELECT 1 FROM groups WHERE tenant_id = '$1' AND path = '/t/$1/auditors'))"
}
echo "seed: tenant A's admin group, incident/request/change at version 1 in A and B"
dc exec -T postgres sh -c \
  'PGPASSWORD=$(cat /run/pg_superuser_password) psql -q -v ON_ERROR_STOP=1 -U pgadmin -d nava' <<SQL
-- The two group pointers (A3-15: update), in one transaction with each
-- tenant's entry, written only for a tenant that gets a new pointer row.
BEGIN;
$(platform_entry update "$A" "$(pointer_missing "$A")")
$(platform_entry update "$B" "$(pointer_missing "$B")")
-- platform-entry: entry above (platform_entry in this transaction)
INSERT INTO tenant_admin_group (tenant_id, group_id)
  SELECT tenant_id, id FROM groups WHERE tenant_id IN ('$A', '$B') AND path = '/t/' || tenant_id::text || '/admins'
  ON CONFLICT DO NOTHING;
DO \$\$ BEGIN
  IF (SELECT count(*) FROM tenant_admin_group WHERE tenant_id IN ('$A', '$B')) <> 2 THEN
    RAISE EXCEPTION 'no groups row for an admins group after group sync';
  END IF;
END \$\$;
-- Auditors groups (P5-18): the realm import creates /t/<tenant>/auditors and
-- group sync the groups rows; the pointer rows of tenants onboarded before
-- tenant_auditor_group are written here, as the migrator.
-- platform-entry: entry above (platform_entry in this transaction)
INSERT INTO tenant_auditor_group (tenant_id, group_id)
  SELECT tenant_id, id FROM groups WHERE tenant_id IN ('$A', '$B') AND path = '/t/' || tenant_id::text || '/auditors'
  ON CONFLICT DO NOTHING;
DO \$\$ BEGIN
  IF (SELECT count(*) FROM tenant_auditor_group WHERE tenant_id IN ('$A', '$B')) <> 2 THEN
    RAISE EXCEPTION 'no groups row for an auditors group after group sync';
  END IF;
END \$\$;
COMMIT;
CREATE TEMP TABLE seed_tpl (name text, doc json);
INSERT INTO seed_tpl VALUES
  ('Incident', \$tpl\$$(tpl incident)\$tpl\$),
  ('Request', \$tpl\$$(tpl request)\$tpl\$),
  ('Change', \$tpl\$$(tpl change)\$tpl\$);
-- The seeded entity types stand for history written before the audit log
-- (S14 AC2): their versions get no entry here, and audit_backfill_s8()
-- re-run after the seed gives them their backfilled entries. Migration B
-- (P5-32) put the commit check on both tables, so it is off for this one
-- transaction and back on before it commits.
BEGIN;
ALTER TABLE entity_definitions DISABLE TRIGGER entity_definitions_audit_commit_check;
ALTER TABLE entity_definition_versions DISABLE TRIGGER entity_definition_versions_audit_commit_check;
INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version)
  SELECT t.id, gen_random_uuid(), s.doc->>'key', s.name, s.doc->>'number_prefix', 1
  FROM seed_tpl s CROSS JOIN tenants t WHERE t.id IN ('$A', '$B')
  ON CONFLICT DO NOTHING;
INSERT INTO entity_definition_versions
  (tenant_id, id, definition_id, version, schema, schema_sha256, fixed_columns, states, compat, published_by)
  SELECT d.tenant_id, gen_random_uuid(), d.id, 1, s.doc->'schema',
         sha256(convert_to((s.doc->'schema')::text, 'UTF8')),
         (s.doc->'fixed_columns')::jsonb, (s.doc->'states')::jsonb, 'initial', NULL
  FROM seed_tpl s JOIN entity_definitions d ON d.key = s.doc->>'key'
  WHERE d.tenant_id IN ('$A', '$B')
  ON CONFLICT DO NOTHING;
ALTER TABLE entity_definitions ENABLE TRIGGER entity_definitions_audit_commit_check;
ALTER TABLE entity_definition_versions ENABLE TRIGGER entity_definition_versions_audit_commit_check;
COMMIT;
SELECT d.tenant_id AS tenant, d.key, d.current_version, encode(v.schema_sha256, 'hex') AS v1_schema_sha256
  FROM entity_definitions d JOIN entity_definition_versions v
    ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = 1
 WHERE d.tenant_id IN ('$A', '$B') ORDER BY 1, 2;
SQL
# The default incident ACL (P3-35): what onboarding publishes for a new tenant,
# given to these two tenants, which never went through onboarding, by the same
# code (nava-onboard reconcile-default-acl, which also writes the audit entry).
# It replaces the temporary allow-all seed ACL (D-3-27): record authorization
# fails closed, so the incident type needs a published ACL, and this is the
# real one. Idempotent: a type that already has an ACL version keeps it. A
# database seeded by an earlier version of this script still has the allow-all
# version 1; drop the volumes and seed again to get the default.
echo "seed: default incident ACL in A and B (nava-onboard reconcile-default-acl)"
dc exec -T nava-onboard nava-onboard reconcile-default-acl "$A" "$B"
dc exec -T postgres sh -c   'PGPASSWORD=$(cat /run/pg_superuser_password) psql -q -v ON_ERROR_STOP=1 -U pgadmin -d nava' <<SQL
DO \$\$ BEGIN
  IF (SELECT count(*) FROM acl_versions a JOIN entity_definitions d ON d.tenant_id = a.tenant_id AND d.id = a.entity_definition_id
      WHERE d.tenant_id IN ('$A', '$B') AND d.key = 'incident') < 2 THEN
    RAISE EXCEPTION 'a seeded incident type has no ACL';
  END IF;
END \$\$;
SELECT d.tenant_id AS tenant, a.version AS incident_acl_version, a.published_by IS NULL AS default_acl
  FROM acl_versions a JOIN entity_definitions d ON d.tenant_id = a.tenant_id AND d.id = a.entity_definition_id
 WHERE d.tenant_id IN ('$A', '$B') AND d.key = 'incident' ORDER BY 1, 2;
SQL
# The seed templates flag x-nava-filterable fields (S22, TICK-752: priority on
# incident and request, risk on change). Onboarding registers them
# (entitytypes.Store.RegisterSeedFilterable: a registry row and a backfill);
# this script inserts the types directly, so it registers them itself
# (TICK-754). The seeded types have no records yet, so a backfill would copy
# nothing: each row goes straight to `ready`, which is where that backfill
# ends. Refuses a type that already has records, and leaves a field that is
# already registered alone (idempotent).
echo "seed: field-index registry rows for the template-flagged fields in A and B"
dc exec -T postgres sh -c   'PGPASSWORD=$(cat /run/pg_superuser_password) psql -q -v ON_ERROR_STOP=1 -U pgadmin -d nava' <<SQL
DO \$\$ BEGIN
  IF EXISTS (
    SELECT 1 FROM entity_definitions d
      JOIN entity_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
      CROSS JOIN LATERAL jsonb_each(v.schema::jsonb->'properties') p(key, prop)
     WHERE d.tenant_id IN ('$A', '$B') AND (p.prop->>'x-nava-filterable')::boolean
       AND NOT EXISTS (SELECT 1 FROM record_index_fields f WHERE f.tenant_id = d.tenant_id AND f.entity_definition_id = d.id AND f.field_key = p.key)
       AND EXISTS (SELECT 1 FROM records r WHERE r.tenant_id = d.tenant_id AND r.entity_definition_id = d.id)) THEN
    RAISE EXCEPTION 'seed: a seeded type with an unregistered flagged field already has records; drop the volumes and seed again';
  END IF;
END \$\$;
INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, progress, requested_version)
SELECT d.tenant_id, gen_random_uuid(), d.id, p.key,
       CASE WHEN p.prop->>'type' IN ('integer', 'number') THEN 'num'
            WHEN p.prop->>'type' = 'boolean' THEN 'bool'
            WHEN p.prop->>'format' IN ('date-time', 'date') THEN 'ts'
            ELSE 'text' END,
       'ready', 100, d.current_version
  FROM entity_definitions d
  JOIN entity_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
  CROSS JOIN LATERAL jsonb_each(v.schema::jsonb->'properties') p(key, prop)
 WHERE d.tenant_id IN ('$A', '$B') AND (p.prop->>'x-nava-filterable')::boolean
ON CONFLICT (tenant_id, entity_definition_id, field_key) DO NOTHING;
SELECT f.tenant_id AS tenant, d.key, f.field_key, f.value_type, f.state
  FROM record_index_fields f JOIN entity_definitions d ON d.tenant_id = f.tenant_id AND d.id = f.entity_definition_id
 WHERE f.tenant_id IN ('$A', '$B') ORDER BY 1, 2, 3;
SQL
echo "seed: done. alice@tenant-a.test, admin@tenant-a.test and bob@tenant-b.test now resolve in GET /api/v1/me;"
echo "seed: admin@tenant-a.test is tenant A's admin; both tenants have incident, request and change."
echo "seed: the incident type of each tenant has the default ACL; request and change have none (fail closed) until an admin publishes one."
