package operatorcli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"
	"unicode"

	"github.com/google/uuid"
)

// maxPages bounds `tenant list --all`, so a server that never ends its pages
// cannot keep the command running for ever.
const maxPages = 10000

// tenantSummary mirrors TenantSummary in api/paths/operator.yaml. The JSON
// output marshals it back unchanged.
type tenantSummary struct {
	ID           string   `json:"id"`
	DisplayName  *string  `json:"display_name"`
	State        string   `json:"state"`
	StateVersion int64    `json:"state_version"`
	Domains      []string `json:"domains"`
	// CleanupPending: the setup was cancelled and the cancel must be repeated.
	CleanupPending bool   `json:"cleanup_pending"`
	CreatedAt      string `json:"created_at"`
}

type tenantPage struct {
	Tenants   []tenantSummary `json:"tenants"`
	NextAfter string          `json:"next_after,omitempty"`
}

// common holds the flags every read command takes.
type common struct {
	apiURL, issuerURL, username, output *string
	verbose                             *bool
}

func (c *cmd) commonFlags(fs *flag.FlagSet) common {
	return common{
		apiURL:    fs.String("api-url", "", ""),
		issuerURL: fs.String("issuer-url", "", ""),
		username:  fs.String("username", "", ""),
		output:    fs.String("output", "text", ""),
		verbose:   fs.Bool("verbose", false, ""),
	}
}

func (c *cmd) parseFlags(fs *flag.FlagSet, args []string) (int, bool) {
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			fmt.Fprint(c.env.Stderr, usageText)
			return ExitOK, false
		}
		return c.fail(usagef("invalid flag or value (see --help)")), false
	}
	return 0, true
}

// session validates the common flags, signs in and returns the API base and
// the token.
func (c *cmd) session(ctx context.Context, f common) (apiBase, token string, code int, ok bool) {
	switch *f.output {
	case "text":
	case "json":
		c.json = true
	default:
		return "", "", c.fail(usagef("--output must be text or json")), false
	}
	c.verbose = *f.verbose
	apiBase, err := c.baseURL("--api-url", *f.apiURL, apiURLEnv)
	if err != nil {
		return "", "", c.fail(err), false
	}
	token = c.env.Getenv(tokenEnv)
	c.secrets = append(c.secrets, token, c.env.Getenv(passwordEnv))
	if token != "" {
		return apiBase, token, 0, true
	}
	issuer, err := c.baseURL("--issuer-url", *f.issuerURL, issuerURLEnv)
	if err != nil {
		return "", "", c.fail(err), false
	}
	rc, tok, err := c.signIn(ctx, issuer, *f.username)
	if err != nil {
		return "", "", c.failOrInterrupt(ctx, err), false
	}
	if rc != ExitOK {
		return "", "", rc, false
	}
	c.secrets = append(c.secrets, tok)
	return apiBase, tok, 0, true
}

