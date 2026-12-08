# VibeValley (MyGo + macOS Island) task runner.

set shell := ["bash", "-euo", "pipefail", "-c"]

export CGO_ENABLED := "0"

default:
    @just --list --unsorted

# ── check / test / governance ────────────────────────────────────────────────

[group('check')]
check:
    go vet ./...
    go run ./cmd/ward guard
    go run ./cmd/ward modernize
    go test ./...

[group('check')]
test *args:
    go test {{ args }} ./...

[group('check')]
race *args:
    CGO_ENABLED=1 go test -race {{ args }} ./...

[group('check')]
ward *args:
    go run ./cmd/ward {{ args }}

[group('check')]
fmt:
    gofmt -w cmd internal kit assets tests

# ── build / run ──────────────────────────────────────────────────────────────

[group('dev')]
build:
    go build ./cmd/vibevalley ./cmd/vibevalley-server ./cmd/vibevalley-cli ./cmd/ward

[group('dev')]
dev:
    go run ./cmd/vibevalley

[group('dev')]
dev-server:
    go run ./cmd/vibevalley-server

# ── macOS notch island companion (Swift) ─────────────────────────────────────

[group('island')]
island-build:
    swift build -c release --package-path apps/island

[group('island')]
island-test:
    swift test --package-path apps/island
