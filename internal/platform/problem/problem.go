// Package problem writes RFC 9457 application/problem+json error responses
// and holds the registry of error codes (api/errors.yaml).
//
// The body is built only from registry text and server-known values. Request
// input (a path value, a query value, a body field value) never goes into
// it: not in detail, not in instance, not in errors.
package problem

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/httperr"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/requestid"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/strictyaml"
)

// ContentType is the Content-Type of every error response.
const ContentType = "application/problem+json"

// Code is a registered error code. Every constant here must be in
// api/errors.yaml, and the registry test fails if the two drift.
type Code string

// The registered codes.
const (
	TenantUnresolved          Code = "tenant_unresolved"
	InvalidToken              Code = "invalid_token"
	TenantSuspended           Code = "tenant_suspended"     // ADR-016 D5
	ExternalNotAllowed        Code = "external_not_allowed" // ADR-017 D9, E1-6
	IdempotencyKeyReuse       Code = "idempotency_key_reuse"
	IdempotencyInFlight       Code = "idempotency_in_flight"
	Forbidden                 Code = "forbidden"
	DomainClaimed             Code = "domain_claimed"
	InvalidIdPConfig          Code = "invalid_idp_config"
	OnboardingConflict        Code = "onboarding_conflict"
	OnboardingTenantSuspended Code = "onboarding_tenant_suspended" // ADR-016, replayed onboarding
	OnboardingAbandoned       Code = "onboarding_abandoned"        // ADR-018 D5, the old key of a cancelled setup
	InvalidCursor             Code = "invalid_cursor"
	RateLimited               Code = "rate_limited"
	RetryLater                Code = "retry_later"
	NotFound                  Code = "not_found"
	ValidationFailed          Code = "validation_failed"
	MethodNotAllowed          Code = "method_not_allowed"
	NotImplemented            Code = "not_implemented"
	InternalError             Code = "internal_error"
	InvalidDefinition         Code = "invalid_definition"
	EntityTypeExists          Code = "entity_type_exists"
	NumberPrefixTaken         Code = "number_prefix_taken"
	SchemaBreakingChange      Code = "schema_breaking_change"
	InvalidLayout             Code = "invalid_layout" // ADR-014 L2
	WorkflowDefinitionInvalid Code = "workflow_definition_invalid"
	ActionInputsInvalid       Code = "action_inputs_invalid"
	ActionCriteriaFailed      Code = "action_criteria_failed"
	RecordInvalid             Code = "record_invalid"
	IfMatchRequired           Code = "if_match_required"
	VersionConflict           Code = "version_conflict"
	IllegalTransition         Code = "illegal_transition"
	UniqueViolation           Code = "unique_violation"
	ConfigSecretInContent     Code = "config_secret_in_content"
	DefinitionSecretRequired  Code = "definition_secret_required"
	AssignmentGroupRemoved    Code = "assignment_group_removed"
	HistoryTooLong            Code = "history_too_long"
	MaskedField               Code = "masked_field"
	FieldNotWritable          Code = "field_not_writable"
	InvalidAccessPolicy       Code = "invalid_access_policy"
	InvalidActions            Code = "invalid_actions"
	ExportInProgress          Code = "export_in_progress"
	ChainAlive                Code = "chain_alive"
	// ADR-019 D11: the restart of a date sweep chain that is running, or absent.
	DateSweepAlive  Code = "date_sweep_alive"
	DateSweepAbsent Code = "date_sweep_absent"
	// ADR-019 D10: an entity type version removes, un-flags or changes the
	// format of a field a current date.due workflow uses.
	TriggerReference Code = "trigger_reference"
	// P6-13 (ADR-005 §3.4 rule 2): a write changes or removes the stored
	// value of an x-nava-immutable property.
	FieldImmutable Code = "field_immutable"
	// ADR-006 D8: the metadata refusals for x-nava-filterable and the
	// reserved x-nava-searchable (metadata.RefusalError).
	FilterableFieldNotTopLevel Code = "filterable_field_not_top_level"
	FilterableFieldTypeChange  Code = "filterable_field_type_change"
	SearchableNotAvailable     Code = "searchable_not_available"
	// ADR-006 D6: a list filter on a data field the registry does not serve.
	FieldNotFilterable Code = "field_not_filterable"
	FieldNotReady      Code = "field_not_ready"
	// ADR-006 D8, D12 (P7-04): publish refusals for the field-index registry.
	IndexQuotaExceeded Code = "index_quota_exceeded"
	// ADR-015 D12 (TICK-1465): a definition with categories while NAVA_CATEGORIES_ENABLED is off.
	CategoriesNotEnabled Code = "categories_not_enabled"
	FieldIndexBusy       Code = "field_index_busy"
	// ADR-006-A3 A3-2 (TICK-1218): the operator promotes a bool or array
	// field; only scalar num, text and ts fields take a slot.
	FieldNotPromotable Code = "field_not_promotable"
	// ADR-005 (S18): number formats.
	NumberFormatExists            Code = "number_format_exists"
	NumberFormatPrefixRequired    Code = "number_format_prefix_required"
	NumberFormatInvalid           Code = "number_format_invalid"
	NumberingTemplatesUnavailable Code = "numbering_templates_unavailable"
	InvalidTimeZone               Code = "invalid_time_zone"
	InvalidDisplayName            Code = "invalid_display_name" // TICK-1393, ADR-013-E1
	ThemeInvalid                  Code = "theme_invalid"        // TICK-1406, ADR-007-A2
	ThemeContrast                 Code = "theme_contrast"       // TICK-1406, ADR-007-A2
	InvalidTenantLimits           Code = "invalid_tenant_limits"
	// ADR-016 D4 (TICK-1495): the operator's tenant state change.
	InvalidTenantStateChange Code = "invalid_tenant_state_change"
	TenantProvisioning       Code = "tenant_provisioning"
	// The cancel of a failed setup (ADR-018).
	TenantAbandoned       Code = "tenant_abandoned"
	InvalidAbandonRequest Code = "invalid_abandon_request"
	TenantNotAbandonable  Code = "tenant_not_abandonable"
	TenantBusy            Code = "tenant_busy"
	AbandonConflict       Code = "abandon_conflict"
	AbandonIncomplete     Code = "abandon_incomplete"
	// TICK-1218: the operator's promote or demote body is not strict JSON.
	InvalidFieldIndexChange Code = "invalid_field_index_change"
	NumberFormatOverlap     Code = "number_format_overlap"
	NumberFormatNotFound    Code = "number_format_not_found"
	NumberSpaceExhausted    Code = "number_space_exhausted"
	// ADR-005 section 3.4 (TICK-681): a mask on a field the number format uses.
	MaskConflictsNumberFormat Code = "mask_conflicts_number_format"
	LinkTargetNotFound        Code = "link_target_not_found"
	LinkExists                Code = "link_exists"
	// ADR-007 D13, contract C3 (TICK-814): the host app's client_id is
	// already registered, or the IdP already holds a client of that id that
	// the platform did not register.
	EmbeddingClientExists Code = "embedding_client_exists"
	// The operator route refuses a well-formed body: not strict JSON (duplicate
	// member name, invalid UTF-8), a display_name that names a tenant, or a kind
	// not served yet.
	InvalidEmbeddingClient Code = "invalid_embedding_client"
	// ADR-007 D13, ADR-007-A1 D1-A1.7 (TICK-815): the tenant PUT of a host app
	// the registry does not hold or has retired; a body member the route does
	// not accept.
	EmbeddingClientNotRegistered Code = "embedding_client_not_registered"
	UnknownField                 Code = "unknown_field"
	// The PUT body is not strict JSON (a duplicate member or invalid UTF-8).
	EmbeddingClientInvalid Code = "embedding_client_invalid"
	// ADR-007 D2, D3 (TICK-813): the client gate refuses a host app the tenant
	// has not enabled, and an Origin not on its allow-list.
	ClientNotEnabled Code = "client_not_enabled"
	OriginNotAllowed Code = "origin_not_allowed"
	// The two-person rule (ADR-012-A1 A1-7, A1-8).
	SecondApprovalRequired Code = "second_approval_required"
	NotWidening            Code = "not_widening"
	ApproverIsRequester    Code = "approver_is_requester"
	ApproverNotSeparate    Code = "approver_not_separate"
	RequesterNotUser       Code = "requester_not_user"
	RequestExpired         Code = "request_expired"
	RequestStale           Code = "request_stale"
	RequestDecided         Code = "request_decided"
	// ADR-017 D17, ADR-017-E1 E1-6 (TICK-1515): a publish that would expose a
	// unique field to outside users, or leave an exposed type with no
	// requester column.
	ExternalUniqueField      Code = "external_unique_field"
	ExternalRequesterMissing Code = "external_requester_missing"
	// ADR-017 D10, D18, E1-10 (TICK-1536): nava-portal's sign-in refusals.
	BotProofRefused Code = "bot_proof_refused"
	CodeRefused     Code = "code_refused"
	ConsentRequired Code = "consent_required"
	InvalidEmail    Code = "invalid_email"
	// ADR-017-E1 E1-3 (TICK-1725): createRecord by a guest who has a ticket.
	GuestTicketExists Code = "guest_ticket_exists"
	// ADR-017-E1 E1-5, ADR-017-E4 E4-5 (TICK-1726): changing a guest's code.
	NotAGuestTicket   Code = "not_a_guest_ticket"
	GuestTicketClosed Code = "guest_ticket_closed"
	CodeAlreadyIssued Code = "code_already_issued"
	// ADR-017 D7, D13, D14 (TICK-1537): the administrator's outside-access
	// routes and the operator's support address routes.
	InvalidExternalAccess Code = "invalid_external_access"
	PublicDomain          Code = "public_domain"
	DomainTaken           Code = "domain_taken"
	AlreadyInvited        Code = "already_invited"
	NotPending            Code = "not_pending"
	InvalidPortalAddress  Code = "invalid_portal_address"
	HostTaken             Code = "host_taken"
	TenantHasAddress      Code = "tenant_has_address"
	// ADR-017 D11, E3 (TICK-1639): the operator's connection routes.
	InvalidExternalConnection Code = "invalid_external_connection"
	SharedIssuer              Code = "shared_issuer"
	ConnectionExists          Code = "connection_exists"
	ConnectionAlreadyEnabled  Code = "connection_already_enabled"
	ConnectionInUse           Code = "connection_in_use"
	// ADR-023 D7 (TICK-1666): the installation has no pepper file, or no public
	// key file for the secret's pair.
	SecretStoreNotAvailable Code = "secret_store_not_available"
	// ADR-024 D5 (TICK-1883): a draft part over its limit, and the tenant's
	// limit on drafts.
	DraftTooLarge Code = "draft_too_large"
	TooManyDrafts Code = "too_many_drafts"
	// VersionChanged is the 409 of publishing a workflow draft when another
	// version was published since it was made (ADR-024 D1).
	VersionChanged Code = "version_changed"
	// TICK-1645: the audit diff of the change would pass jsondiff.MaxBytes.
	ChangeTooLarge Code = "change_too_large"
	// ADR-023 D16 (TICK-1667): connectors.
	AdapterVersionUnsupported Code = "adapter_version_unsupported"
	AdapterConfigInvalid      Code = "adapter_config_invalid"
	AdapterDisabled           Code = "adapter_disabled"
	// D-13-21, D-13-22 (TICK-1350): AI models and settings.
	UnknownAIRole            Code = "unknown_ai_role"
	UnknownRegion            Code = "unknown_region"
	RegionNotAllowed         Code = "region_not_allowed"
	UnknownInstallationModel Code = "unknown_installation_model"
	PriceNotAllowed          Code = "price_not_allowed"
	AIModelURLRefused        Code = "ai_model_url_refused"
	AIModelInvalid           Code = "ai_model_invalid"
	AISettingsInvalid        Code = "ai_settings_invalid"
	AIRoleTaken              Code = "ai_role_taken"
	// ADR-007-E4 E4-6 (TICK-1980): an AI agent locks the tenant's AI model.
	AgentInstalled Code = "agent_installed"
	// ADR-024 D11 (TICK-1958): stopping a workflow run that has ended.
	RunClosed Code = "run_closed"
	// ADR-024 D9 (TICK-1968): retrying a failed workflow run.
	NotRetryable   Code = "not_retryable"
	AlreadyRetried Code = "already_retried"
	WorkflowOff    Code = "workflow_off"
)

