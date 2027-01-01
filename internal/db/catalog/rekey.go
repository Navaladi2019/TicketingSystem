package catalog

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/db/grants"
)

// RekeyRole is the one-shot key rotation's role (ADR-023 D14). It reaches the
// wraps of every tenant, so ciRekey pins what else it reaches.
const RekeyRole = "nava_rekey"

// rekeySecretPrivileges are all the privileges RekeyRole may hold on
// tenant_secret, sorted: never the encrypted value. Editing it needs CTO
// sign-off (PLAN-001 D-P10).
func rekeySecretPrivileges() []string {
	return []string{"SELECT (id)", "SELECT (kind)", "SELECT (tenant_id)", "SELECT (version)"}
}

// ciRekey is ADR-023 D14's pin (CI-K3). It reads the real privileges and
// compares them with the list above, not with db/grants.yaml, so a grant that
// was widened together with the manifest fails too. No policy names RekeyRole
// but the allow-listed ones: PolicyProblems alone would pass one that tests
// app.tenant_id. A run that stops before tenant_secret exists passes.
func ciRekey(ctx context.Context, q Querier, _ *grants.Manifest, _ *GlobalTables) ([]string, error) {
	var out []string
	policies, err := strs(ctx, q, `
		SELECT schemaname || '.' || tablename || '.' || policyname FROM pg_catalog.pg_policies
		WHERE $1 = ANY (roles) ORDER BY 1`, RekeyRole)
	if err != nil {
		return nil, err
	}
	allow := AllowList()
	for _, key := range policies {
		if !slices.Contains(strings.Split(allow[key].Roles, ","), RekeyRole) {
			out = append(out, "CI-K3: policy "+key+" admits "+RekeyRole+" and is not one of its allow-listed policies")
		}
	}

	due, err := strs(ctx, q, "SELECT 'due' WHERE pg_catalog.to_regclass('public.tenant_secret') IS NOT NULL")
	if err != nil {
		return nil, err
	}
	if len(due) == 0 {
		return out, nil
	}
	held, err := strs(ctx, q, `
		SELECT p.priv || ' (' || a.attname || ')'
		FROM pg_catalog.pg_roles r, pg_catalog.pg_attribute a, unnest(ARRAY['SELECT', 'INSERT', 'UPDATE', 'REFERENCES']) p(priv)
		WHERE r.rolname = $1 AND a.attrelid = 'public.tenant_secret'::pg_catalog.regclass AND a.attnum > 0 AND NOT a.attisdropped
		  AND pg_catalog.has_column_privilege(r.oid, a.attrelid, a.attnum, p.priv)
		UNION ALL
		SELECT p.priv
		FROM pg_catalog.pg_roles r, unnest(ARRAY['SELECT', 'INSERT', 'UPDATE', 'DELETE', 'TRUNCATE', 'REFERENCES', 'TRIGGER']) p(priv)
		WHERE r.rolname = $1 AND pg_catalog.has_table_privilege(r.oid, 'public.tenant_secret'::pg_catalog.regclass, p.priv)`, RekeyRole)
	if err != nil {
		return nil, err
	}
	slices.Sort(held)
	if want := rekeySecretPrivileges(); !slices.Equal(held, want) {
		got := "nothing"
		if len(held) > 0 {
			got = strings.Join(held, ", ")
		}
		out = append(out, fmt.Sprintf("CI-K3: %s holds %s on public.tenant_secret, want exactly %s", RekeyRole, got, strings.Join(want, ", ")))
	}
	return out, nil
}
