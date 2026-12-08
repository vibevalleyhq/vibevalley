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
package-mac channel="release" version="" update_feed="":
    #!/usr/bin/env bash
    set -euo pipefail
    CHANNEL="{{ channel }}"
    case "${CHANNEL}" in
      release)
        BUNDLE_NAME="VibeValley"
        BUNDLE_ID="dev.vibevalley.app"
        DEFAULT_VERSION="0.9.0"
        ;;
      beta)
        BUNDLE_NAME="VibeValley-Beta"
        BUNDLE_ID="dev.vibevalley.app.beta"
        DEFAULT_VERSION="0.9.0-beta.1"
        ;;
      alpha)
        BUNDLE_NAME="VibeValley-Alpha"
        BUNDLE_ID="dev.vibevalley.app.alpha"
        DEFAULT_VERSION="0.0.1-alpha.1"
        ;;
      dev)
        BUNDLE_NAME="VibeValley-Dev"
        BUNDLE_ID="dev.vibevalley.app.dev"
        DEFAULT_VERSION="0.0.0"
        ;;
      *)
        echo "Unsupported channel: ${CHANNEL} (expected release, beta, alpha, or dev)" >&2
        exit 1
        ;;
    esac

    VERSION="{{ version }}"
    if [ -z "${VERSION}" ]; then
      VERSION="${DEFAULT_VERSION}"
    fi
    SHORT_VERSION="${VERSION%%-*}"
    UPDATE_FEED="{{ update_feed }}"

    APP_DIR="dist/${BUNDLE_NAME}.app"
    MACOS_DIR="${APP_DIR}/Contents/MacOS"
    RES_DIR="${APP_DIR}/Contents/Resources"
    rm -rf "${APP_DIR}"
    mkdir -p "${MACOS_DIR}" "${RES_DIR}"

    echo "==> Building Go binaries (CGO_ENABLED=0) for ${BUNDLE_NAME} ${VERSION}..."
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

    echo "==> Ad-hoc signing ${APP_DIR}..."
    codesign --force --sign - "${RES_DIR}/${LIB_NAME}"
    for bin in vibevalley vibevalley-cli vibevalley-server VibeValleyIsland; do
      codesign --force --sign - "${MACOS_DIR}/${bin}"
    done
    codesign --force --deep --sign - "${APP_DIR}"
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
      VERSION="$(python3 -c '
    import json, os, re, sys
    path = sys.argv[1]
    default = "0.0.1-alpha.1"
    if not os.path.exists(path):
        print(default)
        sys.exit(0)
    try:
        v = json.load(open(path)).get("version", "")
    except Exception:
        print(default)
        sys.exit(0)
    m = re.match(r"^(.+-alpha\.)(\d+)$", v)
    if m:
        print(f"{m.group(1)}{int(m.group(2)) + 1}")
    else:
        print(default)
    ' "${OUT_DIR}/release.json")"
    fi

    just package-mac alpha "${VERSION}" "${FEED_URL}"

    mkdir -p "${OUT_DIR}"
    ARCH="$(uname -m)"
    ZIP_NAME="VibeValley-${VERSION}-${ARCH}.zip"
    ZIP_PATH="${OUT_DIR}/${ZIP_NAME}"
    rm -f "${ZIP_PATH}"
    echo "==> Archiving dist/VibeValley-Alpha.app -> ${ZIP_PATH}..."
    ditto -c -k --sequesterRsrc --keepParent "dist/VibeValley-Alpha.app" "${ZIP_PATH}"

    python3 -c '
    import hashlib, json, os, subprocess, sys
    out_dir, version, arch, zip_name = sys.argv[1:5]
    zip_path = os.path.join(out_dir, zip_name)
    h = hashlib.sha512()
    with open(zip_path, "rb") as f:
        for chunk in iter(lambda: f.read(1024 * 1024), b""):
            h.update(chunk)
    size = os.path.getsize(zip_path)
    notes = subprocess.check_output(["git", "log", "-20", "--format=%s"], text=True).splitlines()
    manifest = {
        "version": version,
        "notes": notes,
        "page": "",
        "builds": [
            {
                "arch": arch,
                "file": zip_name,
                "size": size,
                "sha512": h.hexdigest(),
            }
        ],
    }
    tmp_path = os.path.join(out_dir, "release.json.tmp")
    final_path = os.path.join(out_dir, "release.json")
    with open(tmp_path, "w", encoding="utf-8") as f:
        json.dump(manifest, f, indent=2, ensure_ascii=False)
        f.write("\n")
    os.replace(tmp_path, final_path)
    ' "${OUT_DIR}" "${VERSION}" "${ARCH}" "${ZIP_NAME}"

    echo "==> Built ${VERSION}:"
    echo "    App:  dist/VibeValley-Alpha.app"
    echo "    Feed: ${OUT_DIR}/release.json"
