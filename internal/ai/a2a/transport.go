package a2a

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"

	sdk "github.com/a2aproject/a2a-go/v2/a2a"
	"github.com/a2aproject/a2a-go/v2/a2aclient"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/external"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// transport is the HTTP+JSON binding for the four operations we use. The
// embedded interface is nil: the adapter calls no other method.
type transport struct {
	a2aclient.Transport
	adapter *Adapter
	base    *url.URL
}

func (t *transport) SendMessage(ctx context.Context, params a2aclient.ServiceParams, req *sdk.SendMessageRequest) (sdk.SendMessageResult, error) {
	var res sdk.StreamResponse
	if err := t.call(ctx, http.MethodPost, req.Tenant, "/message:send", "", "/message:send", params, req, &res); err != nil {
		return nil, err
	}
	switch e := res.Event.(type) {
	case *sdk.Task:
		return e, nil
	case *sdk.Message:
		return e, nil
	}
	return nil, external.NewError(external.CodeInvalidResponse)
}

func (t *transport) GetTask(ctx context.Context, params a2aclient.ServiceParams, req *sdk.GetTaskRequest) (*sdk.Task, error) {
	var res sdk.Task
	if err := t.call(ctx, http.MethodGet, req.Tenant, "/tasks/"+url.PathEscape(string(req.ID)), "", "/tasks/{id}", params, nil, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (t *transport) CancelTask(ctx context.Context, params a2aclient.ServiceParams, req *sdk.CancelTaskRequest) (*sdk.Task, error) {
	var res sdk.Task
	if err := t.call(ctx, http.MethodPost, req.Tenant, "/tasks/"+url.PathEscape(string(req.ID))+":cancel", "", "/tasks/{id}:cancel", params, nil, &res); err != nil {
		return nil, err
	}
	return &res, nil
}

func (t *transport) ListTasks(ctx context.Context, params a2aclient.ServiceParams, req *sdk.ListTasksRequest) (*sdk.ListTasksResponse, error) {
	query := url.Values{"contextId": {req.ContextID}}
	if req.PageToken != "" {
		query.Set("pageToken", req.PageToken)
	}
	var res struct {
		sdk.ListTasksResponse
		Error json.RawMessage `json:"error"`
	}
	if err := t.call(ctx, http.MethodGet, req.Tenant, "/tasks", query.Encode(), "/tasks", params, nil, &res); err != nil {
		return nil, err
	}
	if res.Error != nil { // an error sent as a 200 would read as "no tasks"
		return nil, external.NewError(external.CodeInvalidResponse)
	}
	return &res.ListTasksResponse, nil
}

// call sends one request and decodes the answer into out. path is escaped;
// route is its template, the only part of it that telemetry sees.
func (t *transport) call(ctx context.Context, method, tenant, path, query, route string, params a2aclient.ServiceParams, in, out any) error {
	u := t.base
	if tenant != "" {
		u = u.JoinPath(url.PathEscape(tenant))
	}
	u = u.JoinPath(path)
	u.RawQuery = query
	var body []byte
	if in != nil {
		var err error
		if body, err = json.Marshal(in); err != nil {
			return external.NewError(external.CodeBadRequest)
		}
	}
	// An agent may require the profile, and looks for it in this header only.
	// params is the SDK's copy for this one call.
	params.Append(sdk.SvcParamExtensions, profileURI)
	raw, err := t.adapter.do(ctx, method, u, route, params, body)
	if err != nil {
		return err
	}
	if json.Unmarshal(raw, out) != nil {
		return external.NewError(external.CodeInvalidResponse)
	}
	return nil
}

// do is the one place that talks to an agent. It returns the body of a 200,
// and for everything else an *external.Error.
func (a *Adapter) do(ctx context.Context, method string, u *url.URL, route string, params a2aclient.ServiceParams, body []byte) ([]byte, error) {
	ctx = telemetry.WithRoute(telemetry.WithoutRedirects(ctx), route)
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return nil, external.NewError(external.CodeBadRequest)
	}
	for k, vs := range params {
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	req.Header.Set("Accept", "application/a2a+json, application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := a.http.RoundTrip(req)
	if err != nil {
		return nil, transportError(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, a.maxBody+1))
	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp.StatusCode, raw) // the status counts even when the body broke off
	}
	if err != nil {
		return nil, transportError(ctx, err)
	}
	if int64(len(raw)) > a.maxBody {
		return nil, external.NewError(external.CodeTooLarge)
	}
	return raw, nil
}

// statusError maps an answer that is not a 200. Of the body it reads only
// A2A's own reason, and only the ones listed here.
func statusError(status int, body []byte) *external.Error {
	switch reason(body) {
	case sdk.ErrorReason(sdk.ErrTaskNotFound):
		return external.NewError(external.CodeTaskNotFound)
	case sdk.ErrorReason(sdk.ErrVersionNotSupported):
		return external.NewError(external.CodeVersion)
	case sdk.ErrorReason(sdk.ErrTaskNotCancelable), sdk.ErrorReason(sdk.ErrUnsupportedOperation),
		sdk.ErrorReason(sdk.ErrMethodNotFound), sdk.ErrorReason(sdk.ErrPushNotificationNotSupported):
		return external.NewError(external.CodeUnsupported)
	}
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return external.NewError(external.CodeAuth)
	case http.StatusNotFound, http.StatusMethodNotAllowed, http.StatusNotImplemented:
		return external.NewError(external.CodeUnsupported)
	case http.StatusTooManyRequests:
		return external.NewError(external.CodeRateLimited)
	case http.StatusRequestTimeout, http.StatusGatewayTimeout:
		return external.NewError(external.CodeTimeout)
	}
	switch {
	case status >= 500:
		return external.NewError(external.CodeUnavailable)
	case status >= 400:
		return external.NewError(external.CodeBadRequest)
	case status >= 300:
		return external.NewError(external.CodeEndpointRefused)
	}
	return external.NewError(external.CodeInvalidResponse)
}

// reason is the reason in a google.rpc.Status error body, or "".
func reason(body []byte) string {
	var e struct {
		Error struct {
			Details []struct {
				Domain string `json:"domain"`
				Reason string `json:"reason"`
			} `json:"details"`
		} `json:"error"`
	}
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	for _, d := range e.Error.Details {
		if d.Domain == sdk.ProtocolDomain {
			return d.Reason
		}
	}
	return ""
}

func transportError(ctx context.Context, err error) *external.Error {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return external.NewError(external.CodeCanceled)
	case ctx.Err() != nil:
		return external.NewError(external.CodeTimeout)
	case errors.Is(err, telemetry.ErrEgressRefused), errors.Is(err, telemetry.ErrRedirectRefused):
		return external.NewError(external.CodeEndpointRefused)
	}
	if ne, ok := errors.AsType[net.Error](err); ok && ne.Timeout() {
		return external.NewError(external.CodeTimeout)
	}
	return external.NewError(external.CodeUnavailable)
}

// asError drops everything of err but our own error in it. What else the SDK
// could return may quote the agent.
func asError(err error) *external.Error {
	if e, ok := errors.AsType[*external.Error](err); ok {
		return e
	}
	return external.NewError(external.CodeInvalidResponse)
}
