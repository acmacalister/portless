package types

import "crypto/tls"

// RouteInfo describes a hostname-to-port mapping used by the proxy to forward
// requests. The proxy matches incoming Host headers against Hostname and
// forwards traffic to 127.0.0.1:Port.
type RouteInfo struct {
	Hostname string `json:"hostname"`
	Port     int    `json:"port"`
}

// TLSConfig holds the TLS material needed by the proxy server.
// Cert and Key are PEM-encoded. GetCertificate, when set, provides
// per-hostname certificates via SNI.
type TLSConfig struct {
	Cert           []byte
	Key            []byte
	GetCertificate func(*tls.ClientHelloInfo) (*tls.Certificate, error)
}

// ProxyServerOptions configures a new proxy server created with
// [proxy.CreateProxyServer].
type ProxyServerOptions struct {
	// GetRoutes returns the current set of active routes.
	GetRoutes func() []RouteInfo
	// ProxyPort is the port the proxy listens on.
	ProxyPort int
	// OnError is called with a human-readable message when a proxy error occurs.
	OnError func(message string)
	// TLS enables HTTPS when non-nil.
	TLS *TLSConfig
}
