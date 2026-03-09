package routes

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRouteStoreEnsureDir(t *testing.T) {
	tmpDir := t.TempDir()

	t.Run("creates directory if it does not exist", func(t *testing.T) {
		nested := filepath.Join(tmpDir, "sub", "dir")
		s := NewRouteStore(nested, nil)
		s.EnsureDir()
		_, err := os.Stat(nested)
		assert.False(t, os.IsNotExist(err))
	})

	t.Run("does not error if directory exists", func(t *testing.T) {
		s := NewRouteStore(tmpDir, nil)
		s.EnsureDir()
		s.EnsureDir()
	})
}

func TestLoadRoutes(t *testing.T) {
	t.Run("returns nil when routes file does not exist", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		routes := store.LoadRoutes(false)
		assert.Nil(t, routes)
	})

	t.Run("returns nil for invalid JSON", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		store.EnsureDir()
		require.NoError(t, os.WriteFile(store.GetRoutesPath(), []byte("not json"), 0644))
		routes := store.LoadRoutes(false)
		assert.Nil(t, routes)
	})

	t.Run("calls onWarning for invalid JSON", func(t *testing.T) {
		tmpDir := t.TempDir()
		var warnings []string
		store := NewRouteStore(tmpDir, &RouteStoreOptions{
			OnWarning: func(msg string) { warnings = append(warnings, msg) },
		})
		store.EnsureDir()
		require.NoError(t, os.WriteFile(store.GetRoutesPath(), []byte("not json"), 0644))
		store.LoadRoutes(false)
		assert.Len(t, warnings, 1)
	})

	t.Run("calls onWarning when not an array", func(t *testing.T) {
		tmpDir := t.TempDir()
		var warnings []string
		store := NewRouteStore(tmpDir, &RouteStoreOptions{
			OnWarning: func(msg string) { warnings = append(warnings, msg) },
		})
		store.EnsureDir()
		require.NoError(t, os.WriteFile(store.GetRoutesPath(), []byte(`{"not":"array"}`), 0644))
		store.LoadRoutes(false)
		assert.Len(t, warnings, 1)
	})

	t.Run("filters out entries with invalid schema", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		store.EnsureDir()
		routes := []interface{}{
			map[string]interface{}{"hostname": "valid.localhost", "port": 4001.0, "pid": float64(os.Getpid())},
			map[string]interface{}{"hostname": "missing-port.localhost", "pid": float64(os.Getpid())},
			map[string]interface{}{"hostname": 123.0, "port": 4002.0, "pid": float64(os.Getpid())},
			"not an object",
			nil,
		}
		data, _ := json.Marshal(routes)
		require.NoError(t, os.WriteFile(store.GetRoutesPath(), data, 0644))
		loaded := store.LoadRoutes(false)
		require.Len(t, loaded, 1)
		assert.Equal(t, "valid.localhost", loaded[0].Hostname)
	})

	t.Run("loads routes from file", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		store.EnsureDir()
		routes := []RouteMapping{{Hostname: "app.localhost", Port: 4001, Pid: os.Getpid()}}
		data, _ := json.Marshal(routes)
		require.NoError(t, os.WriteFile(store.GetRoutesPath(), data, 0644))
		loaded := store.LoadRoutes(false)
		require.Len(t, loaded, 1)
		assert.Equal(t, "app.localhost", loaded[0].Hostname)
		assert.Equal(t, 4001, loaded[0].Port)
	})

	t.Run("filters out routes with dead PIDs", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		store.EnsureDir()
		routes := []RouteMapping{
			{Hostname: "alive.localhost", Port: 4001, Pid: os.Getpid()},
			{Hostname: "dead.localhost", Port: 4002, Pid: 999999},
		}
		data, _ := json.Marshal(routes)
		require.NoError(t, os.WriteFile(store.GetRoutesPath(), data, 0644))
		loaded := store.LoadRoutes(false)
		require.Len(t, loaded, 1)
		assert.Equal(t, "alive.localhost", loaded[0].Hostname)
	})

	t.Run("does not persist cleanup by default", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		store.EnsureDir()
		routes := []RouteMapping{
			{Hostname: "alive.localhost", Port: 4001, Pid: os.Getpid()},
			{Hostname: "dead.localhost", Port: 4002, Pid: 999999},
		}
		data, _ := json.Marshal(routes)
		require.NoError(t, os.WriteFile(store.GetRoutesPath(), data, 0644))
		store.LoadRoutes(false)

		raw, _ := os.ReadFile(store.GetRoutesPath())
		var onDisk []RouteMapping
		require.NoError(t, json.Unmarshal(raw, &onDisk))
		assert.Len(t, onDisk, 2)
	})

	t.Run("persists cleanup when requested", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		store.EnsureDir()
		routes := []RouteMapping{
			{Hostname: "alive.localhost", Port: 4001, Pid: os.Getpid()},
			{Hostname: "dead.localhost", Port: 4002, Pid: 999999},
		}
		data, _ := json.Marshal(routes)
		require.NoError(t, os.WriteFile(store.GetRoutesPath(), data, 0644))
		store.LoadRoutes(true)

		raw, _ := os.ReadFile(store.GetRoutesPath())
		var onDisk []RouteMapping
		require.NoError(t, json.Unmarshal(raw, &onDisk))
		require.Len(t, onDisk, 1)
		assert.Equal(t, "alive.localhost", onDisk[0].Hostname)
	})
}

