// Package openaicompat is the model.Provider adapter for servers that speak
// the OpenAI chat completions API (RFC-030 D16).
package openaicompat

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"sync/atomic"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// callTimeout bounds one call (RFC-030 D34). A step with a smaller budget
// sets a deadline on ctx.
const callTimeout = 120 * time.Second

const route = "/chat/completions"

// Adapter implements model.Provider.
type Adapter struct {
	tenant       *telemetry.OutboundClient
	installation *telemetry.OutboundClient
	tracer       trace.Tracer
}

var _ model.Provider = (*Adapter)(nil)

// New returns an Adapter. It builds its own outbound clients, so no caller
// can pair a tenant's URL with a client that reaches private addresses.
func New(tel *telemetry.Telemetry) (*Adapter, error) {
	tenant, err := telemetry.NewOutboundClient(tel, telemetry.EgressPublicOnly, telemetry.OutboundOptions{Timeout: callTimeout})
	if err != nil {
		return nil, err
	}
	installation, err := telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{Timeout: callTimeout})
	if err != nil {
		return nil, err
	}
	return &Adapter{
		tenant: tenant, installation: installation,
		tracer: tel.TracerProvider.Tracer("github.com/Navaladi2019/TicketingSystem/internal/ai/model/openaicompat"),
	}, nil
}

// Chat implements model.Provider. Its span carries the tokens and an
// installation model's name, never text (RFC-030 D30). The span's duration is
// the latency, and error.type is the outcome: a span without it succeeded.
func (a *Adapter) Chat(ctx context.Context, req model.ChatRequest) (model.ChatResponse, error) {
	ctx, span := a.tracer.Start(ctx, "ai.model.chat", trace.WithAttributes(telemetry.GenAIModelKey.String(spanModel(req.Model))))
	defer span.End()

	resp, err := a.chat(ctx, req)
	span.SetAttributes(
		telemetry.GenAIInputTokensKey.Int64(resp.Usage.InputTokens),
		telemetry.GenAIOutputTokensKey.Int64(resp.Usage.OutputTokens),
	)
	if err != nil {
		span.SetStatus(codes.Error, string(err.Code))
		span.SetAttributes(attribute.String("error.type", string(err.Code)))
		return model.ChatResponse{Usage: resp.Usage}, err
	}
	return resp, nil
}

// spanModel is the model name for the span. A tenant-entered name is free text
// (it could hold a pasted key or an email), so it is not exported.
func spanModel(m model.ModelRef) string {
	if m.Origin == model.OriginInstallation {
		return m.Name
	}
	return "_OTHER"
}

func (a *Adapter) chat(ctx context.Context, req model.ChatRequest) (model.ChatResponse, *model.ProviderError) {
	none := model.ChatResponse{Usage: req.Unbilled()}
	if err := req.Validate(); err != nil {
		return none, asProviderError(err)
	}
	endpoint, ok := endpointURL(req.Model.BaseURL)
	if !ok {
		return none, model.NewError(model.CodeBadRequest, nil)
	}
	payload, err := encode(req)
	if err != nil {
		return none, model.NewError(model.CodeBadRequest, nil)
	}
	// Once the headers are on the wire the provider may work, and bill, so a
	// call that ends without a readable answer reports the input estimate.
	unanswered := model.ChatResponse{Usage: req.Usage(0, 0, 0)}
	var sent atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{WroteHeaders: func() { sent.Store(true) }})
	ctx = telemetry.WithRoute(telemetry.WithoutRedirects(ctx), route)
	hreq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return none, model.NewError(model.CodeBadRequest, nil)
	}
	hreq.Header.Set("Content-Type", "application/json")
	hreq.Header.Set("Accept", "application/json")

	client := a.tenant
	if req.Model.Origin == model.OriginInstallation {
		client = a.installation
	}
	hresp, err := client.Do(hreq)
	if err != nil {
		perr := transportError(ctx, err)
		if sent.Load() && !errors.Is(perr, model.ErrEndpointRefused) {
			return unanswered, perr
		}
		return none, perr
	}
	defer func() { _ = hresp.Body.Close() }()
	if perr := statusError(hresp.StatusCode); perr != nil {
		return none, perr // the body is provider text, so it is never read
	}
	body, err := io.ReadAll(io.LimitReader(hresp.Body, model.MaxResponseBytes+1))
	if err != nil {
		return unanswered, transportError(ctx, err)
	}
	if len(body) > model.MaxResponseBytes {
		return unanswered, model.NewError(model.CodeTooLarge, nil)
	}
	resp, ok := decode(body, req)
	if !ok {
		return resp, model.NewError(model.CodeUpstream, nil)
	}
	if err := req.CheckResponse(resp); err != nil {
		return resp, asProviderError(err)
	}
	return resp, nil
}

// endpointURL appends the route to base. A base with credentials, a query or
// a fragment is refused: a secret belongs in none of them.
func endpointURL(base string) (string, bool) {
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Hostname() == "" ||
		u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", false
	}
	return u.JoinPath(route).String(), true
}

func statusError(status int) *model.ProviderError {
	switch {
	case status == http.StatusOK:
		return nil
	case status >= 300 && status < 400:
		return model.NewError(model.CodeBadRequest, model.ErrEndpointRefused)
	case status == http.StatusUnauthorized, status == http.StatusForbidden:
		return model.NewError(model.CodeAuth, nil)
	case status == http.StatusRequestEntityTooLarge:
		return model.NewError(model.CodeTooLarge, nil)
	case status == http.StatusTooManyRequests:
		return model.NewError(model.CodeRateLimited, nil)
	case status >= 400 && status < 500: // 408 too: no 4xx is retried (RFC-030 D6)
		return model.NewError(model.CodeBadRequest, nil)
	case status == http.StatusGatewayTimeout:
		return model.NewError(model.CodeTimeout, nil)
	}
	return model.NewError(model.CodeUpstream, nil)
}

func transportError(ctx context.Context, err error) *model.ProviderError {
	if ctx.Err() != nil {
		return model.NewError(model.CodeTimeout, ctx.Err())
	}
	if errors.Is(err, telemetry.ErrEgressRefused) || errors.Is(err, telemetry.ErrRedirectRefused) {
		return model.NewError(model.CodeBadRequest, model.ErrEndpointRefused)
	}
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return model.NewError(model.CodeTimeout, context.DeadlineExceeded)
	}
	return model.NewError(model.CodeUpstream, nil)
}

func asProviderError(err error) *model.ProviderError {
	if pe, ok := errors.AsType[*model.ProviderError](err); ok {
		return pe
	}
	return model.NewError(model.CodeUpstream, nil)
}