// Codes lists every Code constant.
func Codes() []Code {
	return []Code{
		TenantUnresolved, InvalidToken, TenantSuspended, IdempotencyKeyReuse, IdempotencyInFlight, Forbidden, DomainClaimed, InvalidIdPConfig, OnboardingConflict, OnboardingTenantSuspended, OnboardingAbandoned, InvalidCursor,
		RateLimited, RetryLater, NotFound, ValidationFailed, MethodNotAllowed,
		NotImplemented, InternalError, InvalidDefinition, EntityTypeExists, NumberPrefixTaken, SchemaBreakingChange, InvalidLayout, WorkflowDefinitionInvalid, RecordInvalid,
		ActionInputsInvalid, ActionCriteriaFailed,
		IfMatchRequired, VersionConflict, IllegalTransition, UniqueViolation, ConfigSecretInContent, DefinitionSecretRequired, AssignmentGroupRemoved, HistoryTooLong, ExportInProgress, ChainAlive, DateSweepAlive, DateSweepAbsent, TriggerReference,
		MaskedField, FieldNotWritable, FieldImmutable, InvalidAccessPolicy, InvalidActions,
		FilterableFieldNotTopLevel, FilterableFieldTypeChange, SearchableNotAvailable,
		FieldNotFilterable, FieldNotReady,
		IndexQuotaExceeded, FieldIndexBusy, FieldNotPromotable, CategoriesNotEnabled,
		NumberFormatExists, NumberFormatPrefixRequired, NumberFormatInvalid, NumberingTemplatesUnavailable, InvalidTimeZone, InvalidDisplayName, ThemeInvalid, ThemeContrast, InvalidTenantLimits, InvalidTenantStateChange, TenantProvisioning,
		TenantAbandoned, InvalidAbandonRequest, TenantNotAbandonable, TenantBusy, AbandonConflict, AbandonIncomplete, InvalidFieldIndexChange,
		NumberFormatOverlap, NumberFormatNotFound, NumberSpaceExhausted, MaskConflictsNumberFormat,
		LinkTargetNotFound, LinkExists, ClientNotEnabled, OriginNotAllowed, EmbeddingClientNotRegistered, UnknownField, EmbeddingClientInvalid, EmbeddingClientExists, InvalidEmbeddingClient,
		SecondApprovalRequired, NotWidening, ApproverIsRequester, ApproverNotSeparate, RequesterNotUser, RequestExpired, RequestStale, RequestDecided,
		ExternalUniqueField, ExternalRequesterMissing,
		BotProofRefused, CodeRefused, ConsentRequired, InvalidEmail, GuestTicketExists, NotAGuestTicket, GuestTicketClosed, CodeAlreadyIssued,
		InvalidExternalAccess, PublicDomain, DomainTaken, AlreadyInvited, NotPending,
		InvalidPortalAddress, HostTaken, TenantHasAddress,
		InvalidExternalConnection, SharedIssuer, ConnectionExists, ConnectionAlreadyEnabled, ConnectionInUse,
		SecretStoreNotAvailable, ChangeTooLarge,
		DraftTooLarge, TooManyDrafts, VersionChanged,
		AdapterVersionUnsupported, AdapterConfigInvalid, AdapterDisabled,
		UnknownAIRole, UnknownRegion, RegionNotAllowed, UnknownInstallationModel, PriceNotAllowed, AIModelURLRefused, AIModelInvalid, AISettingsInvalid, AIRoleTaken, AgentInstalled,
		RunClosed, NotRetryable, AlreadyRetried, WorkflowOff,
	}
}

