# VibeValley (MyGo + macOS Island) task runner.

set shell := ["bash", "-euo", "pipefail", "-c"]

export CGO_ENABLED := "0"
mygo_cli := 'go run "github.com/egoist/mygo/cmd/mygo@$(go list -m -f {{.Version}} github.com/egoist/mygo)"'

default:
    @just --list --unsorted

# ── check / test / governance ────────────────────────────────────────────────

[group('check')]
check:
    go vet ./...
    {{ mygo_cli }} i18n check -generated .
    {{ mygo_cli }} vet .
    {{ mygo_cli }} vet cmd/vibevalley-mobile
    go run ./cmd/ward all --strict
    go test -vet=off ./...

[group('check')]
setup:
    go mod download
    go version
    @command -v swift >/dev/null && swift --version | head -n 1 || echo "swift: not installed (macOS island skipped)"

[group('check')]
doctor *args:
    go run ./cmd/ward doctor {{ args }}

[group('check')]
i18n-gen:
    {{ mygo_cli }} generate .

[group('check')]
i18n-check:
    {{ mygo_cli }} i18n check -generated .

[group('check')]
mygo-vet:
    {{ mygo_cli }} vet .
    {{ mygo_cli }} vet cmd/vibevalley-mobile

[group('check')]
lint-ui:
    ./scripts/lint-ui.sh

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
sqlc:
    sqlc generate

[group('check')]
fmt:
    gofmt -w cmd gui internal kit pkg assets tests

# ── build / run ──────────────────────────────────────────────────────────────

[group('dev')]
build:
    go build ./cmd/vibevalley ./cmd/vibevalley-mobile ./cmd/vibevalley-server ./cmd/vibevalley-cli ./cmd/ward

[group('dev')]
dev:
    go run ./cmd/vibevalley

[group('dev')]
dev-server:
    go run ./cmd/vibevalley-server

# ── mobile companion (MyGo iOS / Android) ────────────────────────────────────

[group('mobile')]
mobile-build-sim:
    {{ mygo_cli }} build -platform ios/simulator cmd/vibevalley-mobile

[group('mobile')]
mobile-dev device="iPhone Duo":
    {{ mygo_cli }} dev -platform ios -device "{{ device }}" cmd/vibevalley-mobile

# ── macOS notch island companion (Swift) ─────────────────────────────────────

[group('island')]
island-build:
    swift build -c release --package-path apps/island

[group('island')]
island-test:
    swift test --package-path apps/island

# ── macOS .app packaging & local self-hosting install ────────────────────────

