// Package a2a is the external.Agent adapter for agents that speak A2A
// 1.x over HTTP+JSON (RFC-030 D8). It keeps no state: no database, no
// workflow, no secrets.
//
// The a2a-go SDK provides the wire types, the version negotiation and the
// client. The HTTP exchange is ours (transport.go), so that every byte goes
// through telemetry.OutboundClient and no error quotes the agent, which the
// SDK's own transport does.
package a2a

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	sdk "github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/external"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

const (
	// callTimeout bounds one call (RFC-030 D6). A step with a smaller budget
	// sets a deadline on ctx.
	callTimeout = 120 * time.Second
	// defaultMaxBodyBytes caps one answer, decompressed.
	defaultMaxBodyBytes = 4 << 20
	// maxPages bounds FindByRunKey. One run has a handful of tasks.
	maxPages = 20

	// profileURI names our A2A profile. The run token travels under it, in the
	// message metadata and nowhere else.
	profileURI  = "urn:nava:a2a:arp:v1"
	runTokenKey = profileURI + "/runToken"

	wellKnownCardPath = "/.well-known/agent-card.json"
)

// Config tunes an Adapter. The zero value is valid.
type Config struct {
	// Credential is our outbound credential for one agent. Nil sends none.
	Credential *Credential
	// MaxBodyBytes caps one answer. Default 4 MiB.
	MaxBodyBytes int64
}

// Credential is an outbound credential with the one address it belongs to
// (ADR-023 D4).
type Credential struct {
	// BaseURL is the agent's address: external.Card's URL as it was when the
	// credential was entered. A call to any other scheme, host, port or path
	// is refused.
	BaseURL string
	// Wrap adds the credential to every request to BaseURL. Card fetches go
	// without it.
	Wrap func(http.RoundTripper) http.RoundTripper
}

// Adapter implements external.Agent.
type Adapter struct {
	http    http.RoundTripper
	maxBody int64
}

var _ external.Agent = (*Adapter)(nil)

// New returns an Adapter. It builds its own outbound client, so no caller can
// pair a tenant's URL with a client that reaches private addresses.
func New(tel *telemetry.Telemetry, cfg Config) (*Adapter, error) {
	out, err := telemetry.NewOutboundClient(tel, telemetry.OutboundOptions{Timeout: callTimeout, Egress: telemetry.EgressPublicOnly})
	if err != nil {
		return nil, err
	}
	return newAdapter(out, cfg)
}

func newAdapter(out *telemetry.OutboundClient, cfg Config) (*Adapter, error) {
	if cfg.MaxBodyBytes < 0 {
		return nil, errors.New("a2a: MaxBodyBytes must not be negative")
	}
	a := &Adapter{http: roundTripper(out.Do), maxBody: cfg.MaxBodyBytes}
	if a.maxBody == 0 {
		a.maxBody = defaultMaxBodyBytes
	}
	if cfg.Credential != nil {
		a.http = cfg.Credential.Wrap(a.http)
	}
	return a, nil
}

// FetchCard implements external.Agent. A baseURL without a path means
// the well-known card address; any other is the card's own.
func (a *Adapter) FetchCard(ctx context.Context, baseURL string) (*external.Card, [32]byte, error) {
	var none [32]byte
	u, ok := parseURL(baseURL)
	if !ok {
		return nil, none, external.NewError(external.CodeEndpointRefused)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = wellKnownCardPath
	}
	raw, err := a.do(ctx, http.MethodGet, u, wellKnownCardPath, nil, nil)
	if err != nil {
		return nil, none, asError(err)
	}
	card, _, _, err := parseCard(raw)
	if err != nil {
		return nil, none, asError(err)
	}
	return &external.Card{Raw: raw, PushNotifications: card.Capabilities.PushNotifications}, sha256.Sum256(raw), nil
}