// Entry is one registry row.
type Entry struct {
	Code   Code   `yaml:"code"`
	Status int    `yaml:"status"`
	Title  string `yaml:"title"`
	Detail string `yaml:"detail"`
}

// FieldError names one failing field of a validation_failed response.
type FieldError struct {
	Pointer string `json:"pointer"`
	Rule    string `json:"rule,omitempty"`
	Detail  string `json:"detail,omitempty"`
	// Token and Reason name a refused theme token (theme_invalid, ADR-007-A2
	// § Theme); Mode, Pair, Ratio and Required name a failed contrast pair
	// (theme_contrast). None carries a request value.
	Token    string  `json:"token,omitempty"`
	Reason   string  `json:"reason,omitempty"`
	Mode     string  `json:"mode,omitempty"`
	Pair     string  `json:"pair,omitempty"`
	Ratio    float64 `json:"ratio,omitempty"`
	Required float64 `json:"required,omitempty"`
}

// ChangeReason is one reason an access change widens: a code, a JSON pointer
// into the submitted body, and the op and field it is about. It never holds an
// id or a value.
type ChangeReason struct {
	Code    string `json:"code"`
	Pointer string `json:"pointer"`
	Op      string `json:"op,omitempty"`
	Field   string `json:"field,omitempty"`
}