[group('release')]
package-mac channel="release" version="" update_feed="":
    #!/usr/bin/env bash
    set -euo pipefail
    CHANNEL="{{ channel }}"
    case "${CHANNEL}" in
      release)
        BUNDLE_NAME="VibeValley"
        BUNDLE_ID="dev.vibevalley.app"
        ;;
      beta)
        BUNDLE_NAME="VibeValley-Beta"
        BUNDLE_ID="dev.vibevalley.app.beta"
        ;;
      alpha)
        BUNDLE_NAME="VibeValley-Alpha"
        BUNDLE_ID="dev.vibevalley.app.alpha"
        ;;
      dev)
        BUNDLE_NAME="VibeValley-Dev"
        BUNDLE_ID="dev.vibevalley.app.dev"
        ;;
      *)
        echo "Unsupported channel: ${CHANNEL} (expected release, beta, alpha, or dev)" >&2
        exit 1
        ;;
    esac

    VERSION="{{ version }}"
    if [ -z "${VERSION}" ]; then
      VERSION="$(go run ./cmd/ward pkg default-version -mygo-json mygo.json -channel "${CHANNEL}")"
    fi
    SHORT_VERSION="${VERSION%%-*}"
    UPDATE_FEED="{{ update_feed }}"

    APP_DIR="dist/${BUNDLE_NAME}.app"
    MACOS_DIR="${APP_DIR}/Contents/MacOS"
    RES_DIR="${APP_DIR}/Contents/Resources"
    rm -rf "${APP_DIR}"
    mkdir -p "${MACOS_DIR}" "${RES_DIR}"

    echo "==> Building Go desktop binary (CGO_ENABLED=0, embeds server + CLI) for ${BUNDLE_NAME} ${VERSION}..."
    BUILD_TAGS=""
    if [ "${CHANNEL}" = "release" ]; then
      BUILD_TAGS="-tags mygo_noinspector"
    fi
    CGO_ENABLED=0 go build ${BUILD_TAGS} -trimpath -ldflags="-s -w" -o "${MACOS_DIR}/vibevalley" ./cmd/vibevalley

    echo "==> Building macOS Swift Island helper (release)..."
    swift build -c release --package-path apps/island
    cp apps/island/.build/release/VibeValleyIsland "${MACOS_DIR}/VibeValleyIsland"

    echo "==> Bundling libghostty-vt.dylib for official mygo/plugins/terminal..."
    MYGO_DIR="$(go list -m -f '{{{{.Dir}}' github.com/egoist/mygo)"
    ARCH="$(uname -m)"
    if [ "${ARCH}" = "x86_64" ]; then ARCH="amd64"; fi
    TARGET="darwin-${ARCH}"
    MANIFEST="${MYGO_DIR}/plugins/terminal/mygo-plugin.json"
    read -r LIB_NAME LIB_SHA LIB_URL < <(go run ./cmd/ward pkg terminal-lib -manifest "${MANIFEST}" -target "${TARGET}")
    NATIVE_CACHE_DIR="${VIBEVALLEY_NATIVE_CACHE_DIR:-${HOME}/Library/Caches/mygo/natives}"
    CACHE_FILE="${NATIVE_CACHE_DIR}/${LIB_SHA}/${LIB_NAME}"
    if [ ! -f "${CACHE_FILE}" ]; then
      mkdir -p "$(dirname "${CACHE_FILE}")"
      curl -fsSL "${LIB_URL}" -o "${CACHE_FILE}.tmp"
      echo "${LIB_SHA}  ${CACHE_FILE}.tmp" | shasum -a 256 -c - >/dev/null
      mv "${CACHE_FILE}.tmp" "${CACHE_FILE}"
    fi
    cp "${CACHE_FILE}" "${RES_DIR}/${LIB_NAME}"

    echo "==> Generating AppIcon.icns from assets/brand/appicon-${CHANNEL}.png..."
    ICON_SRC="assets/brand/appicon-${CHANNEL}.png"
    ICONSET_DIR="$(mktemp -d)/AppIcon.iconset"
    mkdir -p "${ICONSET_DIR}"
    for sz in 16 32 128 256 512; do
      sips -z "${sz}" "${sz}" "${ICON_SRC}" --out "${ICONSET_DIR}/icon_${sz}x${sz}.png" >/dev/null
      sz2=$((sz * 2))
      sips -z "${sz2}" "${sz2}" "${ICON_SRC}" --out "${ICONSET_DIR}/icon_${sz}x${sz}@2x.png" >/dev/null
    done
    iconutil -c icns "${ICONSET_DIR}" -o "${RES_DIR}/AppIcon.icns"

    FEED_LINE=""
    if [ -n "${UPDATE_FEED}" ]; then
      FEED_LINE="  <key>VibeValleyUpdateFeed</key><string>${UPDATE_FEED}</string>"$'\n'
    fi

    cat > "${APP_DIR}/Contents/Info.plist" <<PLIST
    <?xml version="1.0" encoding="UTF-8"?>
    <!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
    <plist version="1.0">
    <dict>
      <key>CFBundleDevelopmentRegion</key><string>en</string>
      <key>CFBundleDisplayName</key><string>${BUNDLE_NAME}</string>
      <key>CFBundleExecutable</key><string>vibevalley</string>
      <key>CFBundleIconFile</key><string>AppIcon</string>
      <key>CFBundleIdentifier</key><string>${BUNDLE_ID}</string>
      <key>CFBundleInfoDictionaryVersion</key><string>6.0</string>
      <key>CFBundleName</key><string>${BUNDLE_NAME}</string>
      <key>CFBundlePackageType</key><string>APPL</string>
      <key>VibeValleyVersion</key><string>${VERSION}</string>
      <key>CFBundleShortVersionString</key><string>${SHORT_VERSION}</string>
      <key>CFBundleVersion</key><string>${SHORT_VERSION}</string>
      <key>LSMinimumSystemVersion</key><string>14.0</string>
      <key>NSHighResolutionCapable</key><true/>
      <key>NSMicrophoneUsageDescription</key><string>VibeValley uses the microphone for voice dictation and live voice channels.</string>
    ${FEED_LINE}</dict>
    </plist>
    PLIST

    SIGN_ID="${CODESIGN_IDENTITY:--}"
    SIGN_ARGS=(--force --sign "${SIGN_ID}")
    if [ "${SIGN_ID}" != "-" ]; then
      SIGN_ARGS+=(--options runtime --timestamp)
      echo "==> Signing ${APP_DIR} with Developer ID (${SIGN_ID})..."
    else
      echo "==> Ad-hoc signing ${APP_DIR}..."
    fi
    codesign "${SIGN_ARGS[@]}" "${RES_DIR}/${LIB_NAME}"
    for bin in vibevalley VibeValleyIsland; do
      codesign "${SIGN_ARGS[@]}" "${MACOS_DIR}/${bin}"
    done
    codesign "${SIGN_ARGS[@]}" --deep "${APP_DIR}"
    codesign --verify --deep --strict "${APP_DIR}"
    echo "==> Packaged ${APP_DIR} (${VERSION}) successfully."

