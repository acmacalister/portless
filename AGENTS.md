# AGENTS.md

## Project Overview

portless is a CLI tool that replaces port numbers with stable, named `.localhost` URLs for local development. It runs an HTTP/HTTPS reverse proxy that routes requests by hostname to the correct local port.

Written in Go. Single binary at `cmd/portless/main.go`. All internal packages live under `internal/`.

## Build

```sh
go build -o portless ./cmd/portless/
```

The project **must** build with zero errors before any change is considered complete.

## Tests

Tests use [github.com/stretchr/testify](https://github.com/stretchr/testify). Use `assert` for value comparisons and `require` for fatal preconditions (e.g., setup failures that make the rest of the test meaningless).

```sh
go test ./... -count=1
```

**All tests must pass before any change is considered complete.**

Every code change must include corresponding tests. New exported functions require tests. Bug fixes require a regression test.

### Test conventions

- Use `t.Run(...)` subtests for grouping related cases.
- Use `t.TempDir()` for filesystem tests (auto-cleaned).
- Use `require.NoError` when failure should abort the test; `assert.Equal` / `assert.Contains` for checks that should continue.
- Use `httptest.NewServer` for proxy/HTTP tests with real TCP listeners on ephemeral ports (`:0`).
- Do not mock unless absolutely necessary; prefer real implementations with temp dirs and ephemeral ports.

## Linting

```sh
golangci-lint run ./...
```

**golangci-lint must report zero issues before any change is considered complete.**

Key rules enforced:

- **errcheck**: All error return values must be handled. Use `_ =` to explicitly ignore errors that are intentionally discarded (e.g., best-effort `w.Write()` in HTTP handlers, `defer` cleanup calls).
- **staticcheck ST1005**: Error strings must not be capitalized or end with punctuation.
- **staticcheck ST1013**: Use `net/http` status constants (e.g., `http.StatusBadGateway`) instead of raw integers in `http.Error` calls.
- **staticcheck S1021**: Merge `var x *T` followed by `x = &T{...}` into `x := &T{...}`.

For `defer Close()` patterns, wrap in a closure to satisfy errcheck:

```go
defer func() { _ = resp.Body.Close() }()
```

## Project Structure

```
cmd/portless/          Entry point (main.go)
internal/
  auto/                Project name inference, hostname sanitization, worktree detection
  certs/               TLS certificate generation (CA + per-host), system trust store
  cli/                 CLI command dispatch and argument parsing
  cliutil/             Port discovery, framework flag injection, process spawning, state dir
  hosts/               /etc/hosts file management (managed block insert/remove)
  pages/               HTML error page rendering (404, 502, 508)
  proxy/               HTTP/HTTPS reverse proxy with WebSocket support, loop detection
  routes/              Route store (JSON file with file locking)
  types/               Shared type definitions
  utils/               Hostname parsing, URL formatting, HTML escaping
```

## Code Style

- Go standard formatting (gofmt/goimports).
- Tabs for indentation.
- No unnecessary comments; only add comments to explain *why*, not *what*.
- Error strings are lowercase and do not end with punctuation (per Go conventions).
- Explicitly ignore intentionally-discarded errors with `_ =` rather than leaving them unchecked.
- Follow existing patterns in neighboring code. Read similar files before writing new code.

## Dependencies

The project has minimal dependencies by design. Do not add new dependencies without strong justification. Current dependencies:

- `github.com/stretchr/testify` (test only)
- Standard library for everything else

## Module Path

`github.com/acmacalister/portless`

## Common Commands

```sh
go build -o portless ./cmd/portless/   # Build
go test ./... -count=1                  # Test
golangci-lint run ./...                 # Lint
go mod tidy                             # Tidy deps after changes
```
