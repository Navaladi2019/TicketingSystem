//go:build integration

// Resolve and the host app rule against a real, migrated PostgreSQL under
// row-level security. This package drops and recreates the manifest's roles and
// databases on the cluster of NAVA_TEST_PG_URL, once for all its tests; each
// test has a tenant of its own.

package settings_test

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/db/roles"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

type store struct {
	super *pgx.Conn
	// app writes, as nava-core does; worker resolves, as nava-worker does.
	app, worker *pgxpool.Pool
}

func newStore(t *testing.T) store {
	t.Helper()
	ctx := context.Background()
	url := os.Getenv("NAVA_TEST_PG_URL")
	if url == "" {
		t.Fatal("NAVA_TEST_PG_URL is not set; run make test-integration")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	password := func(role string) (string, bool) { return "test-pw-" + role, true }
	cfg, err := pgx.ParseConfig(url)
	must(err)
	m, am, err := audited.Load(db.Grants(), db.AuditedTables())
	must(err)
	admin, err := pgx.ConnectConfig(ctx, cfg)
	must(err)
	for _, d := range m.DatabaseNames() {
		_, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{d}.Sanitize()+" WITH (FORCE)")
		must(err)
	}
	for _, r := range m.RoleNames() {
		_, err := admin.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{r}.Sanitize())
		must(err)
	}
	must(admin.Close(ctx))
	log := slog.New(slog.DiscardHandler)
	_, err = roles.Run(ctx, cfg, m, password, log)
	must(err)
	g, err := catalog.ParseGlobalTables(db.GlobalTables())
	must(err)
	owner := cfg.Copy()
	owner.User, owner.Database = m.Owner(), m.PlatformDatabase
	owner.Password, _ = password(m.Owner())
	_, err = migrate.Run(ctx, owner, db.Migrations(), m, am, g, log, migrate.Options{LockRetrySeconds: 1})
	must(err)

	platform := cfg.Copy()
	platform.Database = m.PlatformDatabase
	var s store
	s.super, err = pgx.ConnectConfig(ctx, platform)
	must(err)
	t.Cleanup(func() { _ = s.super.Close(ctx) })
	for role, p := range map[string]**pgxpool.Pool{"nava_app": &s.app, "nava_worker": &s.worker} {
		pc, err := pgxpool.ParseConfig(url)
		must(err)
		pc.ConnConfig.User, pc.ConnConfig.Database = role, m.PlatformDatabase
		pc.ConnConfig.Password, _ = password(role)
		pc.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec // as behind PgBouncer
		*p, err = pgxpool.NewWithConfig(ctx, pc)
		must(err)
		t.Cleanup((*p).Close)
	}
	return s
}

