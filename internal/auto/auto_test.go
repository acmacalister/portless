package auto

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSanitizeForHostname(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"my-app", "my-app"},
		{"MyApp", "myapp"},
		{"my_app", "my-app"},
		{"my@app!", "my-app"},
		{"--my--app--", "my-app"},
		{"UPPER_CASE", "upper-case"},
		{"a b c", "a-b-c"},
		{"@scope/package", "scope-package"},
		{"", ""},
		{"---", ""},
		{"hello", "hello"},
		{"123", "123"},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.expected, SanitizeForHostname(tc.input), "SanitizeForHostname(%q)", tc.input)
	}
}

func TestTruncateLabel(t *testing.T) {
	t.Run("short labels unchanged", func(t *testing.T) {
		assert.Equal(t, "hello", TruncateLabel("hello"))
	})

	t.Run("exactly 63 chars unchanged", func(t *testing.T) {
		label := strings.Repeat("a", 63)
		assert.Equal(t, label, TruncateLabel(label))
	})

	t.Run("64+ chars get truncated with hash", func(t *testing.T) {
		label := strings.Repeat("a", 70)
		result := TruncateLabel(label)
		assert.LessOrEqual(t, len(result), MaxDNSLabelLength)
		assert.Contains(t, result, "-")
	})

	t.Run("truncated labels are deterministic", func(t *testing.T) {
		label := strings.Repeat("x", 100)
		assert.Equal(t, TruncateLabel(label), TruncateLabel(label))
	})

	t.Run("different long labels produce different results", func(t *testing.T) {
		a := TruncateLabel(strings.Repeat("a", 100))
		b := TruncateLabel(strings.Repeat("b", 100))
		assert.NotEqual(t, a, b)
	})
}

func TestInferProjectName(t *testing.T) {
	t.Run("infers from package.json name", func(t *testing.T) {
		tmpDir := t.TempDir()
		pkg := map[string]string{"name": "my-cool-app"}
		data, _ := json.Marshal(pkg)
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "package.json"), data, 0644))

		result, err := InferProjectName(tmpDir)
		require.NoError(t, err)
		assert.Equal(t, "my-cool-app", result.Name)
		assert.Equal(t, "package.json", result.Source)
	})

	t.Run("strips scoped package prefix", func(t *testing.T) {
		tmpDir := t.TempDir()
		pkg := map[string]string{"name": "@scope/my-package"}
		data, _ := json.Marshal(pkg)
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "package.json"), data, 0644))

		result, err := InferProjectName(tmpDir)
		require.NoError(t, err)
		assert.Equal(t, "my-package", result.Name)
	})

	t.Run("infers from git root", func(t *testing.T) {
		tmpDir := t.TempDir()
		require.NoError(t, os.Mkdir(filepath.Join(tmpDir, ".git"), 0755))

		result, err := InferProjectName(tmpDir)
		require.NoError(t, err)
		assert.Equal(t, "git root", result.Source)
	})

	t.Run("falls back to directory name", func(t *testing.T) {
		tmpDir := t.TempDir()
		subDir := filepath.Join(tmpDir, "my-project")
		require.NoError(t, os.Mkdir(subDir, 0755))

		result, err := InferProjectName(subDir)
		require.NoError(t, err)
		assert.Equal(t, "my-project", result.Name)
		assert.Equal(t, "directory name", result.Source)
	})

	t.Run("sanitizes inferred name", func(t *testing.T) {
		tmpDir := t.TempDir()
		pkg := map[string]string{"name": "My Cool App!"}
		data, _ := json.Marshal(pkg)
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "package.json"), data, 0644))

		result, err := InferProjectName(tmpDir)
		require.NoError(t, err)
		assert.Equal(t, "my-cool-app", result.Name)
	})
}
