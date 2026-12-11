package video

import (
	"context"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"vibevalley.dev/vibevalley/pkg/motion"
	"vibevalley.dev/vibevalley/pkg/vfs"
)

func slugifyProjectName(name string) string {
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
		return "project"
	}
	return out
}

func expandHomeDir(dir string) string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return ""
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if dir == "~" {
				return home
			}
			return filepath.Join(home, dir[2:])
		}
	}
	return dir
}

func scanMotionProjectAssetFiles(dir string) []motionProjectAssetFile {
	dir = expandHomeDir(dir)
	if dir == "" {
		return nil
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	var out []motionProjectAssetFile
	var mu sync.Mutex
	_ = vfs.Walk(dir, vfs.WalkOptions{
		MaxDepth:    3,
		IncludeDirs: false,
		ExcludeDirs: []string{".git", "node_modules", "dist"},
		Concurrency: 2,
	}, func(e vfs.WalkEntry) bool {
		if e.Kind != vfs.EntryFile {
			return true
		}
		mu.Lock()
		defer mu.Unlock()
		if len(out) >= 120 {
			return false
		}
		out = append(out, motionProjectAssetFile{
			Path:  e.RelPath,
			Name:  e.Name,
			Kind:  classifyMotionAssetKind(e.Name),
			Bytes: e.Size,
		})
		return true
	})
	slices.SortFunc(out, func(a, b motionProjectAssetFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	return out
}

func classifyMotionAssetKind(name string) string {
	lower := strings.ToLower(name)
	if lower == "manifest.json" || lower == "package.json" || lower == "tsconfig.json" {
		return "Manifest"
	}
	switch strings.ToLower(filepath.Ext(lower)) {
	case ".js", ".mjs", ".ts", ".tsx", ".kage":
		return "Script"
	case ".json":
		return "Spec"
	case ".wav", ".mp3", ".ogg", ".flac", ".m4a":
		return "Audio"
	case ".png", ".jpg", ".jpeg", ".svg", ".webp", ".mp4", ".mov", ".ttf", ".otf":
		return "Asset"
	default:
		return "Other"
	}
}

func ensureProjectFilesPopulated(entry *motionCatalogEntry) {
	if entry == nil {
		return
	}
	if len(entry.Keyframes) == 0 {
		entry.Keyframes = defaultMotionKeyframes(entry.DurationSecs)
	}
	if len(entry.Files) > 0 {
		return
	}
	if scanned := scanMotionProjectAssetFiles(entry.Root); len(scanned) > 0 {
		entry.Files = scanned
		return
	}
	entryFile := "project.tsx"
	if entry.Motion != nil && entry.Motion.EntryFile != "" {
		entryFile = entry.Motion.EntryFile
	}
	src := entry.Script
	if src == "" {
		src = defaultStarterProjectTSX(entry.Name)
		entry.Script = src
	}
	entry.FileSources = map[string]string{
		entryFile: src,
	}
	entry.Files = []motionProjectAssetFile{
		{Path: entryFile, Name: filepath.Base(entryFile), Kind: "Script", Bytes: int64(len(src))},
	}
}

func defaultMotionKeyframes(dur float64) []motionKeyframeItem {
	mid := math.Round(dur*0.35*10) / 10
	end := math.Round(dur*0.80*10) / 10
	return []motionKeyframeItem{
		{ID: "kf-1", Track: "camera.zoom", TimeSecs: 0.0, Value: 1.00},
		{ID: "kf-2", Track: "camera.zoom", TimeSecs: mid, Value: 1.12},
		{ID: "kf-3", Track: "camera.zoom", TimeSecs: end, Value: 1.00},
	}
}

func formatVideoBytes(b int64) string {
	if b < 1024 {
		return fmt.Sprintf("%d B", b)
	}
	if b < 1024*1024 {
		return fmt.Sprintf("%.1f KB", float64(b)/1024.0)
	}
	return fmt.Sprintf("%.1f MB", float64(b)/(1024.0*1024.0))
}

// AspectLabel returns the reduced integer aspect ratio string (e.g. "16:9", "9:16", "4:5").
func AspectLabel(w, h int) string {
	if w <= 0 || h <= 0 {
		return "16:9"
	}
	a, b := w, h
	for b != 0 {
		a, b = b, a%b
	}
	if a <= 0 {
		return "16:9"
	}
	return fmt.Sprintf("%d:%d", w/a, h/a)
}

func formatMotionDuration(secs float64) string {
	if secs <= 0 || math.IsNaN(secs) || math.IsInf(secs, 0) {
		return "--:--"
	}
	total := int(math.Round(secs))
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

func formatTimecode(secs float64, fps int) string {
	return FormatTimecode(secs, fps)
}

func defaultMotionScenes(dur float64) []motionSceneTrackItem {
	s1 := math.Round(dur*0.25*10) / 10
	s2 := math.Round(dur*0.50*10) / 10
	s3 := math.Max(1.0, math.Round((dur-s1-s2)*10)/10)
	return []motionSceneTrackItem{
		{ID: "sc-intro", Label: "Intro", File: "project.tsx", StartSecs: 0, DurationSecs: s1},
		{ID: "sc-main", Label: "Main Stage", File: "project.tsx", StartSecs: s1, DurationSecs: s2},
		{ID: "sc-outro", Label: "Outro", File: "project.tsx", StartSecs: s1 + s2, DurationSecs: s3},
	}
}

func defaultMotionScriptSource(name string) string {
	return defaultStarterProjectTSX(name)
}

func defaultStarterProjectTSX(name string) string {
	safeName := strings.ReplaceAll(strings.TrimSpace(name), `"`, `'`)
	if safeName == "" {
		safeName = "Untitled Motion"
	}
	return fmt.Sprintf(`import { defineMotion, scene, Box, Text } from "vv:motion"

const main = scene("Main Stage", { duration: 6.0 }, () => (
  <Box id="hero-card" dir="col" w={920} h={420} radius={24} fill="#1E222B" stroke="#2AC2A5" lineWidth={3} align="center" justify="center">
    <Text id="hero-title" size={52} weight={700} color="#F4F6FA">%s</Text>
  </Box>
))

export default defineMotion({
  title: "%s",
  width: 1920,
  height: 1080,
  fps: 60,
  posterTime: 0.6,
  background: "#121318",
  scenes: [main],
})
`, safeName, safeName)
}

// DiscoverMotionProjects scans configured external directories (plus VIBEVALLEY_MOTION_DIRS / VIBEVALLEY_FILM_DIRS)
// for direct TSX/TS motion projects containing project.tsx / project.ts.
func DiscoverMotionProjects(extraDirs ...string) []*motionCatalogEntry {
	var roots []string
	for _, envName := range []string{"VIBEVALLEY_MOTION_DIRS", "VIBEVALLEY_FILM_DIRS"} {
		if env := strings.TrimSpace(os.Getenv(envName)); env != "" {
			for _, p := range filepath.SplitList(env) {
				if ep := expandHomeDir(p); ep != "" {
					roots = append(roots, ep)
				}
			}
		}
	}
	for _, p := range extraDirs {
		if ep := expandHomeDir(p); ep != "" {
			roots = append(roots, ep)
		}
	}
	if len(roots) == 0 {
		for _, def := range []string{
			"~/Movies/VibeValley",
		} {
			if ep := expandHomeDir(def); ep != "" {
				if st, err := os.Stat(ep); err == nil && st.IsDir() {
					roots = append(roots, ep)
				}
			}
		}
	}

	seen := make(map[string]struct{})
	var out []*motionCatalogEntry
	tryLoad := func(projDir string) {
		abs, err := filepath.Abs(projDir)
		if err != nil {
			abs = projDir
		}
		if _, dup := seen[abs]; dup {
			return
		}
		if motion.FindEntryFile(abs) == "" {
			return
		}
		mp, merr := motion.OpenProject(abs)
		if merr != nil {
			return
		}
		seen[abs] = struct{}{}
		out = append(out, catalogEntryFromMotion(mp))
	}

	for _, root := range roots {
		tryLoad(root)
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if de.IsDir() {
				tryLoad(filepath.Join(root, de.Name()))
			}
		}
	}
	slices.SortFunc(out, func(a, b *motionCatalogEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// newStarterMotionProject compiles a minimal in-memory TSX starter project for "New Project".
func newStarterMotionProject(name string) (*motion.Project, string) {
	src := defaultStarterProjectTSX(name)
	proj, _ := motion.CompileProjectSource(context.Background(), "", "project.tsx", src)
	return proj, src
}
