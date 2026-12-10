package dolly

import (
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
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

// DollyProjectScene describes one scene entry in dolly.json.
type DollyProjectScene struct {
	ID           string  `json:"id"`
	Name         string  `json:"name"`
	File         string  `json:"file"`
	DurationSecs float64 `json:"durationSecs"`
}

// DollyProjectManifest represents a local Dolly project's dolly.json manifest.
type DollyProjectManifest struct {
	Version      uint32              `json:"version"`
	Title        string              `json:"title"`
	Width        uint32              `json:"width"`
	Height       uint32              `json:"height"`
	FPS          float64             `json:"fps"`
	DurationSecs float64             `json:"durationSecs"`
	Entry        string              `json:"entry,omitempty"`
	Scenes       []DollyProjectScene `json:"scenes,omitempty"`
}

// DollyProjectSnapshot is the full scanned view of a local Dolly video project.
type DollyProjectSnapshot struct {
	Root        string               `json:"root"`
	Manifest    DollyProjectManifest `json:"manifest"`
	ActiveEntry string               `json:"activeEntry"`
	Files       []DollyProjectFile   `json:"files"`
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

// InitProjectDir initializes a standalone Dolly video project directory with dolly.json and scenes/intro.js.
func InitProjectDir(dir, title string) (*DollyProjectSnapshot, error) {
	if strings.TrimSpace(title) == "" {
		title = "Untitled Dolly Project"
	}
	scenesDir := filepath.Join(dir, "scenes")
	assetsDir := filepath.Join(dir, "assets")
	if err := os.MkdirAll(scenesDir, 0o755); err != nil {
		return nil, &DollyError{Kind: "io", Message: "create scenes dir", Cause: err}
	}
	if err := os.MkdirAll(assetsDir, 0o755); err != nil {
		return nil, &DollyError{Kind: "io", Message: "create assets dir", Cause: err}
	}
	manifest := DollyProjectManifest{
		Version:      1,
		Title:        title,
		Width:        960,
		Height:       540,
		FPS:          30,
		DurationSecs: 3.0,
		Entry:        "scenes/intro.js",
		Scenes: []DollyProjectScene{
			{ID: "intro", Name: "Intro", File: "scenes/intro.js", DurationSecs: 3.0},
		},
	}
	manifestBytes, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return nil, &DollyError{Kind: "json", Message: "encode manifest", Cause: err}
	}
	if err := os.WriteFile(filepath.Join(dir, "dolly.json"), manifestBytes, 0o644); err != nil {
		return nil, &DollyError{Kind: "io", Message: "write dolly.json", Cause: err}
	}
	introScript := fmt.Sprintf(`scene(({ Rect, Circle, Text, useTime, ease, spring }) => {
  const t = useTime();
  const x = spring({ from: 40, to: 140, stiffness: 160, damping: 16 }, t);
  const alpha = ease.outCubic(Math.min(1, t / 0.8));
  return {
    width: 960,
    height: 540,
    fps: 30,
    duration: 3.0,
    background: "#F9F7F2",
    root: {
      kind: "node",
      children: [
        Rect({ id: "card", x, y: 120, width: 680, height: 300, radius: 18, fill: "#FAF4E6", stroke: "#4D7A2A", strokeWidth: 2, opacity: alpha }),
        Circle({ id: "orb", cx: x + 76, cy: 270, r: 36, fill: "#4D7A2A" }),
        Text(%q, { id: "title", x: x + 140, y: 256, fontSize: 32, fontWeight: "700", fill: "#1F1914" }),
        Text("Rendered natively by kit/dolly", { id: "sub", x: x + 140, y: 296, fontSize: 16, fill: "#675E54" })
      ]
    }
  };
});
`, title)
	if err := os.WriteFile(filepath.Join(scenesDir, "intro.js"), []byte(introScript), 0o644); err != nil {
		return nil, &DollyError{Kind: "io", Message: "write scenes/intro.js", Cause: err}
	}
	return ScanProjectSnapshot(dir)
}

// ReadProjectManifest reads and parses dolly.json (falling back to sane defaults if missing).
func ReadProjectManifest(dir string) (DollyProjectManifest, error) {
	def := DollyProjectManifest{
		Version:      1,
		Title:        filepath.Base(dir),
		Width:        960,
		Height:       540,
		FPS:          30,
		DurationSecs: 3.0,
	}
	raw, err := os.ReadFile(filepath.Join(dir, "dolly.json"))
	if err != nil {
		if os.IsNotExist(err) {
			return def, nil
		}
		return def, &DollyError{Kind: "io", Message: "read dolly.json", Cause: err}
	}
	var m DollyProjectManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return def, &DollyError{Kind: "json", Message: "parse dolly.json", Cause: err}
	}
	if m.Width == 0 {
		m.Width = def.Width
	}
	if m.Height == 0 {
		m.Height = def.Height
	}
	if m.FPS <= 0 {
		m.FPS = def.FPS
	}
	if m.DurationSecs <= 0 {
		m.DurationSecs = def.DurationSecs
	}
	return m, nil
}

// ScanProjectDir recursively lists files in dir classified by DollyProjectFileKind.
func ScanProjectDir(dir string) ([]DollyProjectFile, error) {
	if _, err := os.Stat(dir); err != nil {
		return nil, &DollyError{Kind: "io", Message: "scan project dir", Cause: err}
	}
	var out []DollyProjectFile
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			if strings.HasPrefix(d.Name(), ".") && path != dir {
				return filepath.SkipDir
			}
			return nil
		}
		info, err := d.Info()
		if err != nil {
			return nil
		}
		rel, err := filepath.Rel(dir, path)
		if err != nil {
			rel = d.Name()
		}
		rel = filepath.ToSlash(rel)
		name := d.Name()
		ext := strings.ToLower(filepath.Ext(name))
		kind := FileKindOther
		switch {
		case name == "dolly.json" || name == "manifest.json":
			kind = FileKindManifest
		case ext == ".js" || ext == ".mjs" || ext == ".ts" || ext == ".tsx" || ext == ".json":
			kind = FileKindScene
		case ext == ".wav" || ext == ".mp3" || ext == ".ogg" || ext == ".flac":
			kind = FileKindAudio
		}
		out = append(out, DollyProjectFile{
			RelPath: rel,
			Kind:    kind,
			Size:    info.Size(),
		})
		return nil
	})
	if err != nil {
		return nil, &DollyError{Kind: "io", Message: "walk project dir", Cause: err}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].RelPath < out[j].RelPath })
	return out, nil
}

// ScanProjectSnapshot scans dir and resolves its manifest and active scene entry.
func ScanProjectSnapshot(dir string) (*DollyProjectSnapshot, error) {
	files, err := ScanProjectDir(dir)
	if err != nil {
		return nil, err
	}
	manifest, err := ReadProjectManifest(dir)
	if err != nil {
		return nil, err
	}
	active := manifest.Entry
	if active == "" && len(manifest.Scenes) > 0 {
		active = manifest.Scenes[0].File
	}
	if active == "" {
		for _, f := range files {
			if f.Kind == FileKindScene {
				active = f.RelPath
				break
			}
		}
	}
	return &DollyProjectSnapshot{
		Root:        dir,
		Manifest:    manifest,
		ActiveEntry: active,
		Files:       files,
	}, nil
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
