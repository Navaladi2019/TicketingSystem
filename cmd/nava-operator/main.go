// Command nava-operator is the operator's command-line tool. It talks to the
// network (the onboarding API and Keycloak sign-in), which is why it is not
// part of cmd/nava, the offline tool. See internal/operatorcli.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"github.com/Navaladi2019/TicketingSystem/internal/operatorcli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	env, done, err := operatorcli.OSEnv(ctx)
	if err != nil {
		stop()
		fmt.Fprintf(os.Stderr, "nava-operator: %v\n", err)
		os.Exit(operatorcli.ExitRetry)
	}
	code := operatorcli.Run(ctx, os.Args[1:], env)
	done()
	stop()
	os.Exit(code)
}
