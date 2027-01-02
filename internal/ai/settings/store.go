package settings

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/appinstall"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/jsondiff"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The functions below read and write ai_model_config and tenant_ai_settings.
// Each takes the caller's tenancy.InTenantTx and names that transaction's
// tenant in every statement, besides row-level security.

var (
	// ErrNotFound means the tenant has no such model.
	ErrNotFound = errors.New("ai settings: no such model")
	// ErrRoleTaken means another model of the tenant does the job.
	ErrRoleTaken = errors.New("ai settings: the job already has a model")
	// ErrHostApp means the request came through a host app, which may not decide
	// where a tenant's data goes. A script on a host app's page can copy the
	// signed-in admin's token (ADR-012-E7).
	ErrHostApp = errors.New("ai settings: a host app may not change this")
	// ErrAgentInstalled means the tenant has an AI agent, and one administrator
	// alone may not change where ticket text goes (ADR-007-E4, E4-6).
	ErrAgentInstalled = errors.New("ai settings: an AI agent is installed")
)

// adapterOpenAI is the connector of every model; there is no other yet.
const adapterOpenAI = "ai.openai_compatible"

// ConflictError means the row is at version Current, which the caller did not
// name. Nothing was written.
type ConflictError struct{ Current int64 }

func (e *ConflictError) Error() string {
	return fmt.Sprintf("ai settings: the current version is %d", e.Current)
}

// Problem is what is wrong with an input.
type Problem int

// The problems.
const (
	ProblemInvalid Problem = iota + 1
	ProblemUnknownRole
	ProblemUnknownRegion
	ProblemRegionNotAllowed
	ProblemUnknownInstallationModel
	ProblemPriceNotAllowed
)

// InputError refuses an input. Pointer is the JSON pointer of the field.
type InputError struct {
	Problem Problem
	Pointer string
	Rule    string
}

func (e *InputError) Error() string {
	return fmt.Sprintf("ai settings: %s: %s", e.Pointer, e.Rule)
}

// ModelInput is a tenant admin's model. An empty string is a field left out.
type ModelInput struct {
	Role string
	// Exactly one of BaseURL, with Model, and InstallationModel.
	BaseURL           string
	Model             string
	InstallationModel string
	Region            string
	PriceInput        *int64
	PriceOutput       *int64
}

// Check refuses an input that this installation does not allow, with an
// *InputError. It does not look BaseURL's host up. The caller checks that with
// telemetry.CheckPublicURL, outside a transaction.
func (in *Installation) Check(m ModelInput) error {
	bad := func(p Problem, pointer, rule string) error { return &InputError{p, pointer, rule} }
	if !slices.Contains(Roles(), m.Role) {
		return bad(ProblemUnknownRole, "/role", "enum")
	}
	hasPrice := m.PriceInput != nil || m.PriceOutput != nil
	switch {
	case m.BaseURL != "" && m.InstallationModel != "":
		return bad(ProblemInvalid, "/installation_model", "exclusive")
	case m.InstallationModel != "":
		switch {
		case m.Model != "":
			return bad(ProblemInvalid, "/model", "exclusive")
		case m.Region != "":
			return bad(ProblemRegionNotAllowed, "/region", "not_allowed")
		case hasPrice:
			return bad(ProblemPriceNotAllowed, pricePointer(m), "not_allowed")
		}
		if _, ok := in.find(m.InstallationModel); !ok {
			return bad(ProblemUnknownInstallationModel, "/installation_model", "enum")
		}
		return nil
	case m.BaseURL == "":
		return bad(ProblemInvalid, "/base_url", "required")
	case m.Model == "":
		return bad(ProblemInvalid, "/model", "required")
	case utf8.RuneCountInString(m.Model) > maxModelName:
		return bad(ProblemInvalid, "/model", "maxLength")
	case strings.ContainsFunc(m.Model, unicode.IsControl):
		return bad(ProblemInvalid, "/model", "format")
	}
	if _, ok := parseBaseURL(m.BaseURL); !ok {
		return bad(ProblemInvalid, "/base_url", "format")
	}
	if m.Region != "" && !slices.Contains(in.regions, m.Region) {
		return bad(ProblemUnknownRegion, "/region", "enum")
	}
	if !hasPrice {
		return nil
	}
	if in.currency == "" {
		return bad(ProblemPriceNotAllowed, pricePointer(m), "not_allowed")
	}
	for _, p := range []struct {
		pointer string
		value   *int64
	}{{"/price_input_micros", m.PriceInput}, {"/price_output_micros", m.PriceOutput}} {
		switch {
		case p.value == nil:
			return bad(ProblemInvalid, p.pointer, "required")
		case *p.value < 0:
			return bad(ProblemInvalid, p.pointer, "minimum")
		case *p.value > model.MaxPrice:
			return bad(ProblemInvalid, p.pointer, "maximum")
		}
	}
	return nil
}