// Registry maps a Code to its status, title and fixed detail text.
type Registry struct {
	entries map[Code]Entry
}

// LoadRegistry parses errors.yaml through the strict loader.
func LoadRegistry(data []byte) (*Registry, error) {
	var doc struct {
		Codes []Entry `yaml:"codes"`
	}
	if err := strictyaml.Decode(data, &doc); err != nil {
		return nil, fmt.Errorf("error registry: %w", err)
	}
	reg := &Registry{entries: make(map[Code]Entry, len(doc.Codes))}
	for _, e := range doc.Codes {
		if e.Code == "" || e.Title == "" || e.Detail == "" || e.Status < 400 || e.Status > 599 {
			return nil, fmt.Errorf("error registry: incomplete entry %q", e.Code)
		}
		if _, dup := reg.entries[e.Code]; dup {
			return nil, fmt.Errorf("error registry: duplicate code %q", e.Code)
		}
		reg.entries[e.Code] = e
	}
	for _, c := range Codes() {
		if _, ok := reg.entries[c]; !ok {
			return nil, fmt.Errorf("error registry: code %q is used in Go but not registered", c)
		}
	}
	return reg, nil
}

// Lookup returns the entry for code.
func (reg *Registry) Lookup(code Code) (Entry, bool) {
	e, ok := reg.entries[code]
	return e, ok
}

