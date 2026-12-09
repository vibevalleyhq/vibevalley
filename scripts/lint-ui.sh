#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

echo "=== 1/4: cmd/ward guard (layer DAG + MyGo 1.0 component idioms + stale path check) ==="
go run ./cmd/ward guard

echo "=== 2/4: cmd/ward docs (markdown links + budget check) ==="
go run ./cmd/ward docs

echo "=== 3/4: cmd/ward doctor --strict (800-line file hotspot ratchet) ==="
go run ./cmd/ward doctor --strict

echo "=== 4/4: mygo vet (desktop + mobile) ==="
just mygo-vet

echo "=== UI & MyGo 1.0 Lint: ALL CHECKS PASSED ==="
