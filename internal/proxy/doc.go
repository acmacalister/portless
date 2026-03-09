// Package proxy implements the portless HTTP/HTTPS reverse proxy.
//
// The proxy listens on a single port, inspects the Host header of each
// incoming request, and forwards it to the matching backend on 127.0.0.1.
// It supports:
//
//   - HTTP/1.1 and HTTP/2 (with TLS)
//   - WebSocket upgrades (transparent connection hijack)
//   - X-Forwarded-* header injection
//   - Loop detection via hop counting (returns 508 on loops)
//   - Per-hostname TLS certificates via SNI
//
// Use [CreateProxyServer] to build a server, then call [ProxyServer.Serve]
// to start accepting connections.
package proxy
