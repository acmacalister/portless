package hosts

import (
	"net"
	"os"
	"regexp"
	"strings"
)

const (
// HostsPath is the system hosts file location.
	HostsPath   = "/etc/hosts"
// MarkerStart is the opening delimiter for the portless-managed block.
	MarkerStart = "# portless-start"
// MarkerEnd is the closing delimiter for the portless-managed block.
	MarkerEnd   = "# portless-end"
)

// ReadHostsFile returns the contents of the system hosts file.
// Returns an empty string if the file cannot be read.
func ReadHostsFile() string {
	data, err := os.ReadFile(HostsPath)
	if err != nil {
		return ""
	}
	return string(data)
}

// ExtractManagedBlock returns the non-empty lines between the portless markers
// in a hosts file. Returns nil if no managed block exists.
func ExtractManagedBlock(content string) []string {
	startIdx := strings.Index(content, MarkerStart)
	endIdx := strings.Index(content, MarkerEnd)
	if startIdx == -1 || endIdx == -1 || endIdx <= startIdx {
		return nil
	}
	block := content[startIdx+len(MarkerStart) : endIdx]
	lines := strings.Split(block, "\n")
	var result []string
	for _, l := range lines {
		l = strings.TrimSpace(l)
		if l != "" {
			result = append(result, l)
		}
	}
	return result
}

var multiNewline = regexp.MustCompile(`\n{3,}`)

// RemoveBlock strips the portless-managed block from a hosts file string
// and cleans up excess blank lines.
func RemoveBlock(content string) string {
	startIdx := strings.Index(content, MarkerStart)
	endIdx := strings.Index(content, MarkerEnd)
	if startIdx == -1 || endIdx == -1 {
		return content
	}
	before := content[:startIdx]
	after := content[endIdx+len(MarkerEnd):]
	result := before + after
	result = multiNewline.ReplaceAllString(result, "\n\n")
	result = strings.TrimRight(result, "\n") + "\n"
	return result
}

// BuildBlock creates a portless-managed hosts block mapping each hostname to 127.0.0.1.
func BuildBlock(hostnames []string) string {
	if len(hostnames) == 0 {
		return ""
	}
	var entries []string
	for _, h := range hostnames {
		entries = append(entries, "127.0.0.1 "+h)
	}
	return MarkerStart + "\n" + strings.Join(entries, "\n") + "\n" + MarkerEnd
}

// SyncHostsFile writes the given hostnames into the portless-managed block of
// /etc/hosts. Previous portless entries are replaced. Returns false on write error.
func SyncHostsFile(hostnames []string) bool {
	content := ReadHostsFile()
	cleaned := RemoveBlock(content)

	var newContent string
	if len(hostnames) == 0 {
		newContent = cleaned
	} else {
		block := BuildBlock(hostnames)
		newContent = strings.TrimRight(cleaned, "\n") + "\n\n" + block + "\n"
	}

	if err := os.WriteFile(HostsPath, []byte(newContent), 0644); err != nil {
		return false
	}
	return true
}

// CleanHostsFile removes the portless-managed block from /etc/hosts.
func CleanHostsFile() bool {
	content := ReadHostsFile()
	if !strings.Contains(content, MarkerStart) {
		return true
	}
	if err := os.WriteFile(HostsPath, []byte(RemoveBlock(content)), 0644); err != nil {
		return false
	}
	return true
}

// GetManagedHostnames returns the hostnames currently in the portless-managed
// block of /etc/hosts.
func GetManagedHostnames() []string {
	content := ReadHostsFile()
	lines := ExtractManagedBlock(content)
	var hostnames []string
	for _, line := range lines {
		parts := strings.Fields(line)
		if len(parts) >= 2 {
			hostnames = append(hostnames, parts[1])
		}
	}
	return hostnames
}

// CheckLocalhostResolution returns true if the given hostname resolves to 127.0.0.1.
func CheckLocalhostResolution(hostname string) bool {
	addrs, err := net.LookupHost(hostname)
	if err != nil {
		return false
	}
	for _, addr := range addrs {
		if addr == "127.0.0.1" {
			return true
		}
	}
	return false
}