func pricePointer(m ModelInput) string {
	if m.PriceInput != nil {
		return "/price_input_micros"
	}
	return "/price_output_micros"
}

// URL is the parsed address of a checked input, or nil for an installation
// model.
func (m ModelInput) URL() *url.URL {
	if m.BaseURL == "" {
		return nil
	}
	u, _ := parseBaseURL(m.BaseURL)
	return u
}

// Person is who made a version. DisplayName is nil when the tenant's directory
// has none.
type Person struct {
	ID          uuid.UUID
	DisplayName *string
}

// Model is one version of a tenant's model.
type Model struct {
	ID                uuid.UUID
	Version           int64
	Role              string
	Adapter           string
	BaseURL           *string
	Model             *string
	InstallationModel *string
	Region            *string
	PriceInput        *int64
	PriceOutput       *int64
	Active            bool
	CreatedBy         Person
	CreatedAt         time.Time
}

const selectModel = `
SELECT m.id, m.version, m.role, m.adapter, m.base_url, m.model, m.installation_model, m.region,
       m.price_input_micros, m.price_output_micros, m.state = 'active', m.created_by, p.display_name, m.created_at
FROM ai_model_config m
LEFT JOIN principals p ON p.tenant_id = m.tenant_id AND p.id = m.created_by
WHERE m.tenant_id = $1`

func scanModel(row pgx.CollectableRow) (Model, error) {
	var m Model
	err := row.Scan(&m.ID, &m.Version, &m.Role, &m.Adapter, &m.BaseURL, &m.Model, &m.InstallationModel, &m.Region,
		&m.PriceInput, &m.PriceOutput, &m.Active, &m.CreatedBy.ID, &m.CreatedBy.DisplayName, &m.CreatedAt)
	return m, err
}

func queryModels(ctx context.Context, tx pgx.Tx, where string, args ...any) ([]Model, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, selectModel+where, append([]any{tenant}, args...)...)
	if err != nil {
		return nil, fmt.Errorf("ai settings: read ai_model_config: %w", err)
	}
	out, err := pgx.CollectRows(rows, scanModel)
	if err != nil {
		return nil, fmt.Errorf("ai settings: read ai_model_config: %w", err)
	}
	return out, nil
}

// ListModels returns the version in use of each of the tenant's models, by job.
func ListModels(ctx context.Context, tx pgx.Tx) ([]Model, error) {
	return queryModels(ctx, tx, " AND m.state = 'active' ORDER BY m.role")
}

// MaxVersions is the most versions ModelVersions returns.
const MaxVersions = 100

// ModelVersions returns the versions of a model, the newest first, or
// ErrNotFound.
func ModelVersions(ctx context.Context, tx pgx.Tx, id uuid.UUID) ([]Model, error) {
	out, err := queryModels(ctx, tx, " AND m.id = $2 ORDER BY m.version DESC LIMIT $3", id, MaxVersions)
	if err == nil && len(out) == 0 {
		err = ErrNotFound
	}
	return out, err
}

func latest(ctx context.Context, tx pgx.Tx, id uuid.UUID) (Model, error) {
	out, err := queryModels(ctx, tx, " AND m.id = $2 ORDER BY m.version DESC LIMIT 1", id)
	if err != nil {
		return Model{}, err
	}
	if len(out) == 0 {
		return Model{}, ErrNotFound
	}
	return out[0], nil
}

