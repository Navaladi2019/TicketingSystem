package main

import (
	"bytes"
	"context"
	"fmt"
	"os"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/idempotency"
	"github.com/Navaladi2019/TicketingSystem/internal/secret"
)

// secrets is what nava-core holds of the secret store: it can lock secrets, not
// unlock them (ADR-023 D3).
type secrets struct {
	sealingKeys []secret.PublicKey // at most one per pair
	pepper      []byte             // nil without a pepper file
}

// loadSecrets reads the configured files. A file that is set but unusable is an
// error that names its setting and nothing of its content.
func loadSecrets(cfg config.Secrets) (secrets, error) {
	var s secrets
	for _, f := range []struct {
		setting, path string
		pair          secret.Pair
	}{
		{"NAVA_SECRETS_INBOUND_PUBLIC_FILE", cfg.InboundPublicFile, secret.PairInbound},
		{"NAVA_SECRETS_OUTBOUND_PUBLIC_FILE", cfg.OutboundPublicFile, secret.PairOutbound},
	} {
		if f.path == "" {
			continue
		}
		key, err := secret.ReadPublicFile(f.path, f.pair)
		if err != nil {
			return secrets{}, fmt.Errorf("config: %s: %w", f.setting, err)
		}
		s.sealingKeys = append(s.sealingKeys, key)
	}
	if cfg.FingerprintPepperFile != "" {
		pepper, err := readPepper(cfg.FingerprintPepperFile)
		if err != nil {
			return secrets{}, fmt.Errorf("config: NAVA_INBOUND_FINGERPRINT_PEPPER_FILE: %w", err)
		}
		s.pepper = pepper
	}
	return s, nil
}

// readPepper returns the file's bytes without one trailing newline.
func readPepper(path string) ([]byte, error) {
	b, err := os.ReadFile(path) //nolint:gosec // G304: the operator configures the path
	if err != nil {
		return nil, err // names the path
	}
	b = bytes.TrimSuffix(b, []byte("\n"))
	if len(b) < idempotency.MinPepperSize {
		return nil, fmt.Errorf("%s holds %d bytes, want at least %d", path, len(b), idempotency.MinPepperSize)
	}
	return b, nil
}

// registerSealingKeys exports a gauge that names the key of each pair, so an
// operator sees which one every replica locks with.
func registerSealingKeys(ctx context.Context, mp metric.MeterProvider, keys []secret.PublicKey) error {
	gauge, err := mp.Meter("github.com/Navaladi2019/TicketingSystem/cmd/nava-core").Int64Gauge("nava.secrets.sealing_key",
		metric.WithDescription("1 for the public key this process locks the secrets of a key pair with. No line for a pair without a key file."))
	if err != nil {
		return err
	}
	for _, k := range keys {
		gauge.Record(ctx, 1, metric.WithAttributes(attribute.String("pair", string(k.Pair())), attribute.String("kek_id", k.KEKID())))
	}
	return nil
}
