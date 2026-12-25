package device

import "vibevalley.dev/vibevalley/internal/protocol"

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
	return currentPlatform()
}

// DefaultDeviceName returns a human-readable default device name for pairing exchange.
func DefaultDeviceName() string {
	return defaultDeviceName()
}

// ConfigDir resolves the mobile client's local configuration directory.
func ConfigDir() string {
	return configDir()
}

// LoadPairedWorkstation loads the saved workstation profile from configDir (if present).
func LoadPairedWorkstation(configDir string) (PairedWorkstation, bool) {
	return loadPairedWorkstation(configDir)
}

// SavePairedWorkstation atomically writes p to configDir/pairing.json with 0600 permissions.
func SavePairedWorkstation(configDir string, p PairedWorkstation) error {
	return savePairedWorkstation(configDir, p)
}

// ClearPairedWorkstation deletes any saved workstation credentials from configDir.
func ClearPairedWorkstation(configDir string) error {
	return clearPairedWorkstation(configDir)
}

// HapticSelection triggers a subtle selection tick on supported mobile devices.
func HapticSelection() {
	hapticSelection()
}

// HapticSuccess triggers a completion notification haptic on supported mobile devices.
func HapticSuccess() {
	hapticSuccess()
}

// ShareText invokes the native iOS/Android share sheet.
func ShareText(text, shareURL string) {
	shareText(text, shareURL)
}
