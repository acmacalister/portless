# portless

Replace port numbers with stable, named `.localhost` URLs for local development.

Instead of remembering `localhost:3000`, `localhost:3001`, `localhost:4200`, use:

```
myapp.localhost
backend.localhost
dashboard.localhost
```

portless runs a local HTTP/HTTPS reverse proxy that routes requests by hostname to the correct port on `127.0.0.1`. Names are derived automatically from your project or assigned explicitly.

## Install

### Homebrew (macOS / Linux)

```sh
brew install acmacalister/tap/portless
```

### Debian / Ubuntu

Download the `.deb` from the [latest release](https://github.com/acmacalister/portless/releases):

```sh
sudo dpkg -i portless_*.deb
```

### Arch Linux

Install the `portless-bin` package from the AUR:

```sh
yay -S portless-bin
```

### Go

```sh
go install github.com/acmacalister/portless/cmd/portless@latest
```

### From source

```sh
git clone https://github.com/acmacalister/portless.git
cd portless
go build -o portless ./cmd/portless/
```

## Go SDK

Use portless as a library in Go applications:

```sh
go get github.com/acmacalister/portless/pkg/portless
```

```go
import "github.com/acmacalister/portless/pkg/portless"

// Resolve listen address (reads PORT/HOST env vars set by portless)
addr := portless.Addr(":8080")

// Wrap your handler with portless middleware
handler := portless.Middleware(mux)

// Access proxy info in handlers
info, ok := portless.FromContext(r.Context())
if ok && info.BehindProxy {
    log.Println("Public URL:", info.PublicURL)
}
```

Zero dependencies beyond the standard library. Works with chi, gorilla/mux, and any router that accepts standard `func(http.Handler) http.Handler` middleware.

## Quick start

```sh
# Start the proxy (runs as a background daemon)
portless proxy start

# Run your app through the proxy
portless myapp npm run dev
# -> http://myapp.localhost:1355

# Or let portless infer the name from package.json / git
portless run npm run dev
# -> http://my-project.localhost:1355
```

portless assigns a free port, sets `PORT` and `HOST` environment variables, and registers a route so the proxy can forward `myapp.localhost` to your app.

## HTTPS

```sh
# Start with HTTPS + HTTP/2
portless proxy start --https

# Trust the local CA (one-time, adds to system keychain)
portless trust
```

With HTTPS enabled, portless generates a local CA and per-hostname TLS certificates automatically. Browsers will show a green lock for `https://myapp.localhost`.

## Usage

```
portless proxy start              Start the proxy (background daemon)
portless proxy start --https      Start with HTTPS/HTTP2
portless proxy stop               Stop the proxy
portless <name> <cmd>             Run your app through the proxy
portless run <cmd>                Infer name from project, run through proxy
portless get <name>               Print URL for a service
portless alias <name> <port>      Register a static route
portless list                     Show active routes
portless trust                    Add local CA to system trust store
portless hosts sync               Add routes to /etc/hosts
portless hosts clean              Remove portless entries from /etc/hosts
```

### Named mode

```sh
portless myapp next dev
```

Registers `myapp.localhost`, finds a free port, sets `PORT=<port>` and `HOST=127.0.0.1`, then runs `next dev` with those environment variables.

### Auto mode

```sh
portless run next dev
```

Infers the project name from `package.json` (stripping scoped prefixes) or the git root directory name, then behaves like named mode.

### Aliases

```sh
portless alias my-postgres 5432
portless alias --remove my-postgres
```

Registers a permanent route without running a command. Useful for databases and other long-running services.

### Getting URLs

```sh
portless get backend
# https://backend.localhost:1355
```

Useful in scripts or `.env` files to reference other services.

## Environment variables

| Variable | Description |
|---|---|
| `PORTLESS_PORT` | Override the default proxy port (default: `1355`) |
| `PORTLESS_APP_PORT` | Use a fixed port for the app instead of auto-assigned |
| `PORTLESS_HTTPS` | Set to `1` or `true` to always enable HTTPS |
| `PORTLESS_SYNC_HOSTS` | Set to `1` to auto-sync routes to `/etc/hosts` |
| `PORTLESS=0` or `PORTLESS=skip` | Run command directly without the proxy |

## How it works

1. **Proxy** listens on a single port (default 1355) and inspects the `Host` header of each request.
2. **Routes** are stored in a JSON file with file locking. Each route maps a `.localhost` hostname to a `127.0.0.1` port.
3. **Apps** are started with `PORT` and `HOST` environment variables. Framework-specific flags (`--port`, `--strictPort`, `--host`) are injected automatically for Vite, Astro, Angular, Expo, and React Router.
4. **WebSocket** connections are upgraded and proxied transparently.
5. **Loop detection** prevents infinite proxy loops via hop counting headers.
6. **TLS** uses a local CA with per-hostname certificates generated on demand via SNI.

## Framework support

portless automatically injects port and host flags for:

- **Vite** / **React Router** -- `--port <port> --strictPort --host 127.0.0.1`
- **Astro** -- `--port <port> --host 127.0.0.1`
- **Angular** (`ng`) -- `--port <port> --host 127.0.0.1`
- **Expo** -- `--port <port> --host localhost`

Other frameworks work through the `PORT` and `HOST` environment variables.

## Platform support

portless supports **macOS** and **Linux** (amd64, arm64). Windows is not supported due to the use of Unix process management, signals, and `/etc/hosts`.

## Releasing

Releases are automated with [GoReleaser](https://goreleaser.com/) and GitHub Actions. To create a release:

```sh
./scripts/release.sh v0.1.0
```

This validates the version, runs tests and lint, creates a git tag, and pushes it. GitHub Actions then builds binaries and publishes the release with Homebrew tap, `.deb`, and AUR packages.

## Development

```sh
go build -o portless ./cmd/portless/    # Build
go test ./... -count=1                  # Test
golangci-lint run ./...                 # Lint
```

## License

MIT
