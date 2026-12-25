package platform

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"vibevalley.dev/vibevalley/internal/env"
)

// AppletAppsDirName is the user Applications subfolder where installed note applets reside.
const appletAppsDirName = "VibeValley Apps"

// AppletInstallSpec configures installing a standalone macOS `.app` note applet bundle.
type appletInstallSpec struct {
	NoteID   string `json:"noteId"`
	AppName  string `json:"appName"`
	BundleID string `json:"bundleId,omitempty"`
	HomeDir  string `json:"homeDir,omitempty"`
	AppsDir  string `json:"appsDir,omitempty"`
	IconPNG  []byte `json:"-"`
	ExecPath string `json:"execPath,omitempty"`
}

// InstalledApplet describes a verified `.app` bundle installed on disk.
type installedApplet struct {
	NoteID     string `json:"noteId"`
	AppName    string `json:"appName"`
	BundleID   string `json:"bundleId"`
	BundlePath string `json:"bundlePath"`
	IconPath   string `json:"iconPath"`
	PlistPath  string `json:"plistPath"`
}

// AppletAppsDir resolves the installed note applets folder (`$VIBEVALLEY_APPS_DIR` or
// `~/Applications/VibeValley Apps`).
func appletAppsDir() string {
	if envDir, ok := env.VarTrimmed("VIBEVALLEY_APPS_DIR"); ok {
		return envDir
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join("/Applications", appletAppsDirName)
	}
	return filepath.Join(home, "Applications", appletAppsDirName)
}

// EncodeICNS wraps a PNG image into a valid macOS Apple Icon Image (`icns`) container
// using big-endian `ic08` (256x256 PNG) chunk framing (pure Go, zero CGO).
func encodeICNS(pngBytes []byte) ([]byte, error) {
	if len(pngBytes) < 8 {
		return nil, errors.New("icns: png payload too small")
	}
	chunkSize := uint32(8 + len(pngBytes))
	totalSize := uint32(8) + chunkSize
	buf := make([]byte, totalSize)
	copy(buf[0:4], "icns")
	binary.BigEndian.PutUint32(buf[4:8], totalSize)
	copy(buf[8:12], "ic08")
	binary.BigEndian.PutUint32(buf[12:16], chunkSize)
	copy(buf[16:], pngBytes)
	return buf, nil
}

