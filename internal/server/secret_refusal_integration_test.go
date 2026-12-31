//go:build integration

// TICK-1645: a value that looks like a secret is refused by the audit entry of
// every configuration write. The routes here have no answer of their own for
// it, so responseError gives them one.

package server_test

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// covers: publishWorkflowDefinitionVersion 422
// covers: putEntityTypeAccess 422
// covers: createAccessChangeRequest 422
// covers: createNumberFormat 422
// covers: publishNumberFormatVersion 422
// covers: putTenantDisplayName 422
// covers: putEmbeddingClient 422
func TestConfigurationWritesRefuseASecretShapedValue(t *testing.T) {
	const (
		url   = "https://u:canary-9b1e@example.com"
		token = "ghp_canary9b1ecanary9b1ecanary9b1ecanary9b1e" // names may hold it
		host  = "xoxb-1234567890canary9b1e.example.test"       // so may a host
	)
	open, now := true, time.Now()
	e := apiEnv{&tpEnv{etEnv: newPatchEnvWith(t, server.WithNumberFormatGate(nfGate(&open, &now)))}}
	e.bob = e.addAdmin(t, e.a, "bob")
	if _, err := platformtest.Exec(t.Context(), e.super, subjects.PlatformEmbeddingClientRegistry, "secret-host", platformtest.Create,
		`INSERT INTO embedding_client_registry (client_id, display_name, kind, created_by)
		VALUES ('secret-host', 'secret-host', 'browser', 'operator-sub')`); err != nil {
		t.Fatal(err)
	}
	format := func(key, value string) string {
		return `{"key":"` + key + `","document":{"template":"{prefix}-{field:priority}-{seq:4}","overflow":"grow","fields":{"priority":{"` + value + `":"A"}}}}`
	}
	seeded := e.do(t, http.MethodPost, nfPath, "admin-a", "seed-format", format("seeded", "high"))
	if seeded.Code != http.StatusCreated {
		t.Fatalf("seed format = %d: %s", seeded.Code, seeded.Body)
	}
	policy := strings.Replace(readWrite(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.bob), "test_allow_users", token, 1)

	for _, tc := range []struct {
		name, pointer string
		send          func(t *testing.T, key string) *httptest.ResponseRecorder
	}{
		{"workflow", "/steps/1/set/short_description", func(t *testing.T, key string) *httptest.ResponseRecorder {
			body := strings.Replace(wfBody("job", "short_description"), `"x"`, `"`+url+`"`, 1)
			return e.do(t, http.MethodPost, "/api/v1/workflow-definitions/secret_flow/versions", "admin-a", key, body)
		}},
		{"access rules", "/rules/policies/0/name", func(t *testing.T, key string) *httptest.ResponseRecorder {
			return e.access(t, http.MethodPut, crPutPath, "admin-a", key, `W/"1"`, "{"+strings.Replace(policy, `"document"`, `"rules"`, 1)+"}")
		}},
		{"access change request", "/document/policies/0/name", func(t *testing.T, key string) *httptest.ResponseRecorder {
			e.setTwoPerson(t, e.a.id, true)
			defer e.setTwoPerson(t, e.a.id, false)
			return e.do(t, http.MethodPost, crFilePath, "admin-a", key, "{"+policy+`, "base_acl_version": 1}`)
		}},
		{"number format", "/document/fields/priority", func(t *testing.T, key string) *httptest.ResponseRecorder {
			return e.do(t, http.MethodPost, nfPath, "admin-a", key, format("secret", url))
		}},
		{"number format version", "/document/fields/priority", func(t *testing.T, key string) *httptest.ResponseRecorder {
			return e.doIf(t, http.MethodPut, nfPath+"/"+nfID(t, seeded.Body.Bytes()), "admin-a", key, `W/"1"`, format("seeded", url))
		}},
		{"display name", "/display_name", func(t *testing.T, key string) *httptest.ResponseRecorder {
			return e.putDN(t, "admin-a", key, `{"display_name":"`+token+`"}`)
		}},
		{"embedding client", "/allowed_origins/0", func(t *testing.T, key string) *httptest.ResponseRecorder {
			return e.doIf(t, http.MethodPut, "/api/v1/embedding-clients/secret-host", "admin-a", key, "", `{"state":"enabled","allowed_origins":["https://`+host+`"]}`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before, key := withoutIdempotencyKeys(e.rowCounts(t)), uuid.NewString()
			name := e.do(t, http.MethodGet, dnPath, "admin-a", "", "").Body.String()
			rec := tc.send(t, key)
			t.Logf("%d %s", rec.Code, rec.Body)
			p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ConfigSecretInContent)
			if len(p.Errors) != 1 || p.Errors[0].Rule != "secret" || p.Errors[0].Pointer != tc.pointer {
				t.Errorf("errors = %+v, want one secret at %s", p.Errors, tc.pointer)
			}
			if strings.Contains(rec.Body.String(), "canary") {
				t.Errorf("the answer holds the value: %s", rec.Body)
			}
			if after := withoutIdempotencyKeys(e.rowCounts(t)); !slices.Equal(before, after) {
				t.Errorf("the refusal changed rows:\nbefore %v\nafter  %v", before, after)
			}
			// The display name is changed in place, which no row count shows.
			if now := e.do(t, http.MethodGet, dnPath, "admin-a", "", "").Body.String(); now != name {
				t.Errorf("the refusal changed the display name: %s, was %s", now, name)
			}

			// The key's row is all that a refusal leaves. It holds the answer.
			var stored []byte
			if err := e.super.QueryRow(t.Context(), "SELECT response_body FROM idempotency_keys WHERE key = $1", key).Scan(&stored); err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(stored), tc.pointer) || strings.Contains(string(stored), "canary") {
				t.Errorf("the stored answer lacks the place or holds the value: %s", stored)
			}
			again := wantProblem(t, tc.send(t, key), http.StatusUnprocessableEntity, problem.ConfigSecretInContent)
			if !slices.Equal(again.Errors, p.Errors) {
				t.Errorf("the same request again = %+v, want %+v", again.Errors, p.Errors)
			}
		})
	}
}
