package operatorcli

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// abandonReasons are the reason codes of ADR-018 D2.
func abandonReasons() []string {
	return []string{"wrong_details", "customer_withdrew", "duplicate", "other"}
}

const (
	abandonWarning = "Cancelling this setup cannot be undone. It removes what the setup made in Keycloak, the accounts of people who signed in included, and frees the email domains."
	abandonedHint  = "The tenant's setup was cancelled, which is final. Set the customer up again with: nava-operator tenant create"
	abandonAgain   = "Repeating a cancel is safe: run the same command again."
)

// abandonRequest mirrors AbandonTenantRequest in api/paths/operator.yaml.
type abandonRequest struct {
	ConfirmDomain string `json:"confirm_domain"`
	ReasonCode    string `json:"reason_code"`
	Reference     string `json:"reference,omitempty"`
}

// tenantAbandon runs `nava-operator tenant abandon <id> --reason CODE`: it
// cancels a setup that failed halfway (ADR-018). On a tenant that is already
// cancelled it asks nothing and repeats the cancel, which finishes one that
// stopped.
func (c *cmd) tenantAbandon(ctx context.Context, args []string) int {
	fs := flag.NewFlagSet("tenant abandon", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	f := c.commonFlags(fs)
	var (
		reason    = fs.String("reason", "", "")
		reference = fs.String("reference", "", "")
		confirm   = fs.String("confirm-domain", "", "")
	)
	id, rc, ok := c.idArg(fs, "tenant abandon", args)
	if !ok {
		return rc
	}
	if err := c.checkReason(*reason, *reference, abandonReasons()); err != nil {
		return c.fail(err)
	}
	apiBase, token, rc, ok := c.session(ctx, f)
	if !ok {
		return rc
	}
	t, _, rc, ok := c.readTenant(ctx, apiBase, token, id)
	if !ok {
		return rc
	}
	domain := strings.TrimSpace(*confirm)
	switch t.State {
	case "abandoned":
		// The server does not compare it on a repeat, but wants one.
		domain = id
	case "provisioning":
		c.showTenant(t)
		if !c.json {
			fmt.Fprintln(c.env.Stdout, abandonWarning)
		}
		if domain == "" {
			if !c.canPrompt() {
				return c.fail(usagef("nothing to ask on (no terminal): give --confirm-domain, one of the tenant's email domains"))
			}
			fmt.Fprint(c.env.Stderr, "Type one of the tenant's email domains to confirm the cancel: ")
			line, err := readLineCtx(ctx, c.env.Stdin)
			if domain = strings.TrimSpace(line); err != nil || domain == "" {
				return c.failOrInterrupt(ctx, usagef("no answer"))
			}
		}
	default:
		fmt.Fprintf(c.env.Stderr, "nava-operator: the tenant is %s: its setup finished, so it is live and cannot be cancelled.\n", c.text(t.State))
		return c.result(ExitRefused, map[string]any{"result": "refused", "code": "tenant_not_abandonable"})
	}

	body, err := json.Marshal(abandonRequest{ConfirmDomain: domain, ReasonCode: *reason, Reference: *reference})
	if err != nil {
		return c.fail(usagef("cannot encode the request"))
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, apiBase+tenantsPath+"/"+id+"/abandon", bytes.NewReader(body))
	if err != nil {
		return c.fail(usagef("--api-url is not usable"))
	}
	hr.Header.Set("Authorization", "Bearer "+token)
	return c.sendChange(hr, id, "cancelled", abandonAgain, c.explainAbandon)
}

// explainAbandon adds the cancel's own hints to explain.
func (c *cmd) explainAbandon(status int, p *problem, jsonBody bool, _ string) string {
	s := c.explain(status, p, jsonBody)
	switch p.Code {
	case "abandon_incomplete":
		s += "\n  The setup is cancelled, but its clean-up did not finish and the email domains are still reserved."
	case "tenant_busy":
		s += "\n  Wait until that setup or cancel has ended, then run the same command again."
	case "abandon_conflict":
		s += "\n  Something outside this tenant is tied to it in Keycloak, and a person must remove that tie. See \"Clearing an abandon_conflict\" in docs/operator/onboarding.md, then run the same command again."
	case "tenant_not_abandonable":
		s += "\n  The customer is live; only a setup that never finished can be cancelled."
	case "invalid_abandon_request":
		for _, e := range p.Errors {
			if e.Pointer == "/confirm_domain" {
				s += "\n  The typed domain is not one of this tenant's email domains. Nothing was changed."
			}
		}
	}
	if status == http.StatusNotFound {
		s += "\n  No tenant has this id."
	}
	return s
}

// refuseAbandoned refuses a state change of a cancelled tenant.
func (c *cmd) refuseAbandoned() int {
	fmt.Fprintf(c.env.Stderr, "nava-operator: %s\n", abandonedHint)
	return c.result(ExitRefused, map[string]any{"result": "refused", "code": "tenant_abandoned"})
}
