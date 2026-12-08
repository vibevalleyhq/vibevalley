package assets

import (
	"embed"
	"io/fs"
	"path"
	"slices"
	"strings"
)

//go:embed avatars/*.png
var avatarFS embed.FS

// AvatarFS returns the embedded filesystem rooted at `assets/avatars/`
// (paths like "owner.png", "avatar-backend.png").
func AvatarFS() fs.FS {
	sub, err := fs.Sub(avatarFS, "avatars")
	if err != nil {
		return avatarFS
	}
	return sub
}

// ReadAvatar reads raw PNG bytes for an embedded Papertrails character avatar.
// Accepts names with or without ".png" and optional "avatars/" prefix
// (e.g. "owner", "owner.png", "avatar-backend").
func ReadAvatar(name string) ([]byte, error) {
	clean := strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(name)), "/")
	clean = strings.TrimPrefix(clean, "avatars/")
	if clean != "" && !strings.HasSuffix(clean, ".png") {
		clean += ".png"
	}
	return fs.ReadFile(AvatarFS(), clean)
}

// ReadRailAvatar normalizes legacy rail avatar names (stripping optional "rail/",
// "-1x", and "-2x" suffixes) and returns the single crisp high-resolution embedded
// avatar PNG from `avatars/` so Retina surfaces never upscale low-res bitmaps.
func ReadRailAvatar(name string, _ bool) ([]byte, error) {
	stem := strings.TrimPrefix(path.Clean("/"+strings.TrimSpace(name)), "/")
	stem = strings.TrimPrefix(stem, "avatars/")
	stem = strings.TrimPrefix(stem, "rail/")
	stem = strings.TrimSuffix(stem, ".png")
	stem = strings.TrimSuffix(stem, "-2x")
	stem = strings.TrimSuffix(stem, "-1x")
	return ReadAvatar(stem)
}

// ListAvatars returns all embedded relative PNG paths under `assets/avatars/` in sorted order.
func ListAvatars() []string {
	var files []string
	_ = fs.WalkDir(AvatarFS(), ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if !d.IsDir() && strings.HasSuffix(p, ".png") {
			files = append(files, p)
		}
		return nil
	})
	slices.Sort(files)
	return files
}
