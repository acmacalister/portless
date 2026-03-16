// Package portless provides middleware and helpers for Go applications
// running behind the portless reverse proxy.
//
// Use [Addr] to resolve the listen address, [Middleware] to extract proxy
// headers into request context, and [FromContext] to access them in handlers.
package portless
