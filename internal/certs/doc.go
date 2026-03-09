// Package certs manages TLS certificate generation and system trust store
// integration for portless.
//
// It generates a local Certificate Authority (CA) and per-hostname server
// certificates using ECDSA P-256. Certificates are stored in the portless
// state directory and regenerated when expired.
//
// The [CreateSNICallback] function returns a tls.Config GetCertificate
// callback that generates per-hostname certificates on demand for any
// .localhost subdomain, caching them in memory and on disk.
//
// Trust store integration supports macOS (Keychain) and Linux (Debian, Arch,
// Fedora, SUSE).
package certs