// BuildAppletInfoPlist generates the macOS `Contents/Info.plist` XML for an installed note applet.
func buildAppletInfoPlist(bundleID, appName, execName, noteID string) string {
	esc := func(s string) string {
		r := strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;")
		return r.Replace(s)
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>CFBundleDevelopmentRegion</key>
  <string>en</string>
  <key>CFBundleExecutable</key>
  <string>%s</string>
  <key>CFBundleIconFile</key>
  <string>AppIcon.icns</string>
  <key>CFBundleIdentifier</key>
  <string>%s</string>
  <key>CFBundleInfoDictionaryVersion</key>
  <string>6.0</string>
  <key>CFBundleName</key>
  <string>%s</string>
  <key>CFBundlePackageType</key>
  <string>APPL</string>
  <key>CFBundleShortVersionString</key>
  <string>1.0.0</string>
  <key>VibeValleyNoteID</key>
  <string>%s</string>
  <key>NSHighResolutionCapable</key>
  <true/>
</dict>
</plist>
`, esc(execName), esc(bundleID), esc(appName), esc(noteID))
}

func sanitizeAppletFilename(name string) string {
	cleaned := strings.TrimSpace(name)
	cleaned = strings.NewReplacer("/", "-", "\\", "-", ":", "-", "..", "_").Replace(cleaned)
	if cleaned == "" {
		return "VibeValley Applet"
	}
	return cleaned
}

// InstallApplet creates and verifies a macOS `.app` bundle on disk for a VibeValley note
// (with Contents/Info.plist, Contents/Resources/AppIcon.icns, and Contents/MacOS launcher).
func installApplet(spec appletInstallSpec) (installedApplet, error) {
	if strings.TrimSpace(spec.NoteID) == "" {
		return installedApplet{}, errors.New("applet: noteId is required")
	}
	appName := sanitizeAppletFilename(spec.AppName)
	appsDir := spec.AppsDir
	if appsDir == "" {
		appsDir = appletAppsDir()
	}
	bundleID := strings.TrimSpace(spec.BundleID)
	if bundleID == "" {
		safeID := strings.Map(func(r rune) rune {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '-' {
				return r
			}
			return '-'
		}, spec.NoteID)
		bundleID = "dev.vibevalley.applet." + strings.ToLower(safeID)
	}

	bundlePath := filepath.Join(appsDir, appName+".app")
	contentsDir := filepath.Join(bundlePath, "Contents")
	macOSDir := filepath.Join(contentsDir, "MacOS")
	resDir := filepath.Join(contentsDir, "Resources")
	if err := os.MkdirAll(macOSDir, 0o755); err != nil {
		return installedApplet{}, fmt.Errorf("applet: mkdir MacOS: %w", err)
	}
	if err := os.MkdirAll(resDir, 0o755); err != nil {
		return installedApplet{}, fmt.Errorf("applet: mkdir Resources: %w", err)
	}

	const execName = "vibevalley-applet"
	plistPath := filepath.Join(contentsDir, "Info.plist")
	plist := buildAppletInfoPlist(bundleID, appName, execName, spec.NoteID)
	if err := os.WriteFile(plistPath, []byte(plist), 0o644); err != nil {
		return installedApplet{}, fmt.Errorf("applet: write Info.plist: %w", err)
	}

	iconPath := filepath.Join(resDir, "AppIcon.icns")
	if len(spec.IconPNG) > 0 {
		icns, err := encodeICNS(spec.IconPNG)
		if err != nil {
			return installedApplet{}, err
		}
		if err := os.WriteFile(iconPath, icns, 0o644); err != nil {
			return installedApplet{}, fmt.Errorf("applet: write AppIcon.icns: %w", err)
		}
	}

	targetBin := spec.ExecPath
	if targetBin == "" {
		targetBin, _ = os.Executable()
	}
	launcher := fmt.Sprintf("#!/bin/sh\nexec %q --route %q \"$@\"\n", targetBin, "/notes/"+spec.NoteID)
	launcherPath := filepath.Join(macOSDir, execName)
	if err := os.WriteFile(launcherPath, []byte(launcher), 0o755); err != nil {
		return installedApplet{}, fmt.Errorf("applet: write launcher: %w", err)
	}

	installed := installedApplet{
		NoteID:     spec.NoteID,
		AppName:    appName,
		BundleID:   bundleID,
		BundlePath: bundlePath,
		IconPath:   iconPath,
		PlistPath:  plistPath,
	}
	if err := verifyAppletBundle(installed.BundlePath); err != nil {
		return installedApplet{}, err
	}
	return installed, nil
}

// VerifyAppletBundle checks that an installed `.app` bundle has valid Contents/Info.plist
// and executable launcher layout.
func verifyAppletBundle(bundlePath string) error {
	plistPath := filepath.Join(bundlePath, "Contents", "Info.plist")
	raw, err := os.ReadFile(plistPath)
	if err != nil {
		return fmt.Errorf("applet verify: missing Info.plist: %w", err)
	}
	if !strings.Contains(string(raw), "CFBundleIdentifier") || !strings.Contains(string(raw), "VibeValleyNoteID") {
		return errors.New("applet verify: malformed Info.plist")
	}
	launcher := filepath.Join(bundlePath, "Contents", "MacOS", "vibevalley-applet")
	st, err := os.Stat(launcher)
	if err != nil || st.IsDir() || st.Mode()&0o111 == 0 {
		return errors.New("applet verify: missing executable launcher")
	}
	return nil
}

// UninstallApplet removes an installed `.app` bundle from disk.
func uninstallApplet(bundlePath string) error {
	if !strings.HasSuffix(bundlePath, ".app") {
		return errors.New("applet uninstall: path must end with .app")
	}
	return os.RemoveAll(bundlePath)
}
