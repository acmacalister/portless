#!/usr/bin/env bash
set -euo pipefail

if [ $# -ne 1 ]; then
  echo "Usage: $0 <version>"
  echo "  version: semver tag (e.g. v0.1.0, v1.0.0)"
  exit 1
fi

VERSION="$1"

if [[ ! "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[a-zA-Z0-9.]+)?$ ]]; then
  echo "Error: version must match vMAJOR.MINOR.PATCH (e.g. v0.1.0)"
  exit 1
fi

echo "==> Running tests..."
go test ./... -count=1

echo "==> Running lint..."
golangci-lint run ./...

echo "==> Tagging $VERSION..."
git tag -a "$VERSION" -m "Release $VERSION"

echo "==> Pushing tag..."
git push origin "$VERSION"

echo ""
echo "Done. GitHub Actions will build and publish the release."
echo "  https://github.com/acmacalister/portless/actions"
