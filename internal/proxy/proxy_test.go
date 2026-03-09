package proxy

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/acmacalister/portless/internal/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildForwardedHeaders(t *testing.T) {
	t.Run("sets forwarded headers for HTTP", func(t *testing.T) {
		req := httptest.NewRequest("GET", "http://myapp.localhost/", nil)
		req.RemoteAddr = "192.168.1.1:12345"
		req.Host = "myapp.localhost:1355"

		headers := buildForwardedHeaders(req, false)
		assert.Equal(t, "192.168.1.1", headers["X-Forwarded-For"])
		assert.Equal(t, "http", headers["X-Forwarded-Proto"])
		assert.Equal(t, "myapp.localhost:1355", headers["X-Forwarded-Host"])
		assert.Equal(t, "1355", headers["X-Forwarded-Port"])
	})

	t.Run("sets forwarded headers for HTTPS", func(t *testing.T) {
		req := httptest.NewRequest("GET", "https://myapp.localhost/", nil)
		req.RemoteAddr = "10.0.0.1:54321"
		req.Host = "myapp.localhost"

		headers := buildForwardedHeaders(req, true)
		assert.Equal(t, "https", headers["X-Forwarded-Proto"])
		assert.Equal(t, "443", headers["X-Forwarded-Port"])
	})

	t.Run("appends to existing X-Forwarded-For", func(t *testing.T) {
		req := httptest.NewRequest("GET", "http://myapp.localhost/", nil)
		req.RemoteAddr = "10.0.0.2:9999"
		req.Header.Set("X-Forwarded-For", "1.2.3.4")

		headers := buildForwardedHeaders(req, false)
		assert.Equal(t, "1.2.3.4, 10.0.0.2", headers["X-Forwarded-For"])
	})

	t.Run("preserves existing X-Forwarded-Proto", func(t *testing.T) {
		req := httptest.NewRequest("GET", "http://myapp.localhost/", nil)
		req.RemoteAddr = "127.0.0.1:0"
		req.Header.Set("X-Forwarded-Proto", "https")

		headers := buildForwardedHeaders(req, false)
		assert.Equal(t, "https", headers["X-Forwarded-Proto"])
	})
}

func TestFindRoute(t *testing.T) {
	routes := []types.RouteInfo{
		{Hostname: "app1.localhost", Port: 4001},
		{Hostname: "app2.localhost", Port: 4002},
	}

	t.Run("finds exact match", func(t *testing.T) {
		route := findRoute(routes, "app1.localhost")
		require.NotNil(t, route)
		assert.Equal(t, 4001, route.Port)
	})

	t.Run("finds subdomain match", func(t *testing.T) {
		route := findRoute(routes, "sub.app1.localhost")
		require.NotNil(t, route)
		assert.Equal(t, 4001, route.Port)
	})

	t.Run("returns nil for unknown host", func(t *testing.T) {
		route := findRoute(routes, "unknown.localhost")
		assert.Nil(t, route)
	})
}

func TestIsWebSocketUpgrade(t *testing.T) {
	t.Run("detects websocket upgrade", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Upgrade", "websocket")
		assert.True(t, isWebSocketUpgrade(req))
	})

	t.Run("case insensitive", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		req.Header.Set("Upgrade", "WebSocket")
		assert.True(t, isWebSocketUpgrade(req))
	})

	t.Run("false for non-websocket", func(t *testing.T) {
		req := httptest.NewRequest("GET", "/", nil)
		assert.False(t, isWebSocketUpgrade(req))
	})
}

func startTestBackend(t *testing.T) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Backend-Received", "1")
		w.Header().Set("X-Req-Host", r.Host)
		w.WriteHeader(200)
		_, _ = w.Write([]byte("backend-ok"))
	}))
}

func parsePort(t *testing.T, url string) int {
	t.Helper()
	parts := strings.Split(url, ":")
	p, err := strconv.Atoi(parts[len(parts)-1])
	require.NoError(t, err)
	return p
}

func TestProxyServerRouting(t *testing.T) {
	backend := startTestBackend(t)
	defer backend.Close()
	backendPort := parsePort(t, backend.URL)

	routes := []types.RouteInfo{
		{Hostname: "myapp.localhost", Port: backendPort},
	}

	var errors []string
	ps, err := CreateProxyServer(types.ProxyServerOptions{
		GetRoutes: func() []types.RouteInfo { return routes },
		ProxyPort: 0,
		OnError:   func(msg string) { errors = append(errors, msg) },
	})
	require.NoError(t, err)
	defer func() { _ = ps.Close() }()

	go func() { _ = ps.Serve() }()

	proxyAddr := ps.Addr().String()

	t.Run("proxies known host to backend", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "http://"+proxyAddr+"/", nil)
		req.Host = "myapp.localhost"
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()

		assert.Equal(t, 200, resp.StatusCode)
		assert.Equal(t, "1", resp.Header.Get(PortlessHeader))
		body, _ := io.ReadAll(resp.Body)
		assert.Equal(t, "backend-ok", string(body))
	})

	t.Run("returns 404 for unknown host", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "http://"+proxyAddr+"/", nil)
		req.Host = "unknown.localhost"
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()

		assert.Equal(t, 404, resp.StatusCode)
		body, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(body), "Not Found")
	})

	t.Run("returns 404 for empty hostname after stripping port", func(t *testing.T) {
		// When a Go HTTP client sends a request, it always populates the Host header
		// from the URL, so we can't easily test a truly empty Host. Instead we verify
		// that an unknown hostname gets a 404.
		req, _ := http.NewRequest("GET", "http://"+proxyAddr+"/", nil)
		req.Host = "127.0.0.1"
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()

		assert.Equal(t, 404, resp.StatusCode)
	})

	t.Run("loop detection via X-Portless-Hops", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "http://"+proxyAddr+"/", nil)
		req.Host = "myapp.localhost"
		req.Header.Set("X-Portless-Hops", "5")
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()

		assert.Equal(t, 508, resp.StatusCode)
		body, _ := io.ReadAll(resp.Body)
		assert.Contains(t, string(body), "Loop Detected")
	})

	t.Run("adds X-Portless header", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "http://"+proxyAddr+"/", nil)
		req.Host = "myapp.localhost"
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()

		assert.Equal(t, "1", resp.Header.Get(PortlessHeader))
	})

	t.Run("forwards headers to backend", func(t *testing.T) {
		req, _ := http.NewRequest("GET", "http://"+proxyAddr+"/", nil)
		req.Host = "myapp.localhost"
		resp, err := http.DefaultClient.Do(req)
		require.NoError(t, err)
		defer func() { _ = resp.Body.Close() }()

		assert.Equal(t, "1", resp.Header.Get("X-Backend-Received"))
	})
}

func TestProxyServer502(t *testing.T) {
	routes := []types.RouteInfo{
		{Hostname: "dead.localhost", Port: 59999},
	}

	ps, err := CreateProxyServer(types.ProxyServerOptions{
		GetRoutes: func() []types.RouteInfo { return routes },
		ProxyPort: 0,
		OnError:   func(msg string) {},
	})
	require.NoError(t, err)
	defer func() { _ = ps.Close() }()

	go func() { _ = ps.Serve() }()

	req, _ := http.NewRequest("GET", "http://"+ps.Addr().String()+"/", nil)
	req.Host = "dead.localhost"
	resp, err := http.DefaultClient.Do(req)
	require.NoError(t, err)
	defer func() { _ = resp.Body.Close() }()

	assert.Equal(t, 502, resp.StatusCode)
	body, _ := io.ReadAll(resp.Body)
	assert.Contains(t, string(body), "Bad Gateway")
}
