#!/usr/bin/env bash
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/.." && pwd)"
BIN_DIR="$ROOT/.tools/bin"
BIN="$BIN_DIR/ward"
STAMP_FILE="$BIN_DIR/ward.sha256"
LOCK_DIR="$BIN_DIR/.ward.lock"

if [[ -x "$BIN" && -f "$STAMP_FILE" ]]; then
    if [[ -z "$(find "$ROOT/v/ward" "$ROOT/rust-toolchain.toml" -newer "$STAMP_FILE" -print -quit 2>/dev/null)" ]]; then
        exec "$BIN" "$@"
    fi
fi

compute_stamp() {
    local hasher="shasum -a 256"
    if command -v sha256sum >/dev/null 2>&1; then
        hasher="sha256sum"
    fi
    (
        cd "$ROOT"
        find v/ward/Cargo.toml v/ward/src rust-toolchain.toml -type f 2>/dev/null \
            | LC_ALL=C sort \
            | xargs $hasher \
            | $hasher \
            | awk '{print $1}'
    )
}

STAMP="$(compute_stamp)"
if [[ -x "$BIN" && -f "$STAMP_FILE" && "$(cat "$STAMP_FILE")" == "$STAMP" ]]; then
    touch "$STAMP_FILE" 2>/dev/null || true
    exec "$BIN" "$@"
fi

mkdir -p "$BIN_DIR"
while ! mkdir "$LOCK_DIR" 2>/dev/null; do
    if [[ -f "$LOCK_DIR/pid" ]]; then
        holder="$(cat "$LOCK_DIR/pid" 2>/dev/null || true)"
        if [[ -n "$holder" ]] && ! kill -0 "$holder" 2>/dev/null; then
            rm -rf "$LOCK_DIR"
            continue
        fi
    fi
    sleep 0.05
done
echo "$$" > "$LOCK_DIR/pid"
trap 'rm -rf "$LOCK_DIR"' EXIT

if [[ ! -x "$BIN" || ! -f "$STAMP_FILE" || "$(cat "$STAMP_FILE")" != "$STAMP" ]]; then
    cargo build -q --profile ward -p v-ward --bin ward --manifest-path "$ROOT/Cargo.toml"
    cp "$ROOT/target/ward/ward" "$BIN.tmp.$$"
    chmod +x "$BIN.tmp.$$"
    mv -f "$BIN.tmp.$$" "$BIN"
    printf '%s\n' "$STAMP" > "$STAMP_FILE"
fi

rm -rf "$LOCK_DIR"
trap - EXIT

exec "$BIN" "$@"
