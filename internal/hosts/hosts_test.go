package hosts

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractManagedBlock(t *testing.T) {
	t.Run("no markers", func(t *testing.T) {
		content := "127.0.0.1 localhost\n::1 localhost\n"
		result := ExtractManagedBlock(content)
		assert.Empty(t, result)
	})

	t.Run("only start marker", func(t *testing.T) {
		content := "# portless-start\n127.0.0.1 myapp.localhost\n"
		result := ExtractManagedBlock(content)
		assert.Empty(t, result)
	})

	t.Run("only end marker", func(t *testing.T) {
		content := "127.0.0.1 myapp.localhost\n# portless-end\n"
		result := ExtractManagedBlock(content)
		assert.Empty(t, result)
	})

	t.Run("end before start", func(t *testing.T) {
		content := "# portless-end\n127.0.0.1 myapp.localhost\n# portless-start\n"
		result := ExtractManagedBlock(content)
		assert.Empty(t, result)
	})

	t.Run("extracts lines between markers", func(t *testing.T) {
		content := strings.Join([]string{
			"127.0.0.1 localhost",
			"# portless-start",
			"127.0.0.1 myapp.localhost",
			"127.0.0.1 api.localhost",
			"# portless-end",
			"",
		}, "\n")
		result := ExtractManagedBlock(content)
		assert.Equal(t, []string{"127.0.0.1 myapp.localhost", "127.0.0.1 api.localhost"}, result)
	})

	t.Run("trims whitespace", func(t *testing.T) {
		content := "# portless-start\n  127.0.0.1 myapp.localhost  \n# portless-end\n"
		result := ExtractManagedBlock(content)
		assert.Equal(t, []string{"127.0.0.1 myapp.localhost"}, result)
	})

	t.Run("filters empty lines", func(t *testing.T) {
		content := "# portless-start\n\n127.0.0.1 myapp.localhost\n\n# portless-end\n"
		result := ExtractManagedBlock(content)
		assert.Equal(t, []string{"127.0.0.1 myapp.localhost"}, result)
	})

	t.Run("empty block", func(t *testing.T) {
		content := "# portless-start\n# portless-end\n"
		result := ExtractManagedBlock(content)
		assert.Empty(t, result)
	})
}

func TestRemoveBlock(t *testing.T) {
	t.Run("no markers", func(t *testing.T) {
		content := "127.0.0.1 localhost\n"
		result := RemoveBlock(content)
		assert.Equal(t, "127.0.0.1 localhost\n", result)
	})

	t.Run("removes managed block", func(t *testing.T) {
		content := strings.Join([]string{
			"127.0.0.1 localhost",
			"",
			"# portless-start",
			"127.0.0.1 myapp.localhost",
			"# portless-end",
			"",
		}, "\n")
		result := RemoveBlock(content)
		assert.NotContains(t, result, "portless-start")
		assert.NotContains(t, result, "myapp.localhost")
		assert.Contains(t, result, "127.0.0.1 localhost")
		assert.True(t, strings.HasSuffix(result, "\n"))
	})

	t.Run("no triple newlines", func(t *testing.T) {
		content := "127.0.0.1 localhost\n\n\n# portless-start\n127.0.0.1 x.localhost\n# portless-end\n\n\nother\n"
		result := RemoveBlock(content)
		assert.NotContains(t, result, "\n\n\n")
	})

	t.Run("preserves before and after", func(t *testing.T) {
		content := "before\n# portless-start\nentry\n# portless-end\nafter\n"
		result := RemoveBlock(content)
		assert.Contains(t, result, "before")
		assert.Contains(t, result, "after")
	})
}

func TestBuildBlock(t *testing.T) {
	t.Run("empty hostnames", func(t *testing.T) {
		result := BuildBlock(nil)
		assert.Equal(t, "", result)
	})

	t.Run("single entry", func(t *testing.T) {
		result := BuildBlock([]string{"myapp.localhost"})
		expected := "# portless-start\n127.0.0.1 myapp.localhost\n# portless-end"
		assert.Equal(t, expected, result)
	})

	t.Run("multi entry", func(t *testing.T) {
		result := BuildBlock([]string{"myapp.localhost", "api.localhost"})
		lines := strings.Split(result, "\n")
		require.Len(t, lines, 4)
		assert.Equal(t, "# portless-start", lines[0])
		assert.Equal(t, "127.0.0.1 myapp.localhost", lines[1])
		assert.Equal(t, "127.0.0.1 api.localhost", lines[2])
		assert.Equal(t, "# portless-end", lines[3])
	})

	t.Run("roundtrip", func(t *testing.T) {
		hostnames := []string{"a.localhost", "b.localhost"}
		block := BuildBlock(hostnames)
		extracted := ExtractManagedBlock(block)
		assert.Equal(t, []string{"127.0.0.1 a.localhost", "127.0.0.1 b.localhost"}, extracted)
	})
}

func TestCheckLocalhostResolution(t *testing.T) {
	t.Run("localhost resolves", func(t *testing.T) {
		assert.True(t, CheckLocalhostResolution("localhost"))
	})

	t.Run("nonexistent domain", func(t *testing.T) {
		assert.False(t, CheckLocalhostResolution("this-should-never-exist.invalid"))
	})
}
