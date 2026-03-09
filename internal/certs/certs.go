package certs

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha1"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/acmacalister/portless/internal/utils"
)

const (
	caValidityDays     = 3650
	serverValidityDays = 365
	expiryBufferDays   = 7
	caCommonName       = "portless Local CA"

	caKeyFile      = "ca-key.pem"
	caCertFile     = "ca.pem"
	serverKeyFile  = "server-key.pem"
	serverCertFile = "server.pem"
	hostCertsDir   = "host-certs"
)

func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func isCertValid(certPath string) bool {
	data, err := os.ReadFile(certPath)
	if err != nil {
		return false
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return false
	}
	cert, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		return false
	}
	buffer := time.Duration(expiryBufferDays) * 24 * time.Hour
	return time.Now().Add(buffer).Before(cert.NotAfter)
}

func writeKeyPEM(path string, key *ecdsa.PrivateKey) error {
	der, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return err
	}
	block := &pem.Block{Type: "EC PRIVATE KEY", Bytes: der}
	data := pem.EncodeToMemory(block)
	if err := os.WriteFile(path, data, 0600); err != nil {
		return err
	}
	utils.FixOwnership(path)
	return nil
}

func writeCertPEM(path string, der []byte) error {
	block := &pem.Block{Type: "CERTIFICATE", Bytes: der}
	data := pem.EncodeToMemory(block)
	if err := os.WriteFile(path, data, 0644); err != nil {
		return err
	}
	utils.FixOwnership(path)
	return nil
}

func generateCA(stateDir string) (certPath, keyPath string, err error) {
	keyPath = filepath.Join(stateDir, caKeyFile)
	certPath = filepath.Join(stateDir, caCertFile)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate CA key: %w", err)
	}

	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", fmt.Errorf("generate serial: %w", err)
	}

	template := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName: caCommonName,
		},
		NotBefore:             time.Now().Add(-5 * time.Minute),
		NotAfter:              time.Now().AddDate(0, 0, caValidityDays),
		KeyUsage:              x509.KeyUsageCertSign | x509.KeyUsageCRLSign,
		BasicConstraintsValid: true,
		IsCA:                  true,
		MaxPathLen:            0,
		MaxPathLenZero:        true,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		return "", "", fmt.Errorf("create CA cert: %w", err)
	}

	if err := writeKeyPEM(keyPath, key); err != nil {
		return "", "", err
	}
	if err := writeCertPEM(certPath, der); err != nil {
		return "", "", err
	}

	return certPath, keyPath, nil
}

func loadCA(stateDir string) (*x509.Certificate, *ecdsa.PrivateKey, error) {
	certData, err := os.ReadFile(filepath.Join(stateDir, caCertFile))
	if err != nil {
		return nil, nil, err
	}
	keyData, err := os.ReadFile(filepath.Join(stateDir, caKeyFile))
	if err != nil {
		return nil, nil, err
	}

	certBlock, _ := pem.Decode(certData)
	if certBlock == nil {
		return nil, nil, fmt.Errorf("failed to decode CA cert PEM")
	}
	caCert, err := x509.ParseCertificate(certBlock.Bytes)
	if err != nil {
		return nil, nil, err
	}

	keyBlock, _ := pem.Decode(keyData)
	if keyBlock == nil {
		return nil, nil, fmt.Errorf("failed to decode CA key PEM")
	}
	caKey, err := x509.ParseECPrivateKey(keyBlock.Bytes)
	if err != nil {
		return nil, nil, err
	}

	return caCert, caKey, nil
}

func generateServerCert(stateDir string) (certPath, keyPath string, err error) {
	caCert, caKey, err := loadCA(stateDir)
	if err != nil {
		return "", "", fmt.Errorf("load CA: %w", err)
	}

	keyPath = filepath.Join(stateDir, serverKeyFile)
	certPath = filepath.Join(stateDir, serverCertFile)

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate server key: %w", err)
	}

	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", fmt.Errorf("generate serial: %w", err)
	}

	template := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName: "localhost",
		},
		NotBefore: time.Now().Add(-5 * time.Minute),
		NotAfter:  time.Now().AddDate(0, 0, serverValidityDays),
		KeyUsage:  x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageServerAuth,
		},
		DNSNames: []string{"localhost", "*.localhost"},
	}

	der, err := x509.CreateCertificate(rand.Reader, template, caCert, &key.PublicKey, caKey)
	if err != nil {
		return "", "", fmt.Errorf("create server cert: %w", err)
	}

	if err := writeKeyPEM(keyPath, key); err != nil {
		return "", "", err
	}
	if err := writeCertPEM(certPath, der); err != nil {
		return "", "", err
	}

	return certPath, keyPath, nil
}