// RefuseHostApp returns ErrHostApp when the request came through a host app of
// any kind.
func RefuseHostApp(ctx context.Context) error {
	if _, embedded := embedding.FromContext(ctx); embedded {
		return ErrHostApp
	}
	return nil
}

// CheckCreate returns why CreateModel would refuse any model now: ErrHostApp or
// ErrAgentInstalled.
func CheckCreate(ctx context.Context, tx pgx.Tx) error {
	if err := RefuseHostApp(ctx); err != nil {
		return err
	}
	return refuseWithAgent(ctx, tx)
}

func refuseWithAgent(ctx context.Context, tx pgx.Tx) error {
	locked, err := appinstall.AgentLocksModel(ctx, tx)
	if err == nil && locked {
		err = ErrAgentInstalled
	}
	return err
}

// CreateModel stores version 1 of a checked input with its audit entry. It
// returns what CheckCreate returns, or ErrRoleTaken; the transaction is then of
// no more use.
func (in *Installation) CreateModel(ctx context.Context, tx pgx.Tx, m ModelInput, by uuid.UUID) (Model, error) {
	if err := appinstall.Lock(ctx, tx); err != nil {
		return Model{}, err
	}
	if err := CheckCreate(ctx, tx); err != nil {
		return Model{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return Model{}, fmt.Errorf("ai settings: new id: %w", err)
	}
	return in.insert(ctx, tx, id, nil, m, by)
}

// CheckChange returns why ReplaceModel would refuse the change now: ErrNotFound,
// ErrHostApp, a *ConflictError or ErrAgentInstalled. match reports whether the
// caller's If-Match names a version.
func (in *Installation) CheckChange(ctx context.Context, tx pgx.Tx, id uuid.UUID, match func(int64) bool, m ModelInput) error {
	_, err := in.checkChange(ctx, tx, id, match, m)
	return err
}

func (in *Installation) checkChange(ctx context.Context, tx pgx.Tx, id uuid.UUID, match func(int64) bool, m ModelInput) (Model, error) {
	before, err := latest(ctx, tx, id)
	if err != nil {
		return Model{}, err
	}
	// Compared is what would be stored: an installation model's region can have
	// changed although the input is the same.
	moved := m.Role != before.Role || before.Adapter != adapterOpenAI || m.BaseURL != value(before.BaseURL) ||
		m.InstallationModel != value(before.InstallationModel) || in.regionOf(m) != value(before.Region)
	// The price decides whether max_cost can stop a run.
	if moved || !samePrice(m.PriceInput, before.PriceInput) || !samePrice(m.PriceOutput, before.PriceOutput) {
		if err := RefuseHostApp(ctx); err != nil {
			return Model{}, err
		}
	}
	if !match(before.Version) {
		return Model{}, &ConflictError{Current: before.Version}
	}
	// With an agent installed, only the price may change.
	if moved || m.Model != value(before.Model) {
		if err := refuseWithAgent(ctx, tx); err != nil {
			return Model{}, err
		}
	}
	return before, nil
}

// regionOf is the region stored for a checked input: an installation model has
// the configured one.
func (in *Installation) regionOf(m ModelInput) string {
	if im, ok := in.find(m.InstallationModel); ok {
		return im.Region
	}
	return m.Region
}

// samePrice keeps an unknown price apart from 0.
func samePrice(a, b *int64) bool {
	return (a == nil) == (b == nil) && (a == nil || *a == *b)
}

// ReplaceModel stores a checked input as the model's next version, which keeps
// nothing of the version before. It returns what CheckChange returns, or
// ErrRoleTaken.
func (in *Installation) ReplaceModel(ctx context.Context, tx pgx.Tx, id uuid.UUID, match func(int64) bool, m ModelInput, by uuid.UUID) (Model, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return Model{}, err
	}
	if err := appinstall.Lock(ctx, tx); err != nil {
		return Model{}, err
	}
	// Version 1 always exists, so its row is the model's lock: whoever waited
	// for it then reads the newest version.
	if _, err := tx.Exec(ctx, `SELECT FROM ai_model_config WHERE tenant_id = $1 AND id = $2 AND version = 1 FOR UPDATE`, tenant, id); err != nil {
		return Model{}, fmt.Errorf("ai settings: lock ai_model_config: %w", err)
	}
	before, err := in.checkChange(ctx, tx, id, match, m)
	if err != nil {
		return Model{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE ai_model_config SET state = 'superseded' WHERE tenant_id = $1 AND id = $2 AND state = 'active'`, tenant, id); err != nil {
		return Model{}, fmt.Errorf("ai settings: supersede ai_model_config: %w", err)
	}
	return in.insert(ctx, tx, id, &before, m, by)
}

func (in *Installation) insert(ctx context.Context, tx pgx.Tx, id uuid.UUID, before *Model, m ModelInput, by uuid.UUID) (Model, error) {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return Model{}, err
	}
	version := int64(1)
	if before != nil {
		version = before.Version + 1
	}
	_, err = tx.Exec(ctx, `
INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, base_url, model, installation_model, region, price_input_micros, price_output_micros, created_by)
VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''), NULLIF($7, ''), NULLIF($8, ''), NULLIF($9, ''), $10, $11, $12)`,
		tenant, id, version, m.Role, adapterOpenAI, m.BaseURL, m.Model, m.InstallationModel, in.regionOf(m), m.PriceInput, m.PriceOutput, by)
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok && pg.ConstraintName == "ai_model_config_active_role" {
		return Model{}, ErrRoleTaken
	}
	if err != nil {
		return Model{}, fmt.Errorf("ai settings: insert ai_model_config: %w", err)
	}
	after, err := latest(ctx, tx, id)
	if err != nil {
		return Model{}, err
	}
	c := change{subject: audit.SubjectAIModelConfig, id: id, action: audit.ActionCreate, after: after.document(), versionAfter: after.Version, by: by}
	if before != nil {
		c.action, c.before, c.versionBefore = audit.ActionUpdate, before.document(), before.Version
	}
	return after, c.append(ctx, tx)
}

// document is the audited content of a version.
func (m Model) document() any {
	return map[string]any{
		"role": m.Role, "adapter": m.Adapter, "base_url": m.BaseURL, "model": m.Model, "installation_model": m.InstallationModel,
		"region": m.Region, "price_input_micros": m.PriceInput, "price_output_micros": m.PriceOutput,
	}
}

// change is one audit entry. A versionBefore of 0 is "nothing was stored".
type change struct {
	subject                     audit.SubjectType
	id                          uuid.UUID
	action                      audit.Action
	before, after               any
	versionBefore, versionAfter int64
	by                          uuid.UUID
}

func (c change) append(ctx context.Context, tx pgx.Tx) error {
	doc, err := json.Marshal(c.after)
	if err != nil {
		return fmt.Errorf("ai settings: encode audit document: %w", err)
	}
	sum := sha256.Sum256(doc)
	e := audit.Entry{
		Domain: audit.DomainConfig, Action: c.action, SubjectType: c.subject, SubjectID: c.id,
		VersionAfter: &c.versionAfter, ContentSHA256: &sum,
		Actor: audit.Actor{PrincipalID: &c.by}, Source: audit.SourceUser,
	}
	var old json.RawMessage
	if c.versionBefore > 0 {
		e.VersionBefore = &c.versionBefore
		if old, err = json.Marshal(c.before); err != nil {
			return fmt.Errorf("ai settings: encode audit document: %w", err)
		}
	}
	if e.Diff, err = jsondiff.Diff(old, doc); err != nil {
		return fmt.Errorf("ai settings: diff audit document: %w", err)
	}
	if rid := requestid.FromContext(ctx); rid != "" {
		e.RequestID = &rid
	}
	if _, err := audit.Append(ctx, tx, e); err != nil {
		return fmt.Errorf("ai settings: audit %s: %w", c.action, err)
	}
	return nil
}

func value(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
