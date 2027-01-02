// Command decide is the S38 kit's helper for accepting and rejecting what an
// agent proposes, until S40 builds the API for it. It calls agent.Decide, as that
// API will: the decision and the wake-up message are one transaction of nava_app.
// It isn't in cmd/ and is in no image.
//
//	decide <tenant> <suggestion> accept|reject <who decides>
//
// S38_APP_DATABASE_URL connects as nava_app. It prints "decided", or
// "suggestion_closed" if it is too late (ADR-012-A3 P10), which changes nothing.
// Exit codes: 0 for both, 1 for a fault, 2 for wrong usage.
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

var errUsage = errors.New("usage: decide <tenant> <suggestion> accept|reject <who decides>")

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	answer, err := run(ctx, os.Args[1:], os.Getenv("S38_APP_DATABASE_URL"))
	cancel()
	switch {
	case errors.Is(err, errUsage):
		fmt.Fprintln(os.Stderr, err)
		os.Exit(2)
	case err != nil:
		fmt.Fprintln(os.Stderr, "decide:", err)
		os.Exit(1)
	}
	fmt.Println(answer)
}

func run(ctx context.Context, args []string, url string) (string, error) {
	if len(args) != 4 || args[2] != "accept" && args[2] != "reject" {
		return "", errUsage
	}
	tenant, err1 := uuid.Parse(args[0])
	suggestion, err2 := uuid.Parse(args[1])
	by, err3 := uuid.Parse(args[3])
	if errors.Join(err1, err2, err3) != nil {
		return "", errUsage
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return "", errors.New("S38_APP_DATABASE_URL can't be read")
	}
	// PgBouncer shares connections between transactions.
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return "", err
	}
	defer pool.Close()
	err = tenancy.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
		return agent.Decide(ctx, tx, suggestion, args[2] == "accept", by)
	})
	if workerguard.IsRunClosed(err) {
		return "suggestion_closed", nil
	}
	return "decided", err
}
