package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"slices"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

const twoPersonOffUsage = `usage: nava-onboard two-person-off --tenant UUID --reason "TEXT" [--operator SUBJECT]`

// parseTwoPersonOff reads the command line of two-person-off.
func parseTwoPersonOff(args []string) (o onboard.TwoPersonOff, operator string, err error) {
	fs := flag.NewFlagSet("two-person-off", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	tenant := fs.String("tenant", "", "the tenant's id")
	fs.StringVar(&o.Reason, "reason", "", "why the rule is turned off")
	fs.StringVar(&operator, "operator", "", "the operator's subject, one of the configured operators")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 || o.Reason == "" {
		return o, "", errors.New(twoPersonOffUsage)
	}
	if o.Tenant, err = uuid.Parse(*tenant); err != nil || o.Tenant == uuid.Nil {
		return o, "", fmt.Errorf("%q is not a tenant id; %s", *tenant, twoPersonOffUsage)
	}
	return o, operator, nil
}

// chooseOperator names the operator of the audit entry: one of the configured
// operators' subjects, the only one when there is one.
func chooseOperator(configured []string, named string) (identity.Operator, error) {
	switch {
	case named == "" && len(configured) == 1:
		return identity.Operator{PrincipalID: configured[0]}, nil
	case named == "":
		return identity.Operator{}, fmt.Errorf("%d operators are configured, so --operator is required", len(configured))
	case !slices.Contains(configured, named):
		return identity.Operator{}, errors.New("--operator is not a configured operator")
	}
	return identity.Operator{PrincipalID: named}, nil
}

// twoPersonOff is `nava-onboard two-person-off` (ADR-012-A1 A1-12, OQ1): it
// turns the two-person rule off for a tenant with one admin, with a platform
// audit entry naming the operator and the reason. It needs the two database
// URLs of the service and no Keycloak call.
func twoPersonOff(ctx context.Context, lookup config.LookupFunc, stdout io.Writer, args []string) error {
	o, named, err := parseTwoPersonOff(args)
	if err != nil {
		return err
	}
	cfg, err := config.LoadOnboard(lookup)
	if err != nil {
		return err
	}
	subjects := make([]string, len(cfg.Operators))
	for i, op := range cfg.Operators {
		subjects[i] = op.Subject
	}
	if o.Operator, err = chooseOperator(subjects, named); err != nil {
		return err
	}
	tel, err := telemetry.New(ctx, cfg.Telemetry)
	if err != nil {
		return err
	}
	defer func() {
		flushCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), cfg.Telemetry.ShutdownTimeout)
		defer cancel()
		_ = tel.Shutdown(flushCtx)
	}()
	appPool, err := newPool(ctx, tel, cfg.DatabaseURL, "NAVA_DATABASE_URL", 1)
	if err != nil {
		return err
	}
	defer appPool.Close()
	onboardPool, err := newPool(ctx, tel, cfg.OnboardDatabaseURL, "NAVA_ONBOARD_DATABASE_URL", 1)
	if err != nil {
		return err
	}
	defer onboardPool.Close()
	if err := onboard.DisableTwoPerson(ctx, appPool, onboardPool, o); err != nil {
		return err
	}
	_, err = fmt.Fprintf(stdout, "two-person rule is off for tenant %s\n", o.Tenant)
	return err
}
