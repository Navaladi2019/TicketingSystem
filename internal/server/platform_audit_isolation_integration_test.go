//go:build integration

// PA-6 (TICK-1267, ADR-004-A3 A3-6, A3-8): platform audit entries never
// reach a tenant. With entries seeded in platform_audit_log, a tenant
// auditor's read and export return none of them, and the tenant's chain
// export, and its offline verification, are byte-identical with and without
// them.

package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/export"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/read"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/seal"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/verify"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// pa6Export streams tenant's export through the real exporter and the real
// nava_audit_reader pool with a fixed session, so it writes no audit/export
// entry of its own and two runs over the same chain give the same bytes.
func (x *exportEnv) pa6Export(t *testing.T, tenant uuid.UUID, exportID uuid.UUID, at time.Time) []byte {
	t.Helper()
	ctx := t.Context()
	s := export.Session{TenantID: tenant, ExportID: exportID, ExportedAt: at}
	var hash []byte
	if err := x.super.QueryRow(ctx, "SELECT seq, entry_hash FROM audit_chain_head WHERE tenant_id = $1", tenant).Scan(&s.HeadSeq, &hash); err != nil {
		t.Fatal(err)
	}
	copy(s.HeadHash[:], hash)
	ex := &export.Exporter{Source: &read.Reader{Pool: etAuditReader(t, x.pool), Masker: read.DefinitionMasker{}}}
	var buf bytes.Buffer
	if err := ex.Write(ctx, &buf, nil, s); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// pa6SeedPlatform commits one registry entry and one tenant entry per
// tenant, each naming the tenant in its key or detail, through the real
// writer. It runs as the superuser, which reads past the sink's RLS as
// nava_onboard does; the commit check is not involved (no registry row).
func (x *exportEnv) pa6SeedPlatform(t *testing.T, marker string) {
	t.Helper()
	ctx := context.Background()
	op, err := platform.OperatorActor(identity.Operator{PrincipalID: marker + "-sub"})
	if err != nil {
		t.Fatal(err)
	}
	tx, err := x.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	entries := []platform.PlatformEntry{{
		Actor: op, Action: platform.ActionCreate, SubjectType: subjects.PlatformEmbeddingClientRegistry,
		SubjectKey: marker + "-client", Source: platform.SourceSystem, RequestID: marker + "-req",
		Detail: platform.Change{After: platform.RegistryDetail{ClientID: marker + "-client", DisplayName: marker + " host", Kind: "browser", State: "active"}},
	}}
	for _, tn := range []etTenant{x.a, x.b} {
		entries = append(entries, platform.PlatformEntry{
			Actor: platform.Onboarding(), Action: platform.ActionStateChange, SubjectType: subjects.PlatformTenant,
			SubjectKey: tn.id.String(), Source: platform.SourceOnboarding, RequestID: marker + "-req",
			Detail: platform.Change{
				Before: platform.TenantDetail{State: "provisioning"},
				After:  platform.TenantDetail{State: "active", OrgID: marker + "-org", AdminGroupID: &tn.adminGroup},
			},
		})
	}
	for _, e := range entries {
		if _, err := platform.AppendPlatform(ctx, tx, e); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// pa6Markers are strings only a platform entry carries.
func pa6Markers(marker string) []string {
	return []string{marker, "operator:" + marker, "embedding_client_registry", `"state_change"`}
}

func TestTick1267PA6PlatformEntriesNeverReachTenants(t *testing.T) {
	x := newExportEnv(t)
	x.seedActivity(t)
	marker := "pa6-" + uuid.NewString()[:8]
	exportID, at := uuid.New(), time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)

	without := map[uuid.UUID][]byte{}
	lists := map[string]string{}
	for _, tn := range []etTenant{x.a, x.b} {
		without[tn.id] = x.pa6Export(t, tn.id, exportID, at)
	}
	for _, tok := range []string{"admin-a", "admin-b"} {
		rec, _ := x.auditGet(t, tok, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s list = %d: %s", tok, rec.Code, rec.Body)
		}
		lists[tok] = rec.Body.String()
	}

	x.pa6SeedPlatform(t, marker)
	// The sealer chains audit_log only: nothing new to seal.
	for _, tn := range []etTenant{x.a, x.b} {
		n, err := sealTenant(x, tn.id)
		if err != nil || n != 0 {
			t.Fatalf("seal after platform entries: %d sealed, %v; want 0", n, err)
		}
	}

	for _, tn := range []etTenant{x.a, x.b} {
		with := x.pa6Export(t, tn.id, exportID, at)
		if !bytes.Equal(with, without[tn.id]) {
			t.Errorf("tenant %s: export differs with platform entries seeded\nwithout:\n%s\nwith:\n%s", tn.id, without[tn.id], with)
		}
		repWithout, repWith := report(t, without[tn.id]), report(t, with)
		if repWith.Outcome != verify.OutcomePass {
			t.Errorf("tenant %s: outcome %s, failure %+v", tn.id, repWith.Outcome, repWith.Failure)
		}
		a, err := json.Marshal(repWithout)
		if err != nil {
			t.Fatal(err)
		}
		b, err := json.Marshal(repWith)
		if err != nil {
			t.Fatal(err)
		}
		if !bytes.Equal(a, b) {
			t.Errorf("tenant %s: verification differs\nwithout: %s\nwith:    %s", tn.id, a, b)
		}
	}

	// The auditor's read: the same page, and none of the platform entries,
	// under every filter that could name them.
	for _, tok := range []string{"admin-a", "admin-b"} {
		rec, _ := x.auditGet(t, tok, "")
		if rec.Code != http.StatusOK || rec.Body.String() != lists[tok] {
			t.Errorf("%s list changed with platform entries seeded: %d\nbefore: %s\nafter:  %s", tok, rec.Code, lists[tok], rec.Body)
		}
		for _, q := range []string{"?subject_type=embedding_client_registry", "?subject_type=tenant"} {
			// A filter value the tenant vocabulary does not know is a 400;
			// either way no platform entry comes back.
			rec, page := x.auditGet(t, tok, q)
			if rec.Code != http.StatusOK {
				if rec.Code != http.StatusBadRequest {
					t.Errorf("%s list %s = %d: %s", tok, q, rec.Code, rec.Body)
				}
				continue
			}
			if len(page.Items) != 0 {
				t.Errorf("%s list %s = %d items, want 0: %s", tok, q, len(page.Items), rec.Body)
			}
			for _, m := range pa6Markers(marker) {
				if strings.Contains(rec.Body.String(), m) {
					t.Errorf("%s list %s holds %q: %s", tok, q, m, rec.Body)
				}
			}
		}
		// The auditor's export through the route (it writes its own entry,
		// so it is compared by content, not bytes).
		rec = x.export(t, tok, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s export = %d: %s", tok, rec.Code, rec.Body)
		}
		for _, m := range pa6Markers(marker) {
			if strings.Contains(rec.Body.String(), m) {
				t.Errorf("%s export holds %q", tok, m)
			}
		}
		if rep := report(t, rec.Body.Bytes()); rep.Outcome != verify.OutcomePass {
			t.Errorf("%s export: outcome %s, failure %+v", tok, rep.Outcome, rep.Failure)
		}
	}
}

// sealTenant runs the real sealer for one tenant and returns how many entries
// it sealed.
func sealTenant(x *exportEnv, tenant uuid.UUID) (int, error) {
	return seal.Seal(workerguard.ContextWithTenant(context.Background(), tenant), x.worker)
}