func TestAddRoute(t *testing.T) {
	t.Run("adds a route to empty store", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		err := store.AddRoute("myapp.localhost", 4001, os.Getpid(), false)
		require.NoError(t, err)
		routes := store.LoadRoutes(false)
		require.Len(t, routes, 1)
		assert.Equal(t, "myapp.localhost", routes[0].Hostname)
		assert.Equal(t, 4001, routes[0].Port)
	})

	t.Run("replaces existing route with same hostname", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		require.NoError(t, store.AddRoute("myapp.localhost", 4001, os.Getpid(), false))
		require.NoError(t, store.AddRoute("myapp.localhost", 4002, os.Getpid(), false))
		routes := store.LoadRoutes(false)
		require.Len(t, routes, 1)
		assert.Equal(t, 4002, routes[0].Port)
	})

	t.Run("preserves other routes", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		require.NoError(t, store.AddRoute("app1.localhost", 4001, os.Getpid(), false))
		require.NoError(t, store.AddRoute("app2.localhost", 4002, os.Getpid(), false))
		routes := store.LoadRoutes(false)
		assert.Len(t, routes, 2)
	})
}

func TestRemoveRoute(t *testing.T) {
	t.Run("removes an existing route", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		require.NoError(t, store.AddRoute("myapp.localhost", 4001, os.Getpid(), false))
		require.NoError(t, store.RemoveRoute("myapp.localhost"))
		routes := store.LoadRoutes(false)
		assert.Empty(t, routes)
	})

	t.Run("does not fail when removing non-existent route", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		require.NoError(t, store.AddRoute("myapp.localhost", 4001, os.Getpid(), false))
		err := store.RemoveRoute("other.localhost")
		require.NoError(t, err)
		routes := store.LoadRoutes(false)
		assert.Len(t, routes, 1)
	})

	t.Run("preserves other routes when removing", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		require.NoError(t, store.AddRoute("app1.localhost", 4001, os.Getpid(), false))
		require.NoError(t, store.AddRoute("app2.localhost", 4002, os.Getpid(), false))
		require.NoError(t, store.RemoveRoute("app1.localhost"))
		routes := store.LoadRoutes(false)
		require.Len(t, routes, 1)
		assert.Equal(t, "app2.localhost", routes[0].Hostname)
	})
}

func TestStaleLock(t *testing.T) {
	t.Run("recovers from stale lock", func(t *testing.T) {
		tmpDir := t.TempDir()
		store := NewRouteStore(tmpDir, nil)
		store.EnsureDir()
		lockPath := filepath.Join(tmpDir, "routes.lock")
		require.NoError(t, os.Mkdir(lockPath, 0755))
		staleTime := time.Now().Add(-11 * time.Second)
		require.NoError(t, os.Chtimes(lockPath, staleTime, staleTime))
		err := store.AddRoute("test.localhost", 4001, os.Getpid(), false)
		require.NoError(t, err)
		routes := store.LoadRoutes(false)
		require.Len(t, routes, 1)
		assert.Equal(t, "test.localhost", routes[0].Hostname)
	})
}