// tenantList runs `nava-operator tenant list`.
func (c *cmd) tenantList(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("tenant list", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	f := c.commonFlags(fs)
	var (
		state  = fs.String("state", "", "")
		domain = fs.String("domain", "", "")
		limit  = fs.Int("limit", 0, "")
		all    = fs.Bool("all", false, "")
	)
	if rc, ok := c.parseFlags(fs, args); !ok {
		return rc
	}
	if fs.NArg() > 0 {
		return c.fail(usagef("unexpected argument (flags look like --name value)"))
	}
	switch *state {
	case "", "provisioning", "active", "suspended", "abandoned":
	default:
		return c.fail(usagef("--state must be provisioning, active, suspended or abandoned"))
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

	var out tenantPage
	after := ""
	for page := 0; ; page++ {
		if page >= maxPages {
			return c.refusedText("the server kept sending pages; stopped", "too_many_pages")
		}
		q := url.Values{}
		if *state != "" {
			q.Set("state", *state)
		}
		if *domain != "" {
			q.Set("domain", *domain)
		}
		if limitSet {
			q.Set("limit", strconv.Itoa(*limit))
		}
		if after != "" {
			q.Set("after", after)
		}
		var p tenantPage
		if rc, ok := c.getJSON(ctx, apiBase+tenantsPath+queryString(q), token, &p); !ok {
			return rc
		}
		out.Tenants = append(out.Tenants, p.Tenants...)
		out.NextAfter = p.NextAfter
		if !*all || p.NextAfter == "" {
			break
		}
		if uuid.Validate(p.NextAfter) != nil {
			return c.refusedText("the server sent a next page marker that is not an id", "bad_response")
		}
		after = p.NextAfter
	}
	if out.Tenants == nil {
		out.Tenants = []tenantSummary{}
	}
	if *all {
		out.NextAfter = ""
	}
	if c.json {
		b, _ := json.Marshal(out)
		fmt.Fprintln(c.env.Stdout, string(b))
		return ExitOK
	}
	c.printTable(out.Tenants)
	if out.NextAfter != "" {
		fmt.Fprintf(c.env.Stderr, "More tenants follow. Use --all, or --limit with a larger number.\n")
	}
	return ExitOK
}

// tenantShow runs `nava-operator tenant show <id>`.
func (c *cmd) tenantShow(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("tenant show", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	f := c.commonFlags(fs)
	// Flags may come before or after the id: parse until the arguments end.
	var id string
	rest := args
	for {
		if rc, ok := c.parseFlags(fs, rest); !ok {
			return rc
		}
		if fs.NArg() == 0 {
			break
		}
		if id != "" {
			return c.fail(usagef("tenant show takes one tenant id"))
		}
		id, rest = fs.Arg(0), fs.Args()[1:]
	}
	if id == "" {
		return c.fail(usagef("tenant show needs a tenant id: nava-operator tenant show <id>"))
	}
	if uuid.Validate(id) != nil {
		return c.fail(usagef("the tenant id must be a UUID"))
	}
	apiBase, token, rc, ok := c.session(ctx, f)
	if !ok {
		return rc
	}
	var t tenantSummary
	if rc, ok := c.getJSON(ctx, apiBase+tenantsPath+"/"+id, token, &t); !ok {
		return rc
	}
	if c.json {
		b, _ := json.Marshal(t)
		fmt.Fprintln(c.env.Stdout, string(b))
		return ExitOK
	}
	w := tabwriter.NewWriter(c.env.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintf(w, "id:\t%s\n", c.text(t.ID))
	fmt.Fprintf(w, "name:\t%s\n", c.name(t.DisplayName))
	fmt.Fprintf(w, "state:\t%s\n", c.stateCell(t))
	fmt.Fprintf(w, "state version:\t%d\n", t.StateVersion)
	fmt.Fprintf(w, "domains:\t%s\n", c.domains(t.Domains))
	fmt.Fprintf(w, "created:\t%s\n", c.text(t.CreatedAt))
	_ = w.Flush()
	return ExitOK
}

func queryString(q url.Values) string {
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}

// getJSON sends one authenticated GET and decodes a 200 body into v. On
// anything else it prints the reason and returns the exit code with ok false.
func (c *cmd) getJSON(ctx context.Context, target, token string, v any) (int, bool) {
	_, rc, ok := c.getJSONHeader(ctx, target, token, v)
	return rc, ok
}

// getJSONHeader is getJSON that also returns the response headers of a 200.
func (c *cmd) getJSONHeader(ctx context.Context, target, token string, v any) (http.Header, int, bool) {
	hr, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, c.fail(usagef("--api-url is not usable")), false
	}
	hr.Header.Set("Authorization", "Bearer "+token)
	hr.Header.Set("Accept", "application/json, application/problem+json")
	status, hdr, rb, err := c.do(hr)
	if errors.Is(err, errRedirect) {
		fmt.Fprintf(c.env.Stderr, "nava-operator: %s\n", err)
		return nil, c.result(ExitRefused, map[string]any{"result": "redirect_refused"}), false
	}
	if err != nil {
		fmt.Fprintf(c.env.Stderr, "nava-operator: cannot reach the operator API: %s\nThis is a read; run it again.\n", err)
		return nil, c.result(ExitRetry, map[string]any{"result": "network_error"}), false
	}
	if status == http.StatusOK {
		if json.Unmarshal(rb, v) != nil {
			fmt.Fprintln(c.env.Stderr, "nava-operator: the API answered 200 with an unreadable body. Run it again.")
			return nil, c.result(ExitRetry, map[string]any{"result": "unreadable_response"}), false
		}
		return hdr, 0, true
	}
	var p problem
	jsonBody := json.Unmarshal(rb, &p) == nil
	if !jsonBody {
		p = problem{}
	}
	exit := ExitRefused
	// 501 is the wrong address (nava-core), not a fault to retry.
	if (status >= 500 && status != http.StatusNotImplemented) || status == http.StatusTooManyRequests {
		exit = ExitRetry
	}
	msg := c.explainRead(status, &p, jsonBody)
	if status == http.StatusTooManyRequests {
		if ra := c.clean(hdr.Get("Retry-After")); ra != "" {
			msg += "\n  Retry-After: " + ra
		}
	}
	fmt.Fprintf(c.env.Stderr, "nava-operator: %s\n", msg)
	if exit == ExitRetry {
		fmt.Fprintln(c.env.Stderr, "This is a read; run it again.")
	}
	out := map[string]any{"result": "refused", "http_status": status, "code": c.clean(p.Code), "title": c.clean(p.Title)}
	if exit == ExitRetry {
		out["result"] = "retry"
	}
	return nil, c.result(exit, out), false
}

// explainRead adds the read routes' own hints to explain.
func (c *cmd) explainRead(status int, p *problem, jsonBody bool) string {
	s := c.explain(status, p, jsonBody)
	switch {
	case p.Code == "invalid_cursor":
		s += "\n  The page marker names no tenant."
	case status == http.StatusNotFound:
		s += "\n  No tenant has this id."
	}
	return s
}

func (c *cmd) refusedText(msg, result string) int {
	fmt.Fprintf(c.env.Stderr, "nava-operator: %s\n", msg)
	return c.result(ExitRefused, map[string]any{"result": result})
}

func (c *cmd) now() time.Time {
	if c.env.Now != nil {
		return c.env.Now()
	}
	return time.Now()
}

func (c *cmd) printTable(ts []tenantSummary) {
	if len(ts) == 0 {
		fmt.Fprintln(c.env.Stdout, "No tenants.")
		return
	}
	w := tabwriter.NewWriter(c.env.Stdout, 0, 2, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tNAME\tSTATE\tDOMAINS\tCREATED")
	for _, t := range ts {
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", c.text(t.ID), c.name(t.DisplayName), c.stateCell(t), c.domains(t.Domains), c.date(t.CreatedAt))
	}
	_ = w.Flush()
}

// text strips control characters and hides secrets in a value the server sent.
// A tenant's admin sets the name, so it may carry terminal escape sequences.
func (c *cmd) text(s string) string {
	return c.clean(stripControl(s))
}

func (c *cmd) name(n *string) string {
	if n == nil || *n == "" {
		return "-"
	}
	return c.text(*n)
}

func (c *cmd) domains(ds []string) string {
	if len(ds) == 0 {
		return "-"
	}
	out := make([]string, len(ds))
	for i, d := range ds {
		out[i] = c.text(d)
	}
	return strings.Join(out, ",")
}

func (c *cmd) date(s string) string {
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC().Format("2006-01-02 15:04")
	}
	return c.text(s)
}

// stateCell is the state, with the age of a tenant whose setup is not finished
// and a note on a cancelled one whose clean-up is not.
func (c *cmd) stateCell(t tenantSummary) string {
	st := c.text(t.State)
	if t.State == "abandoned" && t.CleanupPending {
		return st + " (clean-up pending)"
	}
	if t.State != "provisioning" {
		return st
	}
	created, err := time.Parse(time.RFC3339Nano, t.CreatedAt)
	if err != nil {
		return st
	}
	return st + " (" + age(c.now().Sub(created)) + ")"
}

func age(d time.Duration) string {
	switch {
	case d < time.Minute:
		return "under 1m"
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	case d < 48*time.Hour:
		return fmt.Sprintf("%dh", int(d/time.Hour))
	}
	return fmt.Sprintf("%dd", int(d/(24*time.Hour)))
}

// stripControl removes every control, format and line-separator character:
// the ones a terminal could act on.
func stripControl(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || r == '\u2028' || r == '\u2029' {
			return -1
		}
		return r
	}, s)
}
