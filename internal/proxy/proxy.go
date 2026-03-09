package proxy

import (
	"bufio"
	"crypto/tls"
	"fmt"
	"io"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/acmacalister/portless/internal/pages"
	"github.com/acmacalister/portless/internal/types"
	"github.com/acmacalister/portless/internal/utils"
)

// PortlessHeader is the HTTP response header the proxy sets on every response
// to identify itself. Clients can check for this header to detect whether a
// request was served through portless.
const PortlessHeader = "X-Portless"

const portlessHopsHeader = "X-Portless-Hops"

const maxProxyHops = 5

func getRequestHost(r *http.Request) string {
	if r.Host != "" {
		return r.Host
	}
	return ""
}

func buildForwardedHeaders(r *http.Request, isTLS bool) map[string]string {
	headers := make(map[string]string)
	remoteAddr := r.RemoteAddr
	if host, _, err := net.SplitHostPort(remoteAddr); err == nil {
		remoteAddr = host
	}
	proto := "http"
	defaultPort := "80"
	if isTLS {
		proto = "https"
		defaultPort = "443"
	}
	hostHeader := getRequestHost(r)

	if existing := r.Header.Get("X-Forwarded-For"); existing != "" {
		headers["X-Forwarded-For"] = existing + ", " + remoteAddr
	} else {
		headers["X-Forwarded-For"] = remoteAddr
	}
	if existing := r.Header.Get("X-Forwarded-Proto"); existing != "" {
		headers["X-Forwarded-Proto"] = existing
	} else {
		headers["X-Forwarded-Proto"] = proto
	}
	if existing := r.Header.Get("X-Forwarded-Host"); existing != "" {
		headers["X-Forwarded-Host"] = existing
	} else {
		headers["X-Forwarded-Host"] = hostHeader
	}
	if existing := r.Header.Get("X-Forwarded-Port"); existing != "" {
		headers["X-Forwarded-Port"] = existing
	} else {
		parts := strings.SplitN(hostHeader, ":", 2)
		if len(parts) == 2 {
			headers["X-Forwarded-Port"] = parts[1]
		} else {
			headers["X-Forwarded-Port"] = defaultPort
		}
	}
	return headers
}

func findRoute(routes []types.RouteInfo, host string) *types.RouteInfo {
	for i := range routes {
		if routes[i].Hostname == host {
			return &routes[i]
		}
	}
	for i := range routes {
		if strings.HasSuffix(host, "."+routes[i].Hostname) {
			return &routes[i]
		}
	}
	return nil
}

func isWebSocketUpgrade(r *http.Request) bool {
	return strings.EqualFold(r.Header.Get("Upgrade"), "websocket")
}

func handleWebSocketUpgrade(w http.ResponseWriter, r *http.Request, route *types.RouteInfo, isTLS bool, hops int) {
	backend, err := net.Dial("tcp", fmt.Sprintf("127.0.0.1:%d", route.Port))
	if err != nil {
		http.Error(w, "Bad Gateway", http.StatusBadGateway)
		return
	}
	defer func() { _ = backend.Close() }()

	hijacker, ok := w.(http.Hijacker)
	if !ok {
		http.Error(w, "WebSocket not supported", 500)
		return
	}

	clientConn, clientBuf, err := hijacker.Hijack()
	if err != nil {
		http.Error(w, "WebSocket hijack failed", 500)
		return
	}
	defer func() { _ = clientConn.Close() }()

	forwardedHeaders := buildForwardedHeaders(r, isTLS)

	var reqBuf strings.Builder
	reqBuf.WriteString(fmt.Sprintf("%s %s HTTP/1.1\r\n", r.Method, r.URL.RequestURI()))
	for k, vv := range r.Header {
		if strings.HasPrefix(k, ":") {
			continue
		}
		for _, v := range vv {
			reqBuf.WriteString(fmt.Sprintf("%s: %s\r\n", k, v))
		}
	}
	for k, v := range forwardedHeaders {
		reqBuf.WriteString(fmt.Sprintf("%s: %s\r\n", k, v))
	}
	reqBuf.WriteString(fmt.Sprintf("%s: %d\r\n", portlessHopsHeader, hops+1))
	reqBuf.WriteString("\r\n")

	_, _ = backend.Write([]byte(reqBuf.String()))

	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		_, _ = io.Copy(backend, clientBuf)
		if tc, ok := backend.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()

	go func() {
		defer wg.Done()
		_, _ = io.Copy(clientConn, backend)
		if tc, ok := clientConn.(*net.TCPConn); ok {
			_ = tc.CloseWrite()
		}
	}()

	wg.Wait()
}