[group('release')]
install-mac channel="release" version="" update_feed="":
    #!/usr/bin/env bash
    set -euo pipefail
    CHANNEL="{{ channel }}"
    FEED_URL="{{ update_feed }}"
    case "${CHANNEL}" in
      release) BUNDLE_NAME="VibeValley" ;;
      beta) BUNDLE_NAME="VibeValley-Beta" ;;
      alpha)
        BUNDLE_NAME="VibeValley-Alpha"
        if [ -z "${FEED_URL}" ]; then
          FEED_URL="file://${HOME}/.vibevalley-alpha/updates/release.json"
        fi
        ;;
      dev) BUNDLE_NAME="VibeValley-Dev" ;;
      *)
        echo "Unsupported channel: ${CHANNEL} (expected release, beta, alpha, or dev)" >&2
        exit 1
        ;;
    esac
    just package-mac "${CHANNEL}" "{{ version }}" "${FEED_URL}"
    rm -rf "/Applications/${BUNDLE_NAME}.app"
    ditto "dist/${BUNDLE_NAME}.app" "/Applications/${BUNDLE_NAME}.app"
    echo "==> Installed /Applications/${BUNDLE_NAME}.app (launch via: open /Applications/${BUNDLE_NAME}.app)"

[group('release')]
alpha version="":
    #!/usr/bin/env bash
    set -euo pipefail
    OUT_DIR="${HOME}/.vibevalley-alpha/updates"
    FEED_URL="file://${OUT_DIR}/release.json"
    VERSION="{{ version }}"
    if [ -z "${VERSION}" ]; then
      VERSION="$(go run ./cmd/ward pkg next-alpha -feed "${OUT_DIR}/release.json")"
    fi

    just package-mac alpha "${VERSION}" "${FEED_URL}"

    mkdir -p "${OUT_DIR}"
    ARCH="$(uname -m)"
    ZIP_NAME="VibeValley-${VERSION}-${ARCH}.zip"
    ZIP_PATH="${OUT_DIR}/${ZIP_NAME}"
    rm -f "${ZIP_PATH}"
    echo "==> Archiving dist/VibeValley-Alpha.app -> ${ZIP_PATH}..."
    ditto -c -k --sequesterRsrc --keepParent "dist/VibeValley-Alpha.app" "${ZIP_PATH}"

    go run ./cmd/ward pkg release-manifest \
      -out "${OUT_DIR}" \
      -version "${VERSION}" \
      -arch "${ARCH}" \
      -zip "${ZIP_NAME}"

    echo "==> Built ${VERSION}:"
    echo "    App:  dist/VibeValley-Alpha.app"
    echo "    Feed: ${OUT_DIR}/release.json"
