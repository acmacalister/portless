package certs

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnsureCerts(t *testing.T) {
	t.Run("generates CA and server certs in empty dir", func(t *testing.T) {
		tmpDir := t.TempDir()

		certPath, keyPath, caPath, caGenerated, err := EnsureCerts(tmpDir)
		require.NoError(t, err)
		assert.True(t, caGenerated)
		assert.FileExists(t, certPath)
		assert.FileExists(t, keyPath)
		assert.FileExists(t, caPath)
	})

	t.Run("CA cert is valid x509", func(t *testing.T) {
		tmpDir := t.TempDir()

		_, _, caPath, _, err := EnsureCerts(tmpDir)
		require.NoError(t, err)

		data, err := os.ReadFile(caPath)
		require.NoError(t, err)
		block, _ := pem.Decode(data)
		require.NotNil(t, block)
		cert, err := x509.ParseCertificate(block.Bytes)
		require.NoError(t, err)
		assert.True(t, cert.IsCA)
		assert.Equal(t, caCommonName, cert.Subject.CommonName)
	})

	t.Run("server cert is valid and signed by CA", func(t *testing.T) {
		tmpDir := t.TempDir()

		certPath, _, caPath, _, err := EnsureCerts(tmpDir)
		require.NoError(t, err)

		caData, err := os.ReadFile(caPath)
		require.NoError(t, err)
		caBlock, _ := pem.Decode(caData)
		caCert, err := x509.ParseCertificate(caBlock.Bytes)
		require.NoError(t, err)

		certData, err := os.ReadFile(certPath)
		require.NoError(t, err)
		certBlock, _ := pem.Decode(certData)
		serverCert, err := x509.ParseCertificate(certBlock.Bytes)
		require.NoError(t, err)

		pool := x509.NewCertPool()
		pool.AddCert(caCert)
		_, err = serverCert.Verify(x509.VerifyOptions{Roots: pool})
		require.NoError(t, err)
		assert.Contains(t, serverCert.DNSNames, "localhost")
		assert.Contains(t, serverCert.DNSNames, "*.localhost")
	})

	t.Run("idempotent - reuses existing certs", func(t *testing.T) {
		tmpDir := t.TempDir()

		_, _, _, caGenerated1, err := EnsureCerts(tmpDir)
		require.NoError(t, err)
		assert.True(t, caGenerated1)

		_, _, _, caGenerated2, err := EnsureCerts(tmpDir)
		require.NoError(t, err)
		assert.False(t, caGenerated2)
	})

	t.Run("server cert can be loaded as TLS keypair", func(t *testing.T) {
		tmpDir := t.TempDir()

		certPath, keyPath, _, _, err := EnsureCerts(tmpDir)
		require.NoError(t, err)

		_, err = tls.LoadX509KeyPair(certPath, keyPath)
		require.NoError(t, err)
	})
}

func TestCreateSNICallback(t *testing.T) {
	tmpDir := t.TempDir()
	certPath, keyPath, _, _, err := EnsureCerts(tmpDir)
	require.NoError(t, err)

	certData, err := os.ReadFile(certPath)
	require.NoError(t, err)
	keyData, err := os.ReadFile(keyPath)
	require.NoError(t, err)

	callback := CreateSNICallback(tmpDir, certData, keyData)

	t.Run("returns default cert for empty servername", func(t *testing.T) {
		cert, err := callback(&tls.ClientHelloInfo{ServerName: ""})
		require.NoError(t, err)
		assert.NotNil(t, cert)
	})

	t.Run("returns default cert for localhost", func(t *testing.T) {
		cert, err := callback(&tls.ClientHelloInfo{ServerName: "localhost"})
		require.NoError(t, err)
		assert.NotNil(t, cert)
	})

	t.Run("generates per-host cert for subdomains", func(t *testing.T) {
		cert, err := callback(&tls.ClientHelloInfo{ServerName: "myapp.localhost"})
		require.NoError(t, err)
		assert.NotNil(t, cert)

		hostCertDir := filepath.Join(tmpDir, hostCertsDir)
		assert.DirExists(t, hostCertDir)
	})

	t.Run("caches generated certs", func(t *testing.T) {
		cert1, err := callback(&tls.ClientHelloInfo{ServerName: "cached.localhost"})
		require.NoError(t, err)
		cert2, err := callback(&tls.ClientHelloInfo{ServerName: "cached.localhost"})
		require.NoError(t, err)
		assert.Equal(t, cert1, cert2)
	})
}

func TestSanitizeHostForFilename(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"myapp.localhost", "myapp_localhost"},
		{"a-b.c-d.localhost", "a-b_c-d_localhost"},
		{"UPPER.localhost", "UPPER_localhost"},
		{"special!@#.localhost", "special_localhost"},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.expected, sanitizeHostForFilename(tc.input), "sanitizeHostForFilename(%q)", tc.input)
	}
}