// ProxyServer wraps an http.Server and its listener for clean lifecycle management.
type ProxyServer struct {
	server   *http.Server
	listener net.Listener
}

// Serve starts accepting connections. Blocks until the server is closed.
func (ps *ProxyServer) Serve() error {
	return ps.server.Serve(ps.listener)
}

// Close stops the server.
func (ps *ProxyServer) Close() error {
	return ps.server.Close()
}

// Listener returns the underlying listener (for getting the address).
func (ps *ProxyServer) Listener() net.Listener {
	return ps.listener
}

// Addr returns the server's listen address.
func (ps *ProxyServer) Addr() net.Addr {
	return ps.listener.Addr()
}

// OnError sets the server error callback (for EADDRINUSE etc).
func (ps *ProxyServer) OnError(handler func(error)) {
	ps.server.ErrorLog = nil
}

// CreateProxyServer creates a proxy server but does not start it.
// Call Serve() to begin accepting connections.
func CreateProxyServer(options types.ProxyServerOptions) (*ProxyServer, error) {
	onError := options.OnError
	if onError == nil {
		onError = func(msg string) { fmt.Println(msg) }
	}
	isTLS := options.TLS != nil

	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(PortlessHeader, "1")

		routes := options.GetRoutes()
		host := strings.SplitN(getRequestHost(r), ":", 2)[0]

		if host == "" {
			w.Header().Set("Content-Type", "text/plain")
			w.WriteHeader(400)
			_, _ = w.Write([]byte("Missing Host header"))
			return
		}

		hops, _ := strconv.Atoi(r.Header.Get(portlessHopsHeader))
		if hops >= maxProxyHops {
			onError(fmt.Sprintf("Loop detected for %s: request has passed through portless %d times. "+
				"This usually means a backend is proxying back through portless without rewriting "+
				"the Host header. If you use Vite/webpack proxy, set changeOrigin: true.", host, hops))
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(508)
			_, _ = w.Write([]byte(pages.RenderPage(508, "Loop Detected",
				`<div class="content"><p class="desc">This request has passed through portless `+
					strconv.Itoa(hops)+` times. This usually means a dev server (Vite, webpack, etc.) `+
					`is proxying requests back through portless without rewriting the Host header.</p>`+
					`<div class="section"><p class="label">Fix: add changeOrigin to your proxy config</p>`+
					`<pre class="terminal">proxy: {
  "/api": {
    target: "http://&lt;backend&gt;.localhost:&lt;port&gt;",
    changeOrigin: true,
  },
}</pre></div></div>`)))
			return
		}

		route := findRoute(routes, host)
		if route == nil {
			safeHost := utils.EscapeHTML(host)
			routesList := ""
			if len(routes) > 0 {
				items := ""
				for _, rt := range routes {
					items += fmt.Sprintf(`<li><a href="%s" class="card-link"><span class="name">%s</span><span class="meta"><code class="port">localhost:%d</code><span class="arrow">%s</span></span></a></li>`,
						utils.EscapeHTML(utils.FormatURL(rt.Hostname, options.ProxyPort, isTLS)),
						utils.EscapeHTML(rt.Hostname),
						rt.Port,
						pages.ArrowSVG)
				}
				routesList = `<div class="section"><p class="label">Active apps</p><ul class="card">` + items + `</ul></div>`
			} else {
				routesList = `<p class="empty">No apps running.</p>`
			}
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(404)
			_, _ = w.Write([]byte(pages.RenderPage(404, "Not Found",
				`<div class="content"><p class="desc">No app registered for <strong>`+safeHost+`</strong></p>`+
					routesList+
					`<div class="section"><div class="terminal"><span class="prompt">$ </span>portless `+
					strings.Replace(safeHost, ".localhost", "", 1)+` your-command</div></div></div>`)))
			return
		}

		if isWebSocketUpgrade(r) {
			handleWebSocketUpgrade(w, r, route, isTLS, hops)
			return
		}

		forwardedHeaders := buildForwardedHeaders(r, isTLS)
		proxyReq, err := http.NewRequest(r.Method, fmt.Sprintf("http://127.0.0.1:%d%s", route.Port, r.URL.RequestURI()), r.Body)
		if err != nil {
			w.WriteHeader(502)
			return
		}
		for k, vv := range r.Header {
			if strings.HasPrefix(k, ":") {
				continue
			}
			for _, v := range vv {
				proxyReq.Header.Add(k, v)
			}
		}
		for k, v := range forwardedHeaders {
			proxyReq.Header.Set(k, v)
		}
		proxyReq.Header.Set(portlessHopsHeader, strconv.Itoa(hops+1))

		client := &http.Client{
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
		resp, err := client.Do(proxyReq)
		if err != nil {
			onError(fmt.Sprintf("Proxy error for %s: %s", getRequestHost(r), err.Error()))
			detail := "The target app may not be running."
			if strings.Contains(err.Error(), "connection refused") {
				detail = "The target app is not responding. It may have crashed."
			}
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(502)
			_, _ = w.Write([]byte(pages.RenderPage(502, "Bad Gateway",
				`<div class="content"><p class="desc">`+utils.EscapeHTML(detail)+`</p></div>`)))
			return
		}
		defer func() { _ = resp.Body.Close() }()

		for k, vv := range resp.Header {
			if isTLS && strings.EqualFold(k, "connection") {
				continue
			}
			if isTLS && strings.EqualFold(k, "keep-alive") {
				continue
			}
			if isTLS && strings.EqualFold(k, "transfer-encoding") {
				continue
			}
			for _, v := range vv {
				w.Header().Add(k, v)
			}
		}
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})

	handler := http.Handler(mux)
	server := &http.Server{Handler: handler}

	if isTLS {
		tlsConfig := &tls.Config{
			NextProtos: []string{"h2", "http/1.1"},
		}
		cert, err := tls.X509KeyPair(options.TLS.Cert, options.TLS.Key)
		if err == nil {
			tlsConfig.Certificates = []tls.Certificate{cert}
		}
		if options.TLS.GetCertificate != nil {
			tlsConfig.GetCertificate = options.TLS.GetCertificate
		}

		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", options.ProxyPort))
		if err != nil {
			return nil, err
		}

		wrappedLn := &peekListener{
			Listener:  ln,
			tlsConfig: tlsConfig,
		}

		server.TLSConfig = tlsConfig
		return &ProxyServer{server: server, listener: wrappedLn}, nil
	}

	ln, err := net.Listen("tcp", fmt.Sprintf(":%d", options.ProxyPort))
	if err != nil {
		return nil, err
	}
	return &ProxyServer{server: server, listener: ln}, nil
}

type peekListener struct {
	net.Listener
	tlsConfig *tls.Config
}

func (pl *peekListener) Accept() (net.Conn, error) {
	conn, err := pl.Listener.Accept()
	if err != nil {
		return nil, err
	}

	br := bufio.NewReader(conn)
	firstByte, err := br.Peek(1)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}

	wrappedConn := &prefixConn{Conn: conn, reader: br}

	if firstByte[0] == 0x16 {
		tlsConn := tls.Server(wrappedConn, pl.tlsConfig)
		return tlsConn, nil
	}
	return wrappedConn, nil
}

type prefixConn struct {
	net.Conn
	reader *bufio.Reader
}

func (c *prefixConn) Read(b []byte) (int, error) {
	return c.reader.Read(b)
}
