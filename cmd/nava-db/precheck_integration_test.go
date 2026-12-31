//go:build integration

package main

import (
	"bytes"
	"context"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

// precheck runs both checks and reports what each finds before it fails
// (TICK-1667, ADR-023 CI-A4). The tables hold only the columns the checks
// read; internal/db/dbtest runs each check on the migrated schema.
func TestPrecheckReportsBothChecks(t *testing.T) {
	url := os.Getenv("NAVA_TEST_PG_URL")
	if url == "" {
		t.Fatal("NAVA_TEST_PG_URL is not set; run make test-integration")
	}
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	const name = "nava_precheck_test"
	ctx := context.Background()
	admin, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		_ = admin.Close(ctx)
	})
	for _, q := range []string{"DROP DATABASE IF EXISTS " + name + " WITH (FORCE)", "CREATE DATABASE " + name} {
		if _, err := admin.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	cfg = cfg.Copy()
	cfg.Database = name
	check := func(setup string) (string, error) {
		t.Helper()
		conn, err := pgx.ConnectConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = conn.Close(ctx) }()
		if _, err := conn.Exec(ctx, setup); err != nil {
			t.Fatal(err)
		}
		var out bytes.Buffer
		err = precheck(ctx, cfg, slog.New(slog.NewTextHandler(&out, nil)))
		return out.String(), err
	}

	if out, err := check("SELECT 1"); err != nil || !strings.Contains(out, "precheck ok") {
		t.Errorf("fresh install: %v\n%s", err, out)
	}
	const (
		tenant1 = "0a000000-0000-4000-8000-000000000001"
		tenant2 = "0a000000-0000-4000-8000-000000000002"
	)
	out, err := check(`
CREATE TABLE entity_definitions (tenant_id uuid, id uuid, key text, number_prefix text);
CREATE TABLE entity_definition_versions (tenant_id uuid, definition_id uuid, version int, schema json, fixed_columns jsonb, states jsonb);
CREATE TABLE tenant_adapter (tenant_id uuid, adapter_key text, adapter_version int);
INSERT INTO entity_definitions VALUES ('` + tenant1 + `', '` + tenant1 + `', 'ticket', 'TCK');
INSERT INTO entity_definition_versions VALUES ('` + tenant1 + `', '` + tenant1 + `', 1, '{"x-nava-searchable":true}', '{}', '{}');
INSERT INTO tenant_adapter VALUES ('` + tenant1 + `', 'webhook.generic', 1), ('` + tenant2 + `', 'webhook.generic', 8);`)
	if err == nil || !strings.Contains(err.Error(), "metadata.Compile") || !strings.Contains(err.Error(), "1 stored connector version(s)") {
		t.Errorf("err = %v, want both checks", err)
	}
	if !strings.Contains(out, "definition_id="+tenant1) || !strings.Contains(out, "tenant_id="+tenant2+" adapter_key=webhook.generic adapter_version=8") {
		t.Errorf("log lacks a finding:\n%s", out)
	}
	if out, err := check("TRUNCATE entity_definition_versions; UPDATE tenant_adapter SET adapter_version = 1"); err != nil || !strings.Contains(out, "precheck ok") {
		t.Errorf("after the fix: %v\n%s", err, out)
	}
}
