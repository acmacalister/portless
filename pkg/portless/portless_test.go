package portless

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEnabled(t *testing.T) {
	t.Run("false when unset", func(t *testing.T) {
		assert.False(t, Enabled())
	})

	t.Run("true when set", func(t *testing.T) {
		t.Setenv("PORTLESS_URL", "https://myapp.localhost")
		assert.True(t, Enabled())
	})
}

func TestURL(t *testing.T) {
	t.Run("returns fallback when unset", func(t *testing.T) {
		assert.Equal(t, "http://localhost:8080", URL("http://localhost:8080"))
	})

	t.Run("returns env when set", func(t *testing.T) {
		t.Setenv("PORTLESS_URL", "https://myapp.localhost")
		assert.Equal(t, "https://myapp.localhost", URL("http://localhost:8080"))
	})
}

func TestAddr(t *testing.T) {
	t.Run("returns fallback when PORT unset", func(t *testing.T) {
		assert.Equal(t, ":8080", Addr(":8080"))
	})

	t.Run("uses PORT with default host", func(t *testing.T) {
		t.Setenv("PORT", "4321")
		assert.Equal(t, "127.0.0.1:4321", Addr(":8080"))
	})

	t.Run("uses PORT and HOST", func(t *testing.T) {
		t.Setenv("PORT", "4321")
		t.Setenv("HOST", "0.0.0.0")
		assert.Equal(t, "0.0.0.0:4321", Addr(":8080"))
	})
}

func TestFromContext_noMiddleware(t *testing.T) {
	ctx := context.Background()
	_, ok := FromContext(ctx)
	assert.False(t, ok)
}

func TestMiddleware(t *testing.T) {
	t.Run("with proxy headers", func(t *testing.T) {
		t.Setenv("PORTLESS_URL", "https://myapp.localhost")

		var captured Info
		var found bool

		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured, found = FromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		})

		handler := Middleware(inner)

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Portless", "1")
		req.Header.Set("X-Forwarded-For", "192.168.1.42, 10.0.0.1")
		req.Header.Set("X-Forwarded-Proto", "https")
		req.Header.Set("X-Forwarded-Host", "myapp.localhost")

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		require.True(t, found)
		assert.True(t, captured.BehindProxy)
		assert.Equal(t, "https://myapp.localhost", captured.PublicURL)
		assert.Equal(t, "192.168.1.42", captured.ClientIP)
		assert.Equal(t, "https", captured.Proto)
		assert.Equal(t, "myapp.localhost", captured.Host)
	})

	t.Run("without proxy headers", func(t *testing.T) {
		var captured Info
		var found bool

		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured, found = FromContext(r.Context())
			w.WriteHeader(http.StatusOK)
		})

		handler := Middleware(inner)

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		require.True(t, found)
		assert.False(t, captured.BehindProxy)
		assert.Empty(t, captured.PublicURL)
		assert.Empty(t, captured.ClientIP)
		assert.Empty(t, captured.Proto)
		assert.Empty(t, captured.Host)
	})

	t.Run("single X-Forwarded-For", func(t *testing.T) {
		var captured Info

		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured, _ = FromContext(r.Context())
		})

		handler := Middleware(inner)

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Forwarded-For", "10.0.0.5")

		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, "10.0.0.5", captured.ClientIP)
	})

	t.Run("caches PORTLESS_URL at creation time", func(t *testing.T) {
		t.Setenv("PORTLESS_URL", "https://first.localhost")

		var captured Info

		inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			captured, _ = FromContext(r.Context())
		})

		handler := Middleware(inner)

		t.Setenv("PORTLESS_URL", "https://second.localhost")

		req := httptest.NewRequest(http.MethodGet, "/", nil)
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)

		assert.Equal(t, "https://first.localhost", captured.PublicURL)
	})
}
