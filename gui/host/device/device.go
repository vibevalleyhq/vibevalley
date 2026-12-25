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

func currentPlatform() protocol.RemotePlatform {
	switch runtime.GOOS {
	case "android":
		return protocol.RemotePlatformAndroid
	default:
		return protocol.RemotePlatformIos
	}
}

func defaultDeviceName() string {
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

func configDir() string {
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

func loadPairedWorkstation(configDir string) (PairedWorkstation, bool) {
	raw, err := os.ReadFile(pairingFilePath(configDir)) // one-shot boot config load outside render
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

func savePairedWorkstation(configDir string, p PairedWorkstation) error {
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

func clearPairedWorkstation(configDir string) error {
	err := os.Remove(pairingFilePath(configDir))
	if os.IsNotExist(err) {
		return nil
	}
	return err
}

func hapticSelection() {
	mygo.Haptics.Selection()
}

func hapticSuccess() {
	mygo.Haptics.Success()
}

func shareText(text, shareURL string) {
	_ = mygo.Share(mygo.ShareOptions{
		Text: text,
		URL:  shareURL,
	})
}
