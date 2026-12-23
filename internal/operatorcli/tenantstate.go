package operatorcli

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"text/tabwriter"

	"github.com/google/uuid"
)

// The reason codes of ADR-016 D4, per target state.
func suspendReasons() []string {
	return []string{"nonpayment", "security", "customer_request", "other"}
}

func reactivateReasons() []string {
	return []string{"payment_received", "incident_resolved", "customer_request", "other"}
}

// referencePattern is a ticket id: 1 to 64 of [A-Za-z0-9._/-].
var referencePattern = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,64}$`)

const reactivateWarning = "Timers and deadlines kept running. Overdue steps will all fire now."

// stateRequest mirrors SetTenantStateRequest in api/paths/operator.yaml.
type stateRequest struct {
	State         string `json:"state"`
	ConfirmDomain string `json:"confirm_domain,omitempty"`
	ReasonCode    string `json:"reason_code"`
	Reference     string `json:"reference,omitempty"`
}

// tenantState mirrors TenantState.
type tenantState struct {
	ID           string `json:"id"`
	State        string `json:"state"`
	StateVersion int64  `json:"state_version"`
}

// auditEntry mirrors TenantAuditEntry. The JSON output marshals it back.
type auditEntry struct {
	ID          string `json:"id"`
	OccurredAt  string `json:"occurred_at"`
	Action      string `json:"action"`
	Actor       string `json:"actor"`
	BeforeState string `json:"before_state,omitempty"`
	AfterState  string `json:"after_state,omitempty"`
	ReasonCode  string `json:"reason_code,omitempty"`
	Reference   string `json:"reference,omitempty"`
}

type auditPage struct {
	Entries   []auditEntry `json:"entries"`
	NextAfter string       `json:"next_after,omitempty"`
}

// idArg parses flags, then the one tenant id, which may come before or after
// the flags.
func (c *cmd) idArg(fs *flag.FlagSet, name string, args []string) (id string, rc int, ok bool) {
	rest := args
	for {
		if rc, ok := c.parseFlags(fs, rest); !ok {
			return "", rc, false
		}
		if fs.NArg() == 0 {
			break
		}
		if id != "" {
			return "", c.fail(usagef("%s takes one tenant id", name)), false
		}
		id, rest = fs.Arg(0), fs.Args()[1:]
	}
	if id == "" {
		return "", c.fail(usagef("%s needs a tenant id: nava-operator %s <id>", name, name)), false
	}
	if uuid.Validate(id) != nil {
		return "", c.fail(usagef("the tenant id must be a UUID")), false
	}
	return strings.ToLower(id), 0, true
}

// checkReason checks --reason and --reference before anything is sent.
func (c *cmd) checkReason(reason, reference string, allowed []string) error {
	if !slices.Contains(allowed, reason) {
		return usagef("--reason is required and must be one of: %s", strings.Join(allowed, ", "))
	}
	if reference != "" && !referencePattern.MatchString(reference) {
		return usagef("--reference is a ticket id: 1 to 64 of A-Z a-z 0-9 . _ / -")
	}
	return nil
}

// readTenant reads the tenant and the ETag its state change must send.
func (c *cmd) readTenant(ctx context.Context, apiBase, token, id string) (t tenantSummary, etag string, rc int, ok bool) {
	hdr, rc, ok := c.getJSONHeader(ctx, apiBase+tenantsPath+"/"+id, token, &t)
	if !ok {
		return t, "", rc, false
	}
	etag = hdr.Get("ETag")
	if etag == "" {
		etag = `"` + strconv.FormatInt(t.StateVersion, 10) + `"`
	}
	return t, etag, 0, true
}

// showTenant prints what an operator needs to see before changing a tenant.
func (c *cmd) showTenant(t tenantSummary) {
	if c.json {
		return
	}
	w := tabwriter.NewWriter(c.env.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintf(w, "tenant:\t%s\n", c.text(t.ID))
	fmt.Fprintf(w, "name:\t%s\n", c.name(t.DisplayName))
	fmt.Fprintf(w, "state:\t%s\n", c.stateCell(t))
	fmt.Fprintf(w, "domains:\t%s\n", c.domains(t.Domains))
	_ = w.Flush()
}

// tenantSuspend runs `nava-operator tenant suspend <id> --reason CODE`.
func (c *cmd) tenantSuspend(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("tenant suspend", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	f := c.commonFlags(fs)
	var (
		reason    = fs.String("reason", "", "")
		reference = fs.String("reference", "", "")
		confirm   = fs.String("confirm-domain", "", "")
	)
	id, rc, ok := c.idArg(fs, "tenant suspend", args)
	if !ok {
		return rc
	}
	if err := c.checkReason(*reason, *reference, suspendReasons()); err != nil {
		return c.fail(err)
	}
	if *f.output != "text" && *f.output != "json" {
		return c.fail(usagef("--output must be text or json"))
	}
	if *confirm == "" && !c.canPrompt() {
		return c.fail(usagef("nothing to ask on (no terminal): give --confirm-domain, one of the tenant's email domains (its id if it has none)"))
	}
	apiBase, token, rc, ok := c.session(ctx, f)
	if !ok {
		return rc
	}
	t, etag, rc, ok := c.readTenant(ctx, apiBase, token, id)
	if !ok {
		return rc
	}
	switch t.State {
	case "suspended":
		if !c.json {
			fmt.Fprintf(c.env.Stdout, "Tenant %s is already suspended; nothing to do.\n", c.text(id))
		}
		return c.result(ExitOK, map[string]any{"result": "already_suspended", "tenant_id": id, "state": t.State, "state_version": t.StateVersion})
	case "active":
	case "abandoned":
		return c.refuseAbandoned()
	default:
		fmt.Fprintf(c.env.Stderr, "nava-operator: the tenant is %s, not active: it cannot be suspended until it is set up.\n", c.text(t.State))
		return c.result(ExitRefused, map[string]any{"result": "refused", "code": "tenant_provisioning"})
	}
	c.showTenant(t)
	domain := strings.TrimSpace(*confirm)
	if *confirm == "" {
		question := "Type one of the tenant's email domains to confirm the suspension: "
		if len(t.Domains) == 0 {
			question = "This tenant has no email domain. Type its tenant id to confirm the suspension: "
		}
		fmt.Fprint(c.env.Stderr, question)
		line, err := readLineCtx(ctx, c.env.Stdin)
		if err != nil {
			return c.failOrInterrupt(ctx, usagef("no answer"))
		}
		domain = strings.TrimSpace(line)
	}
	return c.putState(ctx, apiBase, token, id, etag, stateRequest{State: "suspended", ConfirmDomain: domain, ReasonCode: *reason, Reference: *reference}, "suspended")
}

// tenantReactivate runs `nava-operator tenant reactivate <id> --reason CODE`.
func (c *cmd) tenantReactivate(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("tenant reactivate", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	f := c.commonFlags(fs)
	var (
		reason    = fs.String("reason", "", "")
		reference = fs.String("reference", "", "")
		yes       = fs.Bool("yes", false, "")
	)
	id, rc, ok := c.idArg(fs, "tenant reactivate", args)
	if !ok {
		return rc
	}
	if err := c.checkReason(*reason, *reference, reactivateReasons()); err != nil {
		return c.fail(err)
	}
	if *f.output != "text" && *f.output != "json" {
		return c.fail(usagef("--output must be text or json"))
	}
	if !*yes && !c.canPrompt() {
		return c.fail(usagef("nothing to ask on (no terminal): give --yes to reactivate"))
	}
	apiBase, token, rc, ok := c.session(ctx, f)
	if !ok {
		return rc
	}
	t, etag, rc, ok := c.readTenant(ctx, apiBase, token, id)
	if !ok {
		return rc
	}
	switch t.State {
	case "active":
		if !c.json {
			fmt.Fprintf(c.env.Stdout, "Tenant %s is already active; nothing to do.\n", c.text(id))
		}
		return c.result(ExitOK, map[string]any{"result": "already_active", "tenant_id": id, "state": t.State, "state_version": t.StateVersion})
	case "suspended":
	case "abandoned":
		return c.refuseAbandoned()
	default:
		fmt.Fprintf(c.env.Stderr, "nava-operator: the tenant is %s, not suspended.\n", c.text(t.State))
		return c.result(ExitRefused, map[string]any{"result": "refused", "code": "tenant_provisioning"})
	}
	c.showTenant(t)
	if !c.json {
		fmt.Fprintln(c.env.Stdout, reactivateWarning)
	}
	if !*yes {
		fmt.Fprint(c.env.Stderr, "Reactivate this tenant? (yes/no): ")
		line, err := readLineCtx(ctx, c.env.Stdin)
		if err != nil {
			return c.failOrInterrupt(ctx, usagef("no answer"))
		}
		if a := strings.ToLower(strings.TrimSpace(line)); a != "y" && a != "yes" {
			fmt.Fprintln(c.env.Stderr, "Not reactivated: the answer was not yes.")
			return c.result(ExitRefused, map[string]any{"result": "declined"})
		}
	}
	return c.putState(ctx, apiBase, token, id, etag, stateRequest{State: "active", ReasonCode: *reason, Reference: *reference}, "reactivated")
}

// putState sends the change with the ETag it read, and reports the answer.
func (c *cmd) putState(ctx context.Context, apiBase, token, id, etag string, req stateRequest, word string) int {
	body, err := json.Marshal(req)
	if err != nil {
		return c.fail(usagef("cannot encode the request"))
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPut, apiBase+tenantsPath+"/"+id+"/state", bytes.NewReader(body))
	if err != nil {
		return c.fail(usagef("--api-url is not usable"))
	}
	hr.Header.Set("Authorization", "Bearer "+token)
	hr.Header.Set("If-Match", etag)
	return c.sendChange(hr, id, word, "The change may or may not have been applied. Check it with: nava-operator tenant history "+id, c.explainState)
}

// sendChange sends a request that changes tenant id and reports the answer,
// a tenantState: word names the change in the result, unsure is what to do
// when it is not known whether the change happened, and explain words a
// refusal.
func (c *cmd) sendChange(hr *http.Request, id, word, unsure string, explain func(status int, p *problem, jsonBody bool, id string) string) int {
	hr.Header.Set("Content-Type", "application/json")
	hr.Header.Set("Accept", "application/json, application/problem+json")
	status, _, rb, err := c.do(hr)
	if errors.Is(err, errRedirect) {
		fmt.Fprintf(c.env.Stderr, "nava-operator: %s\n", err)
		return c.result(ExitRefused, map[string]any{"result": "redirect_refused"})
	}
	if err != nil {
		fmt.Fprintf(c.env.Stderr, "nava-operator: cannot reach the operator API: %s\n%s\n", err, unsure)
		return c.result(ExitRetry, map[string]any{"result": "network_error"})
	}
	if status == http.StatusOK {
		var s tenantState
		if json.Unmarshal(rb, &s) != nil || uuid.Validate(s.ID) != nil {
			fmt.Fprintf(c.env.Stderr, "nava-operator: the API answered 200 with an unreadable body.\n%s\n", unsure)
			return c.result(ExitRetry, map[string]any{"result": "unreadable_response"})
		}
		s.ID, s.State = c.clean(s.ID), c.clean(s.State)
		if c.json {
			return c.result(ExitOK, map[string]any{"result": word, "tenant_id": s.ID, "state": s.State, "state_version": s.StateVersion})
		}
		fmt.Fprintf(c.env.Stdout, "Tenant %s %s (state version %d).\n", s.ID, word, s.StateVersion)
		return ExitOK
	}
	var p problem
	jsonBody := json.Unmarshal(rb, &p) == nil
	if !jsonBody {
		p = problem{}
	}
	exit := ExitRefused
	if (status >= 500 && status != http.StatusNotImplemented) || status == http.StatusTooManyRequests {
		exit = ExitRetry
	}
	msg := explain(status, &p, jsonBody, id)
	fmt.Fprintf(c.env.Stderr, "nava-operator: %s\n", msg)
	if exit == ExitRetry {
		fmt.Fprintln(c.env.Stderr, unsure)
	}
	out := map[string]any{"result": "refused", "http_status": status, "code": c.clean(p.Code), "title": c.clean(p.Title)}
	if exit == ExitRetry {
		out["result"] = "retry"
	}
	return c.result(exit, out)
}

// explainState adds the state route's own hints to explain.
func (c *cmd) explainState(status int, p *problem, jsonBody bool, id string) string {
	s := c.explain(status, p, jsonBody)
	switch p.Code {
	case "version_conflict":
		s += "\n  Someone else changed this tenant since it was read. Look at it with: nava-operator tenant show " + id + ", then decide again."
	case "tenant_provisioning":
		s += "\n  The tenant is still being set up (state provisioning); its state cannot be changed yet."
	case "tenant_abandoned":
		s += "\n  " + abandonedHint
	case "invalid_tenant_state_change":
		for _, e := range p.Errors {
			if e.Pointer == "/confirm_domain" {
				s += "\n  The typed domain is not one of this tenant's email domains (its id, if it has none). Nothing was changed."
			}
		}
	}
	if status == http.StatusNotFound {
		s += "\n  No tenant has this id."
	}
	return s
}

// tenantHistory runs `nava-operator tenant history <id>`.
func (c *cmd) tenantHistory(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("tenant history", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	f := c.commonFlags(fs)
	var (
		limit = fs.Int("limit", 0, "")
		all   = fs.Bool("all", false, "")
	)
	id, rc, ok := c.idArg(fs, "tenant history", args)
	if !ok {
		return rc
	}
	limitSet := false
	fs.Visit(func(fl *flag.Flag) { limitSet = limitSet || fl.Name == "limit" })
	if limitSet && (*limit < 1 || *limit > 200) {
		return c.fail(usagef("--limit must be from 1 to 200"))
	}
	apiBase, token, rc, ok := c.session(ctx, f)
	if !ok {
		return rc
	}
	var out auditPage
	after := ""
	for page := 0; ; page++ {
		if page >= maxPages {
			return c.refusedText("the server kept sending pages; stopped", "too_many_pages")
		}
		q := url.Values{}
		if limitSet {
			q.Set("limit", strconv.Itoa(*limit))
		}
		if after != "" {
			q.Set("after", after)
		}
		var p auditPage
		if rc, ok := c.getJSON(ctx, apiBase+tenantsPath+"/"+id+"/audit"+queryString(q), token, &p); !ok {
			return rc
		}
		out.Entries = append(out.Entries, p.Entries...)
		out.NextAfter = p.NextAfter
		if !*all || p.NextAfter == "" {
			break
		}
		if uuid.Validate(p.NextAfter) != nil {
			return c.refusedText("the server sent a next page marker that is not an id", "bad_response")
		}
		after = p.NextAfter
	}
	if out.Entries == nil {
		out.Entries = []auditEntry{}
	}
	if *all {
		out.NextAfter = ""
	}
	for i := range out.Entries {
		e := &out.Entries[i]
		e.ID, e.OccurredAt, e.Action, e.Actor = c.text(e.ID), c.text(e.OccurredAt), c.text(e.Action), c.text(e.Actor)
		e.BeforeState, e.AfterState, e.ReasonCode, e.Reference = c.text(e.BeforeState), c.text(e.AfterState), c.text(e.ReasonCode), c.text(e.Reference)
	}
	if c.json {
		b, _ := json.Marshal(out)
		fmt.Fprintln(c.env.Stdout, string(b))
		return ExitOK
	}
	if len(out.Entries) == 0 {
		fmt.Fprintln(c.env.Stdout, "No history.")
		return ExitOK
	}
	w := tabwriter.NewWriter(c.env.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "WHEN\tACTION\tBY\tCHANGE\tREASON\tREFERENCE")
	for _, e := range out.Entries {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\n", c.date(e.OccurredAt), e.Action, e.Actor, change(e), dash(e.ReasonCode), dash(e.Reference))
	}
	_ = w.Flush()
	if out.NextAfter != "" {
		fmt.Fprintf(c.env.Stderr, "More entries follow. Use --all, or --limit with a larger number.\n")
	}
	return ExitOK
}

// change is "before -> after", or "-> after" for a first state.
func change(e auditEntry) string {
	switch {
	case e.BeforeState != "" && e.AfterState != "":
		return e.BeforeState + " -> " + e.AfterState
	case e.AfterState != "":
		return "-> " + e.AfterState
	}
	return "-"
}

func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