// Body is the wire shape, the Problem schema of api/openapi.yaml (api/openapi.bundled.yaml in the bundle).
type Body struct {
	Type     string       `json:"type"`
	Title    string       `json:"title"`
	Status   int          `json:"status"`
	Code     Code         `json:"code"`
	Detail   string       `json:"detail"`
	Instance string       `json:"instance,omitempty"`
	Errors   []FieldError `json:"errors,omitempty"`
	// IndexProgress is the whole percentage (0-100) of a field's backfill, on
	// field_not_ready only. It is read from the registry row and is the only
	// thing the body says about the field (ADR-006 D6).
	IndexProgress *int `json:"index_progress,omitempty"`
	// Reasons is on second_approval_required only: why the change widens.
	Reasons []ChangeReason `json:"reasons,omitempty"`
}

// Write sends the problem for code, for a 4xx only: a 5xx goes through
// WriteError, which reports the cause (a test enforces it). The status comes
// from the registry, so a handler cannot send a code with a status the
// registry does not list. An unregistered code is a programming error and is
// sent as internal_error.
func (reg *Registry) Write(w http.ResponseWriter, r *http.Request, code Code, errs ...FieldError) {
	write(w, r, reg.Body(r.Context(), code, errs...))
}

// WriteNotReady sends the 422 field_not_ready problem with index_progress,
// the registry's whole percentage for the field (ADR-006 D6).
func (reg *Registry) WriteNotReady(w http.ResponseWriter, r *http.Request, progress int) {
	b := reg.Body(r.Context(), FieldNotReady)
	b.IndexProgress = &progress
	write(w, r, b)
}