// Start implements external.Agent.
func (a *Adapter) Start(ctx context.Context, card *external.Card, r external.StartRequest) (external.Snapshot, error) {
	req, ok := sendRequest("", r.RunKey, r.MessageID, r.RunToken, r.Parts, r.Async)
	if !ok || (r.Push != nil && (r.Push.URL == "" || r.Push.RunRef == "")) {
		return external.Snapshot{}, external.NewError(external.CodeBadRequest)
	}
	if r.Push != nil {
		req.Config.PushConfig = &sdk.PushConfig{URL: r.Push.URL, Token: r.Push.RunRef}
		if r.Push.Bearer != "" {
			req.Config.PushConfig.Auth = &sdk.PushAuthInfo{Scheme: "Bearer", Credentials: r.Push.Bearer}
		}
	}
	return a.send(ctx, card, req)
}

// Continue implements external.Agent.
func (a *Adapter) Continue(ctx context.Context, card *external.Card, r external.ContinueRequest) (external.Snapshot, error) {
	req, ok := sendRequest(r.TaskID, r.RunKey, r.MessageID, r.RunToken, r.Parts, r.Async)
	if !ok || r.TaskID == "" {
		return external.Snapshot{}, external.NewError(external.CodeBadRequest)
	}
	return a.send(ctx, card, req)
}

// Get implements external.Agent. It leaves historyLength unset, which
// asks for the full history (ADR-012-E2, E2-2).
func (a *Adapter) Get(ctx context.Context, card *external.Card, taskID string) (external.Snapshot, error) {
	return a.task(ctx, card, taskID, func(c *a2aclient.Client) (*sdk.Task, error) {
		return c.GetTask(ctx, &sdk.GetTaskRequest{ID: sdk.TaskID(taskID)})
	})
}

// Cancel implements external.Agent.
func (a *Adapter) Cancel(ctx context.Context, card *external.Card, taskID string) (external.Snapshot, error) {
	s, err := a.task(ctx, card, taskID, func(c *a2aclient.Client) (*sdk.Task, error) {
		return c.CancelTask(ctx, &sdk.CancelTaskRequest{ID: sdk.TaskID(taskID)})
	})
	if e, ok := errors.AsType[*external.Error](err); ok && e.Code == external.CodeUnsupported {
		// The agent does not cancel a task that has ended.
		if got, gerr := a.Get(ctx, card, taskID); gerr == nil && got.State.Terminal() {
			return got, nil
		}
	}
	return s, err
}

// FindByRunKey implements external.Agent.
func (a *Adapter) FindByRunKey(ctx context.Context, card *external.Card, runKey string) ([]external.Snapshot, error) {
	if runKey == "" {
		return nil, external.NewError(external.CodeBadRequest)
	}
	c, err := a.client(ctx, card)
	if err != nil {
		return nil, asError(err)
	}
	var found []external.Snapshot
	req := &sdk.ListTasksRequest{ContextID: runKey}
	for range maxPages {
		page, err := c.ListTasks(ctx, req)
		if err != nil {
			e := asError(err)
			if e.Code == external.CodeUnsupported {
				return nil, external.NewError(external.CodeLookupUnsupported)
			}
			return nil, e
		}
		for _, t := range page.Tasks {
			// An agent may ignore the filter. Another run's task is never
			// ours to read or cancel (ADR-012-E2, E2-1).
			if t == nil || t.ContextID != runKey {
				continue
			}
			s, err := snapshot(t)
			if err != nil {
				return nil, err
			}
			found = append(found, s)
		}
		if page.NextPageToken == "" {
			return found, nil
		}
		req.PageToken = page.NextPageToken
	}
	return nil, external.NewError(external.CodeTooLarge)
}

func (a *Adapter) send(ctx context.Context, card *external.Card, req *sdk.SendMessageRequest) (external.Snapshot, error) {
	c, err := a.client(ctx, card)
	if err != nil {
		return external.Snapshot{}, asError(err)
	}
	res, err := c.SendMessage(ctx, req)
	if err != nil {
		return external.Snapshot{}, asError(err)
	}
	// The profile requires a task in our context: a bare message has no state
	// to read again, and a task elsewhere would never be found again.
	t, ok := res.(*sdk.Task)
	if !ok || t.ContextID != req.Message.ContextID || (req.Message.TaskID != "" && t.ID != req.Message.TaskID) {
		return external.Snapshot{}, external.NewError(external.CodeInvalidResponse)
	}
	return snapshot(t)
}