// EnsureCerts ensures both a CA and server certificate exist in the state
// directory. Generates the CA if missing. Regenerates the server cert if
// expired. Returns paths to the server cert, key, and CA cert.
func EnsureCerts(stateDir string) (certPath, keyPath, caPath string, caGenerated bool, err error) {
	caCertPath := filepath.Join(stateDir, caCertFile)
	caKeyPath := filepath.Join(stateDir, caKeyFile)
	serverCertPath := filepath.Join(stateDir, serverCertFile)
	serverKeyPath := filepath.Join(stateDir, serverKeyFile)

	if !fileExists(caCertPath) || !fileExists(caKeyPath) || !isCertValid(caCertPath) {
		if _, _, err := generateCA(stateDir); err != nil {
			return "", "", "", false, fmt.Errorf("generate CA: %w", err)
		}
		caGenerated = true
	}

	if caGenerated || !fileExists(serverCertPath) || !fileExists(serverKeyPath) || !isCertValid(serverCertPath) {
		if _, _, err := generateServerCert(stateDir); err != nil {
			return "", "", "", caGenerated, fmt.Errorf("generate server cert: %w", err)
		}
	}

	return serverCertPath, serverKeyPath, caCertPath, caGenerated, nil
}

func sanitizeHostForFilename(hostname string) string {
	result := strings.ReplaceAll(hostname, ".", "_")
	var b strings.Builder
	for _, c := range result {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-' {
			b.WriteRune(c)
		}
	}
	return b.String()
}

func generateHostCert(stateDir, hostname string) (certPath, keyPath string, err error) {
	caCert, caKey, err := loadCA(stateDir)
	if err != nil {
		return "", "", fmt.Errorf("load CA: %w", err)
	}

	hostDir := filepath.Join(stateDir, hostCertsDir)
	if err := os.MkdirAll(hostDir, 0755); err != nil {
		return "", "", err
	}
	utils.FixOwnership(hostDir)

	safeName := sanitizeHostForFilename(hostname)
	keyPath = filepath.Join(hostDir, safeName+"-key.pem")
	certPath = filepath.Join(hostDir, safeName+".pem")

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return "", "", fmt.Errorf("generate host key: %w", err)
	}

	serialNumber, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 128))
	if err != nil {
		return "", "", fmt.Errorf("generate serial: %w", err)
	}

	dnsNames := []string{hostname}
	parts := strings.Split(hostname, ".")
	if len(parts) >= 2 {
		dnsNames = append(dnsNames, "*."+strings.Join(parts[1:], "."))
	}

	template := &x509.Certificate{
		SerialNumber: serialNumber,
		Subject: pkix.Name{
			CommonName: hostname,
		},
		NotBefore: time.Now().Add(-5 * time.Minute),
		NotAfter:  time.Now().AddDate(0, 0, serverValidityDays),
		KeyUsage:  x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage: []x509.ExtKeyUsage{
			x509.ExtKeyUsageServerAuth,
		},
		DNSNames: dnsNames,
	}

	der, err := x509.CreateCertificate(rand.Reader, template, caCert, &key.PublicKey, caKey)
	if err != nil {
		return "", "", fmt.Errorf("create host cert: %w", err)
	}

	if err := writeKeyPEM(keyPath, key); err != nil {
		return "", "", err
	}
	if err := writeCertPEM(certPath, der); err != nil {
		return "", "", err
	}

	return certPath, keyPath, nil
}

// CreateSNICallback returns a tls.Config GetCertificate function that serves
// per-hostname certs for .localhost subdomains. Bare "localhost" uses the
// default cert; all subdomains get per-hostname certs generated on demand.
func CreateSNICallback(stateDir string, defaultCert, defaultKey []byte) func(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	var mu sync.Mutex
	cache := make(map[string]*tls.Certificate)

	defaultTLSCert, err := tls.X509KeyPair(defaultCert, defaultKey)
	if err != nil {
		defaultTLSCertPtr := &defaultTLSCert
		_ = defaultTLSCertPtr
	}

	return func(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
		servername := hello.ServerName

		if servername == "" || servername == "localhost" {
			return &defaultTLSCert, nil
		}

		mu.Lock()
		if cached, ok := cache[servername]; ok {
			mu.Unlock()
			return cached, nil
		}
		mu.Unlock()

		safeName := sanitizeHostForFilename(servername)
		hostDir := filepath.Join(stateDir, hostCertsDir)
		cp := filepath.Join(hostDir, safeName+".pem")
		kp := filepath.Join(hostDir, safeName+"-key.pem")

		if fileExists(cp) && fileExists(kp) && isCertValid(cp) {
			cert, err := tls.LoadX509KeyPair(cp, kp)
			if err == nil {
				mu.Lock()
				cache[servername] = &cert
				mu.Unlock()
				return &cert, nil
			}
		}

		certPath, keyPath, err := generateHostCert(stateDir, servername)
		if err != nil {
			return nil, fmt.Errorf("generate cert for %s: %w", servername, err)
		}

		cert, err := tls.LoadX509KeyPair(certPath, keyPath)
		if err != nil {
			return nil, err
		}

		mu.Lock()
		cache[servername] = &cert
		mu.Unlock()

		return &cert, nil
	}
}

// IsCATrusted checks if the portless CA is installed in the system trust store.
func IsCATrusted(stateDir string) bool {
	caCertPath := filepath.Join(stateDir, caCertFile)
	if !fileExists(caCertPath) {
		return false
	}

	switch runtime.GOOS {
	case "darwin":
		return isCATrustedMacOS(caCertPath)
	case "linux":
		return isCATrustedLinux(stateDir)
	}
	return false
}

