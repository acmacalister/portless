package utils

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// FixOwnership restores file ownership to the original (non-root) user when
// running under sudo. It reads SUDO_UID and SUDO_GID from the environment
// and calls os.Chown on each path. No-op when not running as root.
func FixOwnership(paths ...string) {
	uidStr := os.Getenv("SUDO_UID")
	if uidStr == "" || os.Getuid() != 0 {
		return
	}
	uid, err := strconv.Atoi(uidStr)
	if err != nil {
		return
	}
	gidStr := os.Getenv("SUDO_GID")
	gid := uid
	if gidStr != "" {
		if g, err := strconv.Atoi(gidStr); err == nil {
			gid = g
		}
	}
	for _, p := range paths {
		_ = os.Chown(p, uid, gid)
	}
}

// EscapeHTML replaces HTML special characters with their entity equivalents.
func EscapeHTML(str string) string {
	str = strings.ReplaceAll(str, "&", "&amp;")
	str = strings.ReplaceAll(str, "<", "&lt;")
	str = strings.ReplaceAll(str, ">", "&gt;")
	str = strings.ReplaceAll(str, `"`, "&quot;")
	str = strings.ReplaceAll(str, "'", "&#39;")
	return str
}

// FormatURL builds a full URL string from a hostname, proxy port, and TLS flag.
// The port is omitted when it matches the protocol default (80 for HTTP, 443 for HTTPS).
func FormatURL(hostname string, proxyPort int, tls bool) string {
	proto := "http"
	defaultPort := 80
	if tls {
		proto = "https"
		defaultPort = 443
	}
	if proxyPort == defaultPort {
		return fmt.Sprintf("%s://%s", proto, hostname)
	}
	return fmt.Sprintf("%s://%s:%d", proto, hostname, proxyPort)
}

var hostnameRegex = regexp.MustCompile(`^[a-z0-9]([a-z0-9.\-]*[a-z0-9])?$`)

// ParseHostname normalizes and validates a hostname for use as a .localhost
// route. It lowercases the input, strips URL prefixes/paths, appends
// ".localhost" if missing, and validates each DNS label.
func ParseHostname(input string) (string, error) {
	hostname := strings.TrimSpace(input)
	hostname = strings.TrimPrefix(hostname, "https://")
	hostname = strings.TrimPrefix(hostname, "http://")
	if idx := strings.Index(hostname, "/"); idx != -1 {
		hostname = hostname[:idx]
	}
	hostname = strings.ToLower(hostname)

	if hostname == "" || hostname == ".localhost" {
		return "", errors.New("hostname cannot be empty")
	}

	if !strings.HasSuffix(hostname, ".localhost") {
		hostname = hostname + ".localhost"
	}

	name := strings.TrimSuffix(hostname, ".localhost")
	if strings.Contains(name, "..") {
		return "", fmt.Errorf("invalid hostname %q: consecutive dots are not allowed", name)
	}
	if !hostnameRegex.MatchString(name) {
		return "", fmt.Errorf("invalid hostname %q: must contain only lowercase letters, digits, hyphens, and dots", name)
	}

	labels := strings.Split(name, ".")
	for _, label := range labels {
		if len(label) > 63 {
			return "", fmt.Errorf("invalid hostname %q: label %q exceeds 63-character DNS limit", name, label)
		}
	}

	return hostname, nil
}
