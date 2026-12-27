// Package certs creates certificate authorities, keys, signing requests and
// certificates for our servers and for Temporal (ADR-027 D2, D3). It is the
// work behind cmd/nava-certs and uses only the Go standard library.
//
// Error messages and log lines never hold a passphrase or a private key.
package certs
