package dolly

import (
	"context"
	"os"
	"path/filepath"
	"strings"
)

// DollyProjectFileKind classifies files in a Dolly motion project directory.
type DollyProjectFileKind string

const (
	FileKindScene    DollyProjectFileKind = "scene"
	FileKindAudio    DollyProjectFileKind = "audio"
	FileKindManifest DollyProjectFileKind = "manifest"
	FileKindOther    DollyProjectFileKind = "other"
)

// DollyProjectFile represents one file in a scanned Dolly project directory.
type DollyProjectFile struct {
	RelPath string               `json:"relPath"`
	Kind    DollyProjectFileKind `json:"kind"`
	Size    int64                `json:"size"`
}

// SlugifyProjectName converts a display name to a filesystem-safe lowercase slug.
func SlugifyProjectName(name string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(name)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if out == "" {
		return "dolly-project"
	}
	return out
}

// ScanProjectDir lists files in dir classified by DollyProjectFileKind.
func ScanProjectDir(dir string) ([]DollyProjectFile, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, &DollyError{Kind: "io", Message: "scan project dir", Cause: err}
	}
	var out []DollyProjectFile
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		name := e.Name()
		ext := strings.ToLower(filepath.Ext(name))
		kind := FileKindOther
		switch {
		case name == "dolly.json" || name == "manifest.json":
			kind = FileKindManifest
		case ext == ".js" || ext == ".mjs" || ext == ".json":
			kind = FileKindScene
		case ext == ".wav" || ext == ".mp3" || ext == ".ogg" || ext == ".flac":
			kind = FileKindAudio
		}
		out = append(out, DollyProjectFile{
			RelPath: name,
			Kind:    kind,
			Size:    info.Size(),
		})
	}
	return out, nil
}

// ExportProjectFrameSVG evaluates a scene file inside dir at tSecs and returns its SVG markup.
func ExportProjectFrameSVG(ctx context.Context, scenePath string, tSecs float64, dark bool) (string, error) {
	data, err := os.ReadFile(scenePath)
	if err != nil {
		return "", &DollyError{Kind: "io", Message: "read scene file", Cause: err}
	}
	ev, err := EvaluateScript(ctx, string(data), tSecs, dark, DefaultRuntimeLimits())
	if err != nil {
		return "", err
	}
	return ev.SVG, nil
}
