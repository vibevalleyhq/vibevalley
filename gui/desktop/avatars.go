package desktop

import (
	"sync"

	"vibevalley.dev/vibevalley/assets"
	"vibevalley.dev/vibevalley/gui/design"
)

var registerAvatarsOnce sync.Once

func init() {
	RegisterEmbeddedAvatars()
}

// RegisterEmbeddedAvatars binds VibeValley's embedded hand-drawn Papertrails character
// portraits (assets/avatars/*.png) and engine logos (assets/engines/*.png) once per process.
func RegisterEmbeddedAvatars() {
	registerAvatarsOnce.Do(func() {
		design.SetAvatarResolver(ResolveEmbeddedAvatarPNG)
		design.SetEngineLogoResolver(assets.EngineLogoPNG)
		design.SetProviderLogoResolver(assets.ProviderIconPNG)
	})
}

// ResolveEmbeddedAvatarPNG maps a user/agent (name, role) pair to its embedded Papertrails
// portrait PNG bytes (high-res single-set assets/avatars/*.png so Retina surfaces never upscale).
func ResolveEmbeddedAvatarPNG(name, role string) []byte {
	return assets.ResolveAvatarPNG(name, role)
}
