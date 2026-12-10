#!/usr/bin/env bash
set -euo pipefail

CHANNEL="${1:-release}"
VERSION="${2:-}"
UPDATE_FEED="${3:-}"

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "${ROOT}"

WARD_BIN="${WARD_BIN:-build/tools/ward}"
if [ ! -x "${WARD_BIN}" ]; then
  mkdir -p "$(dirname "${WARD_BIN}")"
  CGO_ENABLED=0 go build -o "${WARD_BIN}" ./cmd/ward
fi

read -r BUNDLE_NAME BUNDLE_ID DEFAULT_VERSION < <("${WARD_BIN}" pkg channel-meta --mygo-json mygo.json --channel "${CHANNEL}")
if [ -z "${VERSION}" ]; then
  VERSION="${DEFAULT_VERSION}"
fi
SHORT_VERSION="${VERSION%%-*}"

APP_DIR="dist/${BUNDLE_NAME}.app"
MACOS_DIR="${APP_DIR}/Contents/MacOS"
RES_DIR="${APP_DIR}/Contents/Resources"
rm -rf "${APP_DIR}"
mkdir -p "${MACOS_DIR}" "${RES_DIR}"

TMP_DIR="$(mktemp -d)"
trap 'rm -rf "${TMP_DIR}"' EXIT

echo "==> Building Go desktop binary (CGO_ENABLED=0) & Swift Island helper in parallel for ${BUNDLE_NAME} ${VERSION}..."
GO_BUILD_ARGS=(-trimpath -ldflags="-s -w" -o "${MACOS_DIR}/vibevalley")
if [ "${CHANNEL}" = "release" ]; then
  GO_BUILD_ARGS=(-tags mygo_noinspector "${GO_BUILD_ARGS[@]}")
fi

CGO_ENABLED=0 go build "${GO_BUILD_ARGS[@]}" ./cmd/vibevalley &
PID_GO=$!

swift build -c release --package-path apps/island &
PID_SWIFT=$!

GO_RC=0
SWIFT_RC=0
wait "${PID_GO}" || GO_RC=$?
wait "${PID_SWIFT}" || SWIFT_RC=$?
if [ "${GO_RC}" -ne 0 ] || [ "${SWIFT_RC}" -ne 0 ]; then
  echo "Build failed (go=${GO_RC}, swift=${SWIFT_RC})" >&2
  exit 1
fi
cp apps/island/.build/release/VibeValleyIsland "${MACOS_DIR}/VibeValleyIsland"

echo "==> Bundling libghostty-vt.dylib for official mygo/plugins/terminal..."
MYGO_DIR="$(go list -m -f '{{.Dir}}' github.com/egoist/mygo)"
ARCH="$(uname -m)"
if [ "${ARCH}" = "x86_64" ]; then ARCH="amd64"; fi
TARGET="darwin-${ARCH}"
MANIFEST="${MYGO_DIR}/plugins/terminal/mygo-plugin.json"
read -r LIB_NAME LIB_SHA LIB_URL < <("${WARD_BIN}" pkg terminal-lib --manifest "${MANIFEST}" --target "${TARGET}")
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
ICONSET_DIR="${TMP_DIR}/AppIcon.iconset"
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
codesign "${SIGN_ARGS[@]}" "${APP_DIR}"
codesign --verify --deep --strict "${APP_DIR}"
echo "==> Packaged ${APP_DIR} (${VERSION}) successfully."