// task runs call and checks that the agent answered about taskID.
func (a *Adapter) task(ctx context.Context, card *external.Card, taskID string, call func(*a2aclient.Client) (*sdk.Task, error)) (external.Snapshot, error) {
	if taskID == "" {
		return external.Snapshot{}, external.NewError(external.CodeBadRequest)
	}
	c, err := a.client(ctx, card)
	if err != nil {
		return external.Snapshot{}, asError(err)
	}
	t, err := call(c)
	if err != nil {
		return external.Snapshot{}, asError(err)
	}
	if string(t.ID) != taskID {
		return external.Snapshot{}, external.NewError(external.CodeInvalidResponse)
	}
	return snapshot(t)
}

// client returns an SDK client for the card's interface. It opens no
// connection. The SDK's default transports are off: they bring their own HTTP
// client, past the egress guard.
func (a *Adapter) client(ctx context.Context, card *external.Card) (*a2aclient.Client, error) {
	if card == nil {
		return nil, external.NewError(external.CodeInvalidCard)
	}
	_, iface, base, err := parseCard(card.Raw)
	if err != nil {
		return nil, err
	}
	c, err := a2aclient.NewFromEndpoints(ctx, []*sdk.AgentInterface{iface},
		a2aclient.WithDefaultsDisabled(),
		a2aclient.WithTransport(sdk.TransportProtocolHTTPJSON, a2aclient.TransportFactoryFn(
			func(context.Context, *sdk.AgentCard, *sdk.AgentInterface) (a2aclient.Transport, error) {
				return &transport{adapter: a, base: base}, nil
			})))
	if err != nil {
		return nil, external.NewError(external.CodeVersion) // a 1.x version that does not parse
	}
	return c, nil
}

// parseCard returns the card and the first interface in it that we can speak:
// HTTP+JSON, protocol major 1, and a URL that parseURL accepts.
func parseCard(raw []byte) (*sdk.AgentCard, *sdk.AgentInterface, *url.URL, error) {
	var card sdk.AgentCard
	if json.Unmarshal(raw, &card) != nil {
		return nil, nil, nil, external.NewError(external.CodeInvalidCard)
	}
	code := external.CodeInvalidCard
	for _, i := range card.SupportedInterfaces {
		if i == nil || i.ProtocolBinding != sdk.TransportProtocolHTTPJSON {
			continue
		}
		if major, minor, _ := strings.Cut(string(i.ProtocolVersion), "."); major != "1" || strings.Trim(minor, "0123456789.") != "" {
			code = external.CodeVersion
			continue
		}
		base, ok := parseURL(i.URL)
		if !ok {
			return nil, nil, nil, external.NewError(external.CodeEndpointRefused)
		}
		return &card, i, base, nil
	}
	return nil, nil, nil, external.NewError(code)
}

// parseURL accepts an absolute http or https URL without a login, a query or a
// fragment: a secret belongs in none of them. Whether http and the address are
// allowed is the outbound client's decision, at connect time.
func parseURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return nil, false
	}
	return u, true
}

func sendRequest(taskID, runKey, messageID, runToken string, parts []external.Part, async bool) (*sdk.SendMessageRequest, bool) {
	if runKey == "" || messageID == "" || runToken == "" || len(parts) == 0 {
		return nil, false
	}
	m := &sdk.Message{
		ID: messageID, ContextID: runKey, TaskID: sdk.TaskID(taskID), Role: sdk.MessageRoleUser,
		Extensions: []string{profileURI}, Metadata: map[string]any{runTokenKey: runToken},
	}
	for _, p := range parts {
		switch {
		case p.Text != "" && p.Data == nil:
			m.Parts = append(m.Parts, sdk.NewTextPart(p.Text))
		case p.Text == "" && json.Valid(p.Data):
			m.Parts = append(m.Parts, sdk.NewDataPart(p.Data))
		default:
			return nil, false
		}
	}
	return &sdk.SendMessageRequest{Message: m, Config: &sdk.SendMessageConfig{ReturnImmediately: async}}, true
}
