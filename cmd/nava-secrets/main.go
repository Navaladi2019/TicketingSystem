// Command nava-secrets rotates the key pairs of the secret store (ADR-023 D11
// to D14). An operator runs it by hand, connected as nava_rekey, which reaches
// the wraps of every tenant but never an encrypted value:
//
//	nava-secrets keygen --pair P --public-out F --private-out F --holder NAME --holder NAME
//	nava-secrets rekey  --pair P --to PUBLICFILE --expect KEKID
//	nava-secrets drop   --pair P --old KEKID --target KEKID
//	nava-secrets status --expect KEKID [--expect KEKID] [--by-tenant]
//
// NAVA_SECRETS_DATABASE_URL is the database, and NAVA_SECRETS_PRIVATE_FILE the
// private keys of the pair being rotated (rekey only). Each run logs one JSON
// line, and one more per secret it skipped, with ids and counts only. Every
// command can be stopped at any point and run again.
//
// Exit codes: 0 done; 1 error; 2 refused input; 3 finished, but secrets were
// skipped, so run it again; 4 status has a finding.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := run(ctx, os.Args[1:], os.LookupEnv, os.Stdout)
	stop()
	os.Exit(code)
}
