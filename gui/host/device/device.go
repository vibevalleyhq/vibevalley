// Package device wraps mobile-specific host capabilities (persisted workstation pairing
// profiles, platform identification, haptics, and system share sheets) for VibeValley Mobile.
package device

import (
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/egoist/mygo"
	"vibevalley.dev/vibevalley/internal/env"
	"vibevalley.dev/vibevalley/internal/protocol"
)

// PairedWorkstation stores credentials and metadata for a paired remote VibeValley server.
type PairedWorkstation struct {
	ServerURL  string `json:"serverUrl"`
	Token      string `json:"token"`
	ServerName string `json:"serverName,omitempty"`
	DeviceName string `json:"deviceName,omitempty"`
	DeviceID   string `json:"deviceId,omitempty"`
}

// CurrentPlatform returns the wire RemotePlatform identifier for this mobile build.
func CurrentPlatform() protocol.RemotePlatform {
	switch runtime.GOOS {
	case "android":
		return protocol.RemotePlatformAndroid
	default:
		return protocol.RemotePlatformIos
	}
}

// DefaultDeviceName returns a human-readable default device name for pairing exchange.
func DefaultDeviceName() string {
	if v, ok := env.VarTrimmed("VIBEVALLEY_DEVICE_NAME"); ok {
		return v
	}
	if host, err := os.Hostname(); err == nil && strings.TrimSpace(host) != "" {
		return strings.TrimSpace(host)
	}
	if runtime.GOOS == "android" {
		return "VibeValley Android"
	}
	return "VibeValley iPhone"
}

// ConfigDir resolves the mobile client's local configuration directory.
func ConfigDir() string {
	if custom, ok := env.VarTrimmed("VIBEVALLEY_MOBILE_HOME"); ok {
		return custom
	}
	if dir, err := os.UserConfigDir(); err == nil && dir != "" {
		return filepath.Join(dir, "vibevalley-mobile")
	}
	return filepath.Join(os.TempDir(), "vibevalley-mobile")
}

func pairingFilePath(configDir string) string {
	if configDir == "" {
		configDir = ConfigDir()
	}
	return filepath.Join(configDir, "pairing.json")
}

// LoadPairedWorkstation loads the saved workstation profile from configDir (if present).
func LoadPairedWorkstation(configDir string) (PairedWorkstation, bool) {
	raw, err := os.ReadFile(pairingFilePath(configDir)) //ward:allow ui-io one-shot boot config load outside render
	if err != nil || len(raw) == 0 {
		return PairedWorkstation{}, false
	}
	var p PairedWorkstation
	if err := json.Unmarshal(raw, &p); err != nil {
		return PairedWorkstation{}, false
	}
	if strings.TrimSpace(p.ServerURL) == "" || strings.TrimSpace(p.Token) == "" {
		return PairedWorkstation{}, false
	}
	return p, true
}

// SavePairedWorkstation atomically writes p to configDir/pairing.json with 0600 permissions.
func SavePairedWorkstation(configDir string, p PairedWorkstation) error {
	target := pairingFilePath(configDir)
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(p, "", "  ")
	if err != nil {
		return err
	}
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, raw, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

// ClearPairedWorkstation deletes any saved workstation credentials from configDir.
func ClearPairedWorkstation(configDir string) error {
	err := os.Remove(pairingFilePath(configDir))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

// HapticSelection triggers a subtle selection tick on supported mobile devices.
func HapticSelection() {
	mygo.Haptics.Selection()
}

// HapticSuccess triggers a completion notification haptic on supported mobile devices.
func HapticSuccess() {
	mygo.Haptics.Success()
}

// ShareText invokes the native iOS/Android share sheet.
func ShareText(text, shareURL string) {
	_ = mygo.Share(mygo.ShareOptions{
		Text: text,
		URL:  shareURL,
	})
}