// WriteSecondApproval sends the 409 second_approval_required problem with the
// reasons the change widens access (ADR-012-A1 A1-7).
func (reg *Registry) WriteSecondApproval(w http.ResponseWriter, r *http.Request, reasons []ChangeReason) {
	b := reg.Body(r.Context(), SecondApprovalRequired)
	b.Reasons = reasons
	write(w, r, b)
}

// WriteError sends the problem for code like Write and, for a 5xx, first
// reports err through httperr.Report: the span is marked failed and the error
// text goes to the log only. The body never carries err's text.
func (reg *Registry) WriteError(w http.ResponseWriter, r *http.Request, log *slog.Logger, code Code, err error, attrs ...slog.Attr) {
	if e, ok := reg.Lookup(code); !ok || e.Status >= http.StatusInternalServerError {
		httperr.Report(r.Context(), log, "api error", httperr.TypeOf(err), err, attrs...)
	}
	reg.Write(w, r, code)
}

// Body builds the problem for code, with the request id of ctx as instance. An
// unregistered code is a programming error and is built as internal_error.
func (reg *Registry) Body(ctx context.Context, code Code, errs ...FieldError) Body {
	e, ok := reg.Lookup(code)
	if !ok {
		e, _ = reg.Lookup(InternalError)
		code = InternalError
	}
	return Body{
		Type:     "urn:nava:problem:" + string(code),
		Title:    e.Title,
		Status:   e.Status,
		Code:     code,
		Detail:   e.Detail,
		Instance: "urn:nava:request:" + requestid.FromContext(ctx),
		Errors:   errs,
	}
}

// Internal writes the internal_error problem without a registry, for the panic
// recovery path, which must not fail. The text is checked against the registry
// by the registry test.
func Internal(w http.ResponseWriter, r *http.Request) {
	write(w, r, Body{
		Type:     "urn:nava:problem:" + string(InternalError),
		Title:    "Internal error",
		Status:   http.StatusInternalServerError,
		Code:     InternalError,
		Detail:   "The server failed to handle the request. Quote the instance when reporting it.",
		Instance: "urn:nava:request:" + requestid.FromContext(r.Context()),
	})
}

// marshal is json.Marshal; tests replace it to reach the failure branch.
var marshal = json.Marshal //nolint:gochecknoglobals // test seam, replaced only by tests

func write(w http.ResponseWriter, _ *http.Request, b Body) {
	out, err := marshal(b)
	if err != nil { // a Body of strings and ints cannot fail to marshal
		http.Error(w, http.StatusText(http.StatusInternalServerError), http.StatusInternalServerError)
		return
	}
	h := w.Header()
	h.Set("Content-Type", ContentType)
	h.Set("Content-Length", fmt.Sprint(len(out)))
	w.WriteHeader(b.Status)
	_, _ = w.Write(out)
}
