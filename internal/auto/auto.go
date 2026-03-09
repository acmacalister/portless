package auto

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// MaxDNSLabelLength is the maximum number of characters allowed in a single DNS label.
const MaxDNSLabelLength = 63

// TruncateLabel shortens a DNS label to fit within [MaxDNSLabelLength].
// Labels that already fit are returned unchanged. Longer labels are truncated
// and suffixed with a short hash to preserve uniqueness.
func TruncateLabel(label string) string {
	if len(label) <= MaxDNSLabelLength {
		return label
	}
	hash := sha256.Sum256([]byte(label))
	hashHex := fmt.Sprintf("%x", hash[:3])
	maxPrefixLength := MaxDNSLabelLength - 7
	prefix := label[:maxPrefixLength]
	prefix = strings.TrimRight(prefix, "-")
	return prefix + "-" + hashHex
}

var invalidCharsRegex = regexp.MustCompile(`[^a-z0-9-]`)
var multipleHyphens = regexp.MustCompile(`-{2,}`)
var leadingTrailingHyphens = regexp.MustCompile(`^-+|-+$`)

// SanitizeForHostname converts an arbitrary string into a valid DNS label.
// It lowercases the input, replaces invalid characters with hyphens, collapses
// runs of hyphens, strips leading/trailing hyphens, and truncates to
// [MaxDNSLabelLength].
func SanitizeForHostname(name string) string {
	sanitized := strings.ToLower(name)
	sanitized = invalidCharsRegex.ReplaceAllString(sanitized, "-")
	sanitized = multipleHyphens.ReplaceAllString(sanitized, "-")
	sanitized = leadingTrailingHyphens.ReplaceAllString(sanitized, "")
	return TruncateLabel(sanitized)
}

// InferredName holds a project name and where it was discovered.
type InferredName struct {
	// Name is the sanitized hostname-safe project name.
	Name string
	// Source describes where the name was found (e.g. "package.json", "git root").
	Source string
}

// InferProjectName discovers a project name by checking, in order:
// package.json "name" field, git repository root directory name, and the
// current working directory name. If cwd is empty, os.Getwd is used.
func InferProjectName(cwd string) (*InferredName, error) {
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return nil, err
		}
	}

	pkgName := findPackageJsonName(cwd)
	if pkgName != "" {
		sanitized := SanitizeForHostname(pkgName)
		if sanitized != "" {
			return &InferredName{Name: sanitized, Source: "package.json"}, nil
		}
	}

	gitRoot := findGitRoot(cwd)
	if gitRoot != "" {
		sanitized := SanitizeForHostname(filepath.Base(gitRoot))
		if sanitized != "" {
			return &InferredName{Name: sanitized, Source: "git root"}, nil
		}
	}

	sanitized := SanitizeForHostname(filepath.Base(cwd))
	if sanitized != "" {
		return &InferredName{Name: sanitized, Source: "directory name"}, nil
	}

	return nil, fmt.Errorf("could not infer a project name from package.json, git root, or directory name")
}

func findPackageJsonName(startDir string) string {
	dir := startDir
	for {
		pkgPath := filepath.Join(dir, "package.json")
		data, err := os.ReadFile(pkgPath)
		if err == nil {
			var pkg map[string]interface{}
			if json.Unmarshal(data, &pkg) == nil {
				if name, ok := pkg["name"].(string); ok && name != "" {
					re := regexp.MustCompile(`^@[^/]+/`)
					return re.ReplaceAllString(name, "")
				}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func findGitRoot(startDir string) string {
	out, err := runGitCommand(startDir, "rev-parse", "--show-toplevel")
	if err == nil && out != "" {
		return out
	}

	dir := startDir
	for {
		gitPath := filepath.Join(dir, ".git")
		info, err := os.Stat(gitPath)
		if err == nil {
			if info.IsDir() || info.Mode().IsRegular() {
				return dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return ""
}

func runGitCommand(cwd string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = cwd
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

// WorktreePrefix represents a hostname prefix derived from a git worktree branch.
type WorktreePrefix struct {
	// Prefix is the sanitized branch name used as a subdomain prefix.
	Prefix string
	// Source describes how the prefix was detected.
	Source string
}

var defaultBranches = map[string]bool{
	"main":   true,
	"master": true,
}

func branchToPrefix(branch string) string {
	if branch == "" || branch == "HEAD" || defaultBranches[branch] {
		return ""
	}
	parts := strings.Split(branch, "/")
	lastSegment := parts[len(parts)-1]
	return SanitizeForHostname(lastSegment)
}

// DetectWorktreePrefix returns a hostname prefix when the working directory
// is inside a git worktree on a non-default branch. Returns nil when there
// is no worktree or the branch is main/master.
func DetectWorktreePrefix(cwd string) *WorktreePrefix {
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return nil
		}
	}

	result := detectWorktreeViaCli(cwd)
	if result != nil {
		return result
	}
	// If CLI returned explicit nil (not available), try filesystem
	return detectWorktreeViaFilesystem(cwd)
}

func detectWorktreeViaCli(cwd string) *WorktreePrefix {
	listOutput, err := runGitCommand(cwd, "worktree", "list", "--porcelain")
	if err != nil {
		return nil
	}

	worktreeCount := 0
	for _, line := range strings.Split(listOutput, "\n") {
		if strings.HasPrefix(line, "worktree ") {
			worktreeCount++
		}
	}
	if worktreeCount <= 1 {
		return nil
	}

	branch, err := runGitCommand(cwd, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return nil
	}

	prefix := branchToPrefix(branch)
	if prefix == "" {
		return nil
	}

	return &WorktreePrefix{Prefix: prefix, Source: "git branch"}
}

func detectWorktreeViaFilesystem(startDir string) *WorktreePrefix {
	dir := startDir
	for {
		gitPath := filepath.Join(dir, ".git")
		info, err := os.Stat(gitPath)
		if err == nil {
			if info.IsDir() {
				return nil
			}
			if info.Mode().IsRegular() {
				content, err := os.ReadFile(gitPath)
				if err != nil {
					return nil
				}
				contentStr := strings.TrimSpace(string(content))
				re := regexp.MustCompile(`^gitdir:\s*(.+)$`)
				match := re.FindStringSubmatch(contentStr)
				if match == nil {
					return nil
				}
				gitdir := match[1]
				worktreeRe := regexp.MustCompile(`/worktrees/[^/]+$`)
				if !worktreeRe.MatchString(gitdir) {
					return nil
				}
				resolvedGitdir := gitdir
				if !filepath.IsAbs(gitdir) {
					resolvedGitdir = filepath.Join(dir, gitdir)
				}
				branch := readBranchFromHead(resolvedGitdir)
				prefix := branchToPrefix(branch)
				if prefix == "" {
					return nil
				}
				return &WorktreePrefix{Prefix: prefix, Source: "git branch"}
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	return nil
}

func readBranchFromHead(gitdir string) string {
	headPath := filepath.Join(gitdir, "HEAD")
	data, err := os.ReadFile(headPath)
	if err != nil {
		return ""
	}
	head := strings.TrimSpace(string(data))
	re := regexp.MustCompile(`^ref: refs/heads/(.+)$`)
	match := re.FindStringSubmatch(head)
	if match == nil {
		return ""
	}
	return match[1]
}
