package portless

import (
	"context"
	"net/http"
	"os"
	"strings"
)

type ctxKey struct{}

// Info holds portless proxy metadata extracted from an incoming request.
type Info struct {
	// PublicURL is the externally reachable URL assigned by portless
	// (e.g. "https://myapp.localhost"). Sourced from the PORTLESS_URL
	// environment variable.
	PublicURL string

	// ClientIP is the real client IP address extracted from the first
	// entry in the X-Forwarded-For header.
	ClientIP string

	// Proto is the original protocol ("http" or "https") from the
	// X-Forwarded-Proto header.
	Proto string

	// Host is the original hostname from the X-Forwarded-Host header
	// (e.g. "myapp.localhost").
	Host string

	// BehindProxy is true when the request arrived through the portless
	// reverse proxy, detected via the X-Portless: 1 header.
	BehindProxy bool
}

// Enabled reports whether the process is running under portless.
// It checks for the presence of the PORTLESS_URL environment variable.
func Enabled() bool {
	return os.Getenv("PORTLESS_URL") != ""
}

// URL returns the public URL assigned by portless, or fallback if the
// process is not running under portless.
func URL(fallback string) string {
	if u := os.Getenv("PORTLESS_URL"); u != "" {
		return u
	}
	return fallback
}

// Addr returns the listen address from the PORT and HOST environment
// variables set by portless. If PORT is not set, fallback is returned.
//
// Example:
//
//	http.ListenAndServe(portless.Addr(":8080"), handler)
func Addr(fallback string) string {
	port := os.Getenv("PORT")
	if port == "" {
		return fallback
	}
	host := os.Getenv("HOST")
	if host == "" {
		host = "127.0.0.1"
	}
	return host + ":" + port
}

// FromContext retrieves the [Info] stored by [Middleware] from the
// request context. The second return value is false if the middleware
// has not run.
func FromContext(ctx context.Context) (Info, bool) {
	info, ok := ctx.Value(ctxKey{}).(Info)
	return info, ok
}

// Middleware is an [http.Handler] middleware that extracts portless proxy
// headers into the request context. Use [FromContext] in downstream
// handlers to access the extracted [Info].
//
// The middleware is safe to use when the app is not running behind
// portless — [Info.BehindProxy] will be false and all header-derived
// fields will be empty.
//
// It works with any router that accepts the standard
// func(http.Handler) http.Handler signature, including chi, gorilla/mux,
// and the standard library.
func Middleware(next http.Handler) http.Handler {
	publicURL := os.Getenv("PORTLESS_URL")

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		info := Info{
			PublicURL:    publicURL,
			BehindProxy: r.Header.Get("X-Portless") == "1",
			Proto:       r.Header.Get("X-Forwarded-Proto"),
			Host:        r.Header.Get("X-Forwarded-Host"),
		}
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			info.ClientIP = strings.TrimSpace(strings.Split(xff, ",")[0])
		}
		ctx := context.WithValue(r.Context(), ctxKey{}, info)
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