// tenant creates a tenant with one principal, whose id is the tenant's too.
func (s store) tenant(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := platformtest.ExecTenant(t.Context(), s.super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.super.Exec(t.Context(), `INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at)
		VALUES ($1, $1, 'admin', 'admin@example.test', true, '[]', now())`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func parse(t *testing.T, yaml string) *settings.Installation {
	t.Helper()
	in, err := settings.ParseInstallation([]byte(yaml))
	if err != nil {
		t.Fatal(err)
	}
	return in
}

func anyVersion(int64) bool { return true }

// set stores the tenant's settings and, when id is nil, a new model; otherwise
// it replaces that model.
func (s store) set(t *testing.T, in *settings.Installation, tenant uuid.UUID, id *uuid.UUID, ten settings.Tenant, m settings.ModelInput) settings.Model {
	t.Helper()
	var out settings.Model
	if err := in.Check(m); err != nil {
		t.Fatal(err)
	}
	if err := tenancy.InTenantTx(t.Context(), s.app, tenant, func(tx pgx.Tx) (err error) {
		if _, err = in.PutTenant(t.Context(), tx, anyVersion, ten, tenant); err != nil {
			return err
		}
		if id == nil {
			out, err = in.CreateModel(t.Context(), tx, m, tenant)
		} else {
			out, err = in.ReplaceModel(t.Context(), tx, *id, anyVersion, m, tenant)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

func (s store) resolve(t *testing.T, in *settings.Installation, tenant uuid.UUID, role string) (ref model.ModelRef, v settings.Version, err error) {
	t.Helper()
	err = tenancy.InTenantTx(t.Context(), s.worker, tenant, func(tx pgx.Tx) error {
		ref, v, err = in.Resolve(t.Context(), tx, role)
		return err
	})
	return ref, v, err
}

func TestResolve(t *testing.T) {
	s := newStore(t)
	in := parse(t, valid)
	on := settings.Tenant{OptIn: true}
	own := settings.ModelInput{Role: settings.RoleTriage, BaseURL: "https://203.0.113.10/v1", Model: "gpt-x"}
	with := func(region string, input, output *int64) settings.ModelInput {
		m := own
		m.Region, m.PriceInput, m.PriceOutput = region, input, output
		return m
	}
	installed := func(name string) settings.ModelInput {
		return settings.ModelInput{Role: settings.RoleTriage, InstallationModel: name}
	}
	tenant := s.tenant(t)

	refused := func(name string, in *settings.Installation, role string, want error) {
		t.Helper()
		if ref, v, err := s.resolve(t, in, tenant, role); !errors.Is(err, want) || ref != (model.ModelRef{}) || v != (settings.Version{}) {
			t.Errorf("%s: Resolve = %+v, %+v, %v; want only %v", name, ref, v, err, want)
		}
	}
	refused("nothing set", in, settings.RoleTriage, settings.ErrNotOptedIn)
	refused("unknown job", in, "other", settings.ErrUnknownRole)

	m := s.set(t, in, tenant, nil, settings.Tenant{}, own)
	refused("switched off", in, settings.RoleTriage, settings.ErrNotOptedIn)

	version := int64(1)
	change := func(ten settings.Tenant, input settings.ModelInput) {
		t.Helper()
		s.set(t, in, tenant, &m.ID, ten, input)
		version++
	}
	resolved := func(name string, want model.ModelRef) {
		t.Helper()
		ref, v, err := s.resolve(t, in, tenant, settings.RoleTriage)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if v != (settings.Version{ID: m.ID, Number: version}) {
			t.Errorf("%s: version = %+v, want %d", name, v, version)
		}
		if (ref.Price == nil) != (want.Price == nil) || ref.Price != nil && *ref.Price != *want.Price {
			t.Errorf("%s: price = %+v, want %+v", name, ref.Price, want.Price)
		}
		ref.Price, want.Price = nil, nil
		if ref != want {
			t.Errorf("%s: ref = %+v, want %+v", name, ref, want)
		}
	}
	tenantRef := func(p *model.Price) model.ModelRef {
		return model.ModelRef{Origin: model.OriginTenant, BaseURL: own.BaseURL, Name: own.Model, Price: p}
	}
	change(on, own)
	resolved("own, unknown price", tenantRef(nil))
	change(on, with("", new(int64(0)), new(int64(0))))
	resolved("own, free", tenantRef(&model.Price{}))
	change(on, with("us-east", new(int64(5)), new(int64(6))))
	resolved("own, priced", tenantRef(&model.Price{Input: 5, Output: 6}))

	eu := settings.Tenant{OptIn: true, Residency: "eu-central"}
	change(eu, with("us-east", nil, nil))
	refused("other region", in, settings.RoleTriage, settings.ErrResidency)
	change(eu, own)
	refused("no region", in, settings.RoleTriage, settings.ErrResidency)
	change(eu, with("eu-central", nil, nil))
	resolved("same region", tenantRef(nil))
	change(eu, installed("plain"))
	refused("installation model with no region", in, settings.RoleTriage, settings.ErrResidency)
	change(on, installed("plain"))
	resolved("installation model, unknown price", model.ModelRef{Origin: model.OriginInstallation, BaseURL: "https://models.example.com/v1", Name: "other"})
	change(eu, installed("standard"))
	resolved("installation model, priced", model.ModelRef{Origin: model.OriginInstallation, BaseURL: "http://vllm.internal:8000/v1", Name: "qwen3-32b", Price: &model.Price{Input: 400_000}})

	refused("installation model gone", parse(t, "regions: [eu-central]"), settings.RoleTriage, settings.ErrInstallationModel)
	refused("installation model moved", parse(t, "regions: [us-east]\ninstallation_models: [{name: standard, region: us-east, address: 'https://m.example.com', model: x}]"),
		settings.RoleTriage, settings.ErrInstallationModel)

	other := s.tenant(t)
	s.set(t, in, other, nil, on, own)
	if _, v, err := s.resolve(t, in, other, settings.RoleTriage); err != nil || v.ID == m.ID {
		t.Errorf("another tenant resolves to %+v, %v", v, err)
	}
	tenant = s.tenant(t)
	if err := tenancy.InTenantTx(t.Context(), s.app, tenant, func(tx pgx.Tx) error {
		_, err := in.PutTenant(t.Context(), tx, anyVersion, on, tenant)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	refused("on without a model", in, settings.RoleTriage, settings.ErrNoModel)
}

// The context names a host app without its kind, so the rule is the same for a
// browser app and for an integration, of which none can be active today
// (ADR-007-A3).
func TestHostAppIsRefused(t *testing.T) {
	s := newStore(t)
	in := parse(t, valid)
	tenant := s.tenant(t)
	own := settings.ModelInput{Role: settings.RoleTriage, BaseURL: "https://203.0.113.10/v1", Model: "gpt-x"}
	moved := own
	moved.BaseURL = "https://203.0.113.11/v1"
	m := s.set(t, in, tenant, nil, settings.Tenant{Residency: "eu-central"}, own)
	ctx := embedding.WithClient(t.Context(), embedding.Client{ClientID: "host"})
	for name, fn := range map[string]func(tx pgx.Tx) error{
		"create": func(tx pgx.Tx) error { _, err := in.CreateModel(ctx, tx, own, tenant); return err },
		"move": func(tx pgx.Tx) error {
			_, err := in.ReplaceModel(ctx, tx, m.ID, anyVersion, moved, tenant)
			return err
		},
		"switch on": func(tx pgx.Tx) error {
			_, err := in.PutTenant(ctx, tx, anyVersion, settings.Tenant{OptIn: true, Residency: "eu-central"}, tenant)
			return err
		},
		"change the retention": func(tx pgx.Tx) error {
			_, err := in.PutTenant(ctx, tx, anyVersion, settings.Tenant{Residency: "eu-central", TextRetentionDays: 1}, tenant)
			return err
		},
		"lift the residency": func(tx pgx.Tx) error {
			_, err := in.PutTenant(ctx, tx, anyVersion, settings.Tenant{}, tenant)
			return err
		},
	} {
		if err := tenancy.InTenantTx(ctx, s.app, tenant, fn); !errors.Is(err, settings.ErrHostApp) {
			t.Errorf("%s through a host app = %v, want ErrHostApp", name, err)
		}
	}
	var n int
	if err := s.super.QueryRow(t.Context(), "SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND domain = 'config'", tenant).Scan(&n); err != nil || n != 2 {
		t.Errorf("%d audit entries, %v; want the 2 of the setup", n, err)
	}
}
