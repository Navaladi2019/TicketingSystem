package config

// Secrets locates the files of the secret store (ADR-023 D3, D7). nava-core
// starts without them, but then refuses writes that need them. It holds no
// private key.
type Secrets struct {
	// The public key files: what nava-core locks secrets with, one per pair.
	InboundPublicFile  string // NAVA_SECRETS_INBOUND_PUBLIC_FILE
	OutboundPublicFile string // NAVA_SECRETS_OUTBOUND_PUBLIC_FILE
	// FingerprintPepperFile is NAVA_INBOUND_FINGERPRINT_PEPPER_FILE: a file
	// with at least 32 secret bytes, after one trailing newline is removed.
	FingerprintPepperFile string
}
