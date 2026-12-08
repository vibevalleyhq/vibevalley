package assets

import (
	"embed"
	"io/fs"
	"strings"
)

//go:embed brand/tray-*.png brand/appicon-*.png
var brandFS embed.FS

// BrandFS returns the embedded filesystem rooted at `assets/brand/`.
func BrandFS() fs.FS {
	sub, err := fs.Sub(brandFS, "brand")
	if err != nil {
		return brandFS
	}
	return sub
}

func normalizeBrandChannel(channel string) string {
	switch strings.ToLower(strings.TrimSpace(channel)) {
	case "dev", "alpha", "beta", "release":
		return strings.ToLower(strings.TrimSpace(channel))
	default:
		return "release"
	}
}

// BrandTrayPNG returns the embedded full-color menu-bar / system tray icon PNG
// for the given release channel ("dev", "alpha", "beta", "release"), falling
// back to "release" for unknown or empty channel names.
func BrandTrayPNG(channel string) []byte {
	ch := normalizeBrandChannel(channel)
	if b, err := fs.ReadFile(BrandFS(), "tray-"+ch+".png"); err == nil && len(b) > 0 {
		return b
	}
	b, _ := fs.ReadFile(BrandFS(), "tray-release.png")
	return b
}

// BrandAppIconPNG returns the embedded 256x256 Dock / application icon PNG
// for the given release channel ("dev", "alpha", "beta", "release"), falling
// back to "release" for unknown or empty channel names.
func BrandAppIconPNG(channel string) []byte {
	ch := normalizeBrandChannel(channel)
	if b, err := fs.ReadFile(BrandFS(), "appicon-"+ch+".png"); err == nil && len(b) > 0 {
		return b
	}
	b, _ := fs.ReadFile(BrandFS(), "appicon-release.png")
	return b
}
