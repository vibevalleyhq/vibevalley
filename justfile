# VibeValley (MyGo + macOS Island) task runner.

set shell := ["bash", "-euo", "pipefail", "-c"]

export CGO_ENABLED := "0"
mygo_cli := "go run github.com/egoist/mygo/cmd/mygo@v1.0.0-beta.6"

default:
    @just --list --unsorted

# ── check / test / governance ────────────────────────────────────────────────

[group('check')]
check:
    go vet ./...
    {{ mygo_cli }} i18n check -generated .
    {{ mygo_cli }} vet .
    go run ./cmd/ward guard
    go run ./cmd/ward modernize
    go test ./...

[group('check')]
i18n-gen:
    {{ mygo_cli }} generate .

[group('check')]
i18n-check:
    {{ mygo_cli }} i18n check -generated .

[group('check')]
mygo-vet:
    {{ mygo_cli }} vet .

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

# ── macOS .app packaging & local self-hosting install ────────────────────────

[group('release')]
package-mac channel="release":
    #!/usr/bin/env bash
    set -euo pipefail
    APP_DIR="dist/VibeValley.app"
    MACOS_DIR="${APP_DIR}/Contents/MacOS"
    RES_DIR="${APP_DIR}/Contents/Resources"
    rm -rf "${APP_DIR}"
    mkdir -p "${MACOS_DIR}" "${RES_DIR}"

    echo "==> Building Go binaries (CGO_ENABLED=0)..."
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${MACOS_DIR}/vibevalley" ./cmd/vibevalley
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${MACOS_DIR}/vibevalley-cli" ./cmd/vibevalley-cli
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o "${MACOS_DIR}/vibevalley-server" ./cmd/vibevalley-server

    echo "==> Building macOS Swift Island helper (release)..."
    swift build -c release --package-path apps/island
    cp apps/island/.build/release/VibeValleyIsland "${MACOS_DIR}/VibeValleyIsland"

    echo "==> Bundling libghostty-vt.dylib for official mygo/plugins/terminal..."
    MYGO_DIR="$(go list -m -f '{{{{.Dir}}' github.com/egoist/mygo)"
    ARCH="$(uname -m)"
    if [ "${ARCH}" = "x86_64" ]; then ARCH="amd64"; fi
    TARGET="darwin-${ARCH}"
    MANIFEST="${MYGO_DIR}/plugins/terminal/mygo-plugin.json"
    read -r LIB_NAME LIB_SHA LIB_URL < <(python3 -c '
    import json, sys
    m = json.load(open(sys.argv[1]))
    f = m["libraries"][0]["files"][sys.argv[2]]
    print(f["name"], f["sha256"], f["url"])
    ' "${MANIFEST}" "${TARGET}")
    CACHE_FILE="${HOME}/Library/Caches/mygo/natives/${LIB_SHA}/${LIB_NAME}"
    if [ ! -f "${CACHE_FILE}" ]; then
      mkdir -p "$(dirname "${CACHE_FILE}")"
      curl -fsSL "${LIB_URL}" -o "${CACHE_FILE}.tmp"
      echo "${LIB_SHA}  ${CACHE_FILE}.tmp" | shasum -a 256 -c - >/dev/null
      mv "${CACHE_FILE}.tmp" "${CACHE_FILE}"
    fi
    cp "${CACHE_FILE}" "${RES_DIR}/${LIB_NAME}"

    echo "==> Generating AppIcon.icns from assets/brand/appicon-{{ channel }}.png..."
    ICON_SRC="assets/brand/appicon-{{ channel }}.png"
    ICONSET_DIR="$(mktemp -d)/AppIcon.iconset"
    mkdir -p "${ICONSET_DIR}"
    for sz in 16 32 128 256 512; do
      sips -z "${sz}" "${sz}" "${ICON_SRC}" --out "${ICONSET_DIR}/icon_${sz}x${sz}.png" >/dev/null
      sz2=$((sz * 2))
      sips -z "${sz2}" "${sz2}" "${ICON_SRC}" --out "${ICONSET_DIR}/icon_${sz}x${sz}@2x.png" >/dev/null
    done
    iconutil -c icns "${ICONSET_DIR}" -o "${RES_DIR}/AppIcon.icns"

    cat > "${APP_DIR}/Contents/Info.plist" <<'PLIST'
    <?xml version="1.0" encoding="UTF-8"?>
    <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
    <plist version="1.0">
    <dict>
      <key>CFBundleDevelopmentRegion</key><string>en</string>
      <key>CFBundleDisplayName</key><string>VibeValley</string>
      <key>CFBundleExecutable</key><string>vibevalley</string>
      <key>CFBundleIconFile</key><string>AppIcon</string>
      <key>CFBundleIdentifier</key><string>dev.vibevalley.app</string>
      <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
      <key>CFBundleName</key><string>VibeValley</string>
      <key>CFBundlePackageType</key><string>APPL</string>
      <key>CFBundleShortVersionString</key><string>0.9.0</string>
      <key>CFBundleVersion</key><string>1</string>
      <key>LSMinimumSystemVersion</key><string>14.0</string>
      <key>NSHighResolutionCapable</key><true/>
      <key>NSMicrophoneUsageDescription</key><string>VibeValley uses the microphone for voice dictation and live voice channels.</string>
    </dict>
    </plist>
    PLIST

    echo "==> Ad-hoc signing ${APP_DIR}..."
    codesign --force --deep --sign - "${APP_DIR}"
    codesign --verify --deep --strict "${APP_DIR}"
    echo "==> Packaged ${APP_DIR} successfully."

[group('release')]
install-mac channel="release": (package-mac channel)
    #!/usr/bin/env bash
    set -euo pipefail
    rm -rf /Applications/VibeValley.app
    cp -R dist/VibeValley.app /Applications/VibeValley.app
    echo "==> Installed /Applications/VibeValley.app (launch via: open /Applications/VibeValley.app)"