func caCertFingerprint(certPath string) (string, error) {
	data, err := os.ReadFile(certPath)
	if err != nil {
		return "", err
	}
	block, _ := pem.Decode(data)
	if block == nil {
		return "", fmt.Errorf("failed to decode PEM")
	}
	h := sha1.Sum(block.Bytes)
	return hex.EncodeToString(h[:]), nil
}

func loginKeychainPath() string {
	out, err := exec.Command("security", "default-keychain").Output()
	if err == nil {
		s := strings.TrimSpace(string(out))
		if idx := strings.Index(s, `"`); idx >= 0 {
			if end := strings.Index(s[idx+1:], `"`); end >= 0 {
				return s[idx+1 : idx+1+end]
			}
		}
	}
	home, _ := os.UserHomeDir()
	return filepath.Join(home, "Library", "Keychains", "login.keychain-db")
}

func isCATrustedMacOS(caCertPath string) bool {
	fingerprint, err := caCertFingerprint(caCertPath)
	if err != nil {
		return false
	}

	keychains := []string{loginKeychainPath(), "/Library/Keychains/System.keychain"}
	for _, keychain := range keychains {
		out, err := exec.Command("security", "find-certificate", "-a", "-Z", keychain).Output()
		if err != nil {
			continue
		}
		if strings.Contains(strings.ToLower(string(out)), fingerprint) {
			return true
		}
	}
	return false
}

type linuxCATrustConfig struct {
	certDir       string
	updateCommand string
}

var linuxCATrustConfigs = map[string]linuxCATrustConfig{
	"debian": {certDir: "/usr/local/share/ca-certificates", updateCommand: "update-ca-certificates"},
	"arch":   {certDir: "/etc/ca-certificates/trust-source/anchors", updateCommand: "update-ca-trust"},
	"fedora": {certDir: "/etc/pki/ca-trust/source/anchors", updateCommand: "update-ca-trust"},
	"suse":   {certDir: "/etc/pki/trust/anchors", updateCommand: "update-ca-certificates"},
}

func detectLinuxDistro() string {
	data, err := os.ReadFile("/etc/os-release")
	if err == nil {
		lower := strings.ToLower(string(data))
		if strings.Contains(lower, "arch") {
			return "arch"
		}
		if strings.Contains(lower, "fedora") || strings.Contains(lower, "rhel") || strings.Contains(lower, "centos") {
			return "fedora"
		}
		if strings.Contains(lower, "suse") {
			return "suse"
		}
		if strings.Contains(lower, "debian") || strings.Contains(lower, "ubuntu") {
			return "debian"
		}
	}

	for distro, config := range linuxCATrustConfigs {
		if _, err := exec.LookPath(config.updateCommand); err == nil {
			if _, err := os.Stat(filepath.Dir(config.certDir)); err == nil {
				return distro
			}
		}
	}

	return "debian"
}

func getLinuxCATrustConfig() linuxCATrustConfig {
	return linuxCATrustConfigs[detectLinuxDistro()]
}

func isCATrustedLinux(stateDir string) bool {
	config := getLinuxCATrustConfig()
	systemCertPath := filepath.Join(config.certDir, "portless-ca.crt")
	if !fileExists(systemCertPath) {
		return false
	}

	ours, err := os.ReadFile(filepath.Join(stateDir, caCertFile))
	if err != nil {
		return false
	}
	installed, err := os.ReadFile(systemCertPath)
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(ours)) == strings.TrimSpace(string(installed))
}

// TrustCA adds the portless CA to the system trust store.
func TrustCA(stateDir string) (trusted bool, errMsg string) {
	caCertPath := filepath.Join(stateDir, caCertFile)
	if !fileExists(caCertPath) {
		return false, "CA certificate not found. Run with --https first."
	}

	switch runtime.GOOS {
	case "darwin":
		keychain := loginKeychainPath()
		cmd := exec.Command("security", "add-trusted-cert", "-r", "trustRoot", "-k", keychain, caCertPath)
		if err := cmd.Run(); err != nil {
			msg := err.Error()
			if strings.Contains(msg, "authorization") || strings.Contains(msg, "permission") {
				return false, "Permission denied. Try: sudo portless trust"
			}
			return false, msg
		}
		return true, ""

	case "linux":
		config := getLinuxCATrustConfig()
		if err := os.MkdirAll(config.certDir, 0755); err != nil {
			return false, err.Error()
		}
		src, err := os.ReadFile(caCertPath)
		if err != nil {
			return false, err.Error()
		}
		dest := filepath.Join(config.certDir, "portless-ca.crt")
		if err := os.WriteFile(dest, src, 0644); err != nil {
			return false, err.Error()
		}
		cmd := exec.Command(config.updateCommand)
		if err := cmd.Run(); err != nil {
			return false, err.Error()
		}
		return true, ""

	default:
		return false, fmt.Sprintf("Unsupported platform: %s", runtime.GOOS)
	}
}
