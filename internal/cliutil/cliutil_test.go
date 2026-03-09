package cliutil

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFindFreePortRange(t *testing.T) {
	t.Run("finds a free port in range", func(t *testing.T) {
		port, err := FindFreePortRange(49000, 49100)
		require.NoError(t, err)
		assert.GreaterOrEqual(t, port, 49000)
		assert.LessOrEqual(t, port, 49100)
	})

	t.Run("errors when min > max", func(t *testing.T) {
		_, err := FindFreePortRange(5000, 4000)
		assert.Error(t, err)
	})
}

func TestInjectFrameworkFlags(t *testing.T) {
	t.Run("adds port and host for vite", func(t *testing.T) {
		result := InjectFrameworkFlags([]string{"vite", "dev"}, 4001)
		assert.Contains(t, result, "--port")
		assert.Contains(t, result, "4001")
		assert.Contains(t, result, "--strictPort")
		assert.Contains(t, result, "--host")
		assert.Contains(t, result, "127.0.0.1")
	})

	t.Run("adds port for astro without strictPort", func(t *testing.T) {
		result := InjectFrameworkFlags([]string{"astro", "dev"}, 4002)
		assert.Contains(t, result, "--port")
		assert.Contains(t, result, "4002")
		assert.NotContains(t, result, "--strictPort")
	})

	t.Run("uses localhost for expo", func(t *testing.T) {
		result := InjectFrameworkFlags([]string{"expo", "start"}, 4003)
		assert.Contains(t, result, "--host")
		assert.Contains(t, result, "localhost")
	})

	t.Run("does not modify unknown commands", func(t *testing.T) {
		args := []string{"node", "server.js"}
		result := InjectFrameworkFlags(args, 4004)
		assert.Equal(t, args, result)
	})

	t.Run("does not add port if already present", func(t *testing.T) {
		args := []string{"vite", "--port", "3000"}
		result := InjectFrameworkFlags(args, 4005)
		assert.NotContains(t, result, "4005")
		assert.NotContains(t, result, "--strictPort")
	})

	t.Run("does not add host if already present", func(t *testing.T) {
		args := []string{"vite", "--host", "0.0.0.0"}
		result := InjectFrameworkFlags(args, 4006)
		count := 0
		for _, a := range result {
			if a == "--host" {
				count++
			}
		}
		assert.Equal(t, 1, count)
	})

	t.Run("empty args returns empty", func(t *testing.T) {
		result := InjectFrameworkFlags(nil, 4007)
		assert.Nil(t, result)
	})
}

func TestResolveStateDir(t *testing.T) {
	t.Run("privileged port uses system dir", func(t *testing.T) {
		dir := ResolveStateDir(80)
		assert.Equal(t, SystemStateDir, dir)
	})

	t.Run("unprivileged port uses user dir", func(t *testing.T) {
		dir := ResolveStateDir(1355)
		assert.Contains(t, dir, ".portless")
	})

	t.Run("env override takes precedence", func(t *testing.T) {
		t.Setenv("PORTLESS_STATE_DIR", "/custom/dir")
		dir := ResolveStateDir(1355)
		assert.Equal(t, "/custom/dir", dir)
	})
}

func TestGetDefaultPort(t *testing.T) {
	t.Run("returns default when no env", func(t *testing.T) {
		t.Setenv("PORTLESS_PORT", "")
		assert.Equal(t, DefaultProxyPort, GetDefaultPort())
	})

	t.Run("returns env port when set", func(t *testing.T) {
		t.Setenv("PORTLESS_PORT", "8080")
		assert.Equal(t, 8080, GetDefaultPort())
	})

	t.Run("ignores invalid env port", func(t *testing.T) {
		t.Setenv("PORTLESS_PORT", "not-a-number")
		assert.Equal(t, DefaultProxyPort, GetDefaultPort())
	})
}

func TestReadPortFromDir(t *testing.T) {
	t.Run("reads port from file", func(t *testing.T) {
		tmpDir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "proxy.port"), []byte("1355"), 0644))
		port, ok := ReadPortFromDir(tmpDir)
		assert.True(t, ok)
		assert.Equal(t, 1355, port)
	})

	t.Run("returns false when file missing", func(t *testing.T) {
		tmpDir := t.TempDir()
		_, ok := ReadPortFromDir(tmpDir)
		assert.False(t, ok)
	})

	t.Run("returns false for invalid content", func(t *testing.T) {
		tmpDir := t.TempDir()
		require.NoError(t, os.WriteFile(filepath.Join(tmpDir, "proxy.port"), []byte("bad"), 0644))
		_, ok := ReadPortFromDir(tmpDir)
		assert.False(t, ok)
	})
}

func TestWriteTlsMarker(t *testing.T) {
	t.Run("creates marker when enabled", func(t *testing.T) {
		tmpDir := t.TempDir()
		WriteTlsMarker(tmpDir, true)
		assert.True(t, ReadTlsMarker(tmpDir))
	})

	t.Run("removes marker when disabled", func(t *testing.T) {
		tmpDir := t.TempDir()
		WriteTlsMarker(tmpDir, true)
		WriteTlsMarker(tmpDir, false)
		assert.False(t, ReadTlsMarker(tmpDir))
	})

	t.Run("marker absent by default", func(t *testing.T) {
		tmpDir := t.TempDir()
		assert.False(t, ReadTlsMarker(tmpDir))
	})
}

func TestShellEscape(t *testing.T) {
	tests := []struct {
		input    string
		expected string
	}{
		{"hello", "'hello'"},
		{"hello world", "'hello world'"},
		{"it's", `'it'\''s'`},
		{"", "''"},
	}
	for _, tc := range tests {
		assert.Equal(t, tc.expected, shellEscape(tc.input), "shellEscape(%q)", tc.input)
	}
}

func TestIsHttpsEnvEnabled(t *testing.T) {
	t.Run("false when unset", func(t *testing.T) {
		t.Setenv("PORTLESS_HTTPS", "")
		assert.False(t, IsHttpsEnvEnabled())
	})

	t.Run("true for 1", func(t *testing.T) {
		t.Setenv("PORTLESS_HTTPS", "1")
		assert.True(t, IsHttpsEnvEnabled())
	})

	t.Run("true for true", func(t *testing.T) {
		t.Setenv("PORTLESS_HTTPS", "true")
		assert.True(t, IsHttpsEnvEnabled())
	})

	t.Run("false for other values", func(t *testing.T) {
		t.Setenv("PORTLESS_HTTPS", "yes")
		assert.False(t, IsHttpsEnvEnabled())
	})
}
