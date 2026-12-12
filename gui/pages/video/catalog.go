package video

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	kitcore "vibevalley.dev/vibevalley/pkg/core"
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
	return fmt.Sprintf(`import { defineMotion, scene, Box, Text, Vector, fx, grad } from "vv:motion"
import { StageCamera, SplitText, CodeMorph, MorphSurface, CursorRig } from "vv:motion/kit"

const CODE_V1 = [
  "export function render(frame: Frame) {",
  "  return cpuComposite(frame.layers)",
  "}",
].join("\n")

const CODE_V2 = [
  "export function render(frame: Frame) {",
  "  const pass = gpu.kagePipeline(frame.layers)",
  "  return pass.present60fps({ hdrBloom: true })",
  "}",
].join("\n")

const main = scene("Main Stage", { duration: 6.0 }, ({ tl }) => {
  tl.cue("intro", 0.1).sfx("whoosh", { gain: 0.45 }, "intro")
  tl.cue("done", 4.6).sfx("chime", { gain: 0.48 }, "done")

  return (
    <StageCamera
      vignette={0.28}
      grain={0.025}
      shots={[
        { at: 0.0, zoom: 0.96, tiltX: 7, tiltY: -8, y: -10 },
        { at: 1.5, zoom: 1.06, tiltX: 3, tiltY: 5, x: 40, y: 24 },
        { at: 3.6, zoom: 1.0, tiltX: 0, tiltY: 0, x: 0, y: 0 },
      ]}
    >
      <Box
        id="hero-card"
        dir="col"
        w={1920}
        h={1080}
        gap={34}
        align="center"
        justify="center"
        fill={grad.linear(135, [[0, "#070B14"], [0.55, "#0F172A"], [1, "#131C31"]])}
      >
        <Vector pos="absolute" x={-460} y={-220} circle={240} fill="rgba(56,189,248,0.16)" effect={[fx.blur(36)]} blend="screen" />
        <Vector pos="absolute" x={480} y={200} circle={260} fill="rgba(16,185,129,0.14)" effect={[fx.blur(40)]} blend="screen" />

        <SplitText
          text="%s"
          size={68}
          weight={800}
          start={0.12}
          stagger={0.06}
          blur={12}
          color={(i: number) => (i === 0 ? "#F8FAFC" : "#38BDF8")}
        />

        <CodeMorph
          title="compositor.ts"
          lang="ts"
          steps={[CODE_V1, CODE_V2]}
          at={[1.65]}
          tl={tl}
        />

        <MorphSurface
          tl={tl}
          glass={{ blur: 22, tint: "rgba(15,23,42,0.52)", sheen: 0.24 }}
          at={[3.1]}
          states={[
            {
              y: 280, w: 280, h: 54, radius: 27, stroke: "#38BDF8",
              render: () => <Text size={18} weight={600} color="#E2E8F0">Refactor on GPU</Text>,
            },
            {
              y: 280, w: 460, h: 64, radius: 20, stroke: "#10B981",
              render: () => <Text size={19} weight={700} color="#6EE7B7">60fps Metal Shaders + Procedural SFX</Text>,
            },
          ]}
        />

        <CursorRig
          tl={tl}
          from={[620, 380]}
          steps={[
            { to: [120, 36], at: 0.9, dur: 0.6, cursor: "ibeam", action: "click" },
            { to: [0, 280], at: 2.45, dur: 0.58, cursor: "pointer", action: "click" },
          ]}
        />
      </Box>
    </StageCamera>
  )
})

export default defineMotion({
  title: "%s",
  width: 1920,
  height: 1080,
  fps: 60,
  posterTime: 2.4,
  background: "#070B14",
  scenes: [main],
})
`, safeName, safeName)
}

type projectMetaJSON struct {
	Shared struct {
		Size []int `json:"size"`
	} `json:"shared"`
	Preview struct {
		FPS    float64 `json:"fps"`
		Poster float64 `json:"poster"`
	} `json:"preview"`
	Rendering struct {
		FPS float64 `json:"fps"`
	} `json:"rendering"`
}

func readProjectMetaDimensions(dir string) (w, h, fps int, poster float64) {
	w, h, fps = 1920, 1080, 60
	raw, err := os.ReadFile(filepath.Join(dir, "project.meta"))
	if err != nil || len(raw) == 0 {
		return w, h, fps, 0
	}
	var m projectMetaJSON
	if json.Unmarshal(raw, &m) != nil {
		return w, h, fps, 0
	}
	if len(m.Shared.Size) >= 2 && m.Shared.Size[0] > 0 && m.Shared.Size[1] > 0 {
		w, h = m.Shared.Size[0], m.Shared.Size[1]
	}
	if m.Preview.FPS > 0 {
		fps = max(1, int(math.Round(m.Preview.FPS)))
	} else if m.Rendering.FPS > 0 {
		fps = max(1, int(math.Round(m.Rendering.FPS)))
	}
	if m.Preview.Poster > 0 {
		poster = m.Preview.Poster
	}
	return w, h, fps, poster
}

func projectEntryModUnix(absDir, entryFile string) int64 {
	var modUnix int64
	if absDir == "" {
		return 0
	}
	if entryFile != "" {
		if info, err := os.Stat(filepath.Join(absDir, entryFile)); err == nil {
			modUnix = info.ModTime().Unix()
		}
	}
	if info, err := os.Stat(filepath.Join(absDir, "project.meta")); err == nil {
		if u := info.ModTime().Unix(); u > modUnix {
			modUnix = u
		}
	}
	return modUnix
}

func motionProjectDirName(abs string) string {
	base := filepath.Base(abs)
	switch strings.ToLower(base) {
	case "studio", "gear":
		if parent := filepath.Base(filepath.Dir(abs)); parent != "" && parent != "." && parent != "/" {
			return parent
		}
	}
	if base == "" || base == "." || base == "/" {
		return "Untitled Motion"
	}
	return base
}

func isIgnoredMotionSubdir(name string) bool {
	return name == "" || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "_") || name == "node_modules" || name == "dist"
}

func collectMotionCandidateDirs(extraDirs ...string) []string {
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
	var candidates []string
	addCand := func(projDir string) bool {
		abs, err := filepath.Abs(projDir)
		if err != nil {
			abs = projDir
		}
		if motion.FindEntryFile(abs) == "" {
			return false
		}
		if _, dup := seen[abs]; !dup {
			seen[abs] = struct{}{}
			candidates = append(candidates, abs)
		}
		return true
	}

	for _, root := range roots {
		addCand(root)
		entries, err := os.ReadDir(root)
		if err != nil {
			continue
		}
		for _, de := range entries {
			if !de.IsDir() || isIgnoredMotionSubdir(de.Name()) {
				continue
			}
			sub := filepath.Join(root, de.Name())
			if addCand(sub) {
				continue
			}
			subEntries, err := os.ReadDir(sub)
			if err != nil {
				continue
			}
			for _, sde := range subEntries {
				if sde.IsDir() && !isIgnoredMotionSubdir(sde.Name()) {
					addCand(filepath.Join(sub, sde.Name()))
				}
			}
		}
	}
	return candidates
}

// DiscoverMotionProjectsFast scans motion project directories in <2ms using only directory
// entries, project.meta, and on-disk metadata cache—without booting JS VMs or compiling TSX.
// Individual projects are lazily compiled on demand when opened, hovered, or on cold poster miss.
func DiscoverMotionProjectsFast(extraDirs ...string) []*motionCatalogEntry {
	candidates := collectMotionCandidateDirs(extraDirs...)
	out := make([]*motionCatalogEntry, 0, len(candidates))
	for _, abs := range candidates {
		entryFile := motion.FindEntryFile(abs)
		if entryFile == "" {
			continue
		}
		baseName := motionProjectDirName(abs)
		modUnix := projectEntryModUnix(abs, entryFile)
		w, h, fps, metaPoster := readProjectMetaDimensions(abs)
		name := baseName
		dur := 0.0
		posterTime := 1.0
		if metaPoster > 0 {
			posterTime = metaPoster
		}
		if meta, ok := readCachedProjectMeta(abs, modUnix); ok {
			if strings.TrimSpace(meta.Title) != "" && meta.Title != "Untitled Motion" {
				name = meta.Title
			}
			if meta.Width > 0 && meta.Height > 0 {
				w, h = meta.Width, meta.Height
			}
			if meta.FPS > 0 {
				fps = meta.FPS
			}
			if meta.DurationSecs > 0 {
				dur = meta.DurationSecs
			}
			if meta.PosterTime > 0 {
				posterTime = meta.PosterTime
			}
		}
		cw, ch := Canonical1080pCanvas(w, h)
		out = append(out, &motionCatalogEntry{
			ID:           "tsx-" + slugifyProjectName(baseName),
			Name:         name,
			Root:         abs,
			EntryFile:    entryFile,
			Blurb:        fmt.Sprintf("1080p Canvas (%d×%d) · 4K Direct TSX · %dfps", cw, ch, fps),
			Aspect:       AspectLabel(cw, ch),
			ModifiedUnix: modUnix,
			Width:        cw,
			Height:       ch,
			RenderWidth:  cw * 2,
			RenderHeight: ch * 2,
			FPS:          fps,
			DurationSecs: dur,
			PosterTime:   posterTime,
		})
	}
	slices.SortFunc(out, func(a, b *motionCatalogEntry) int {
		return strings.Compare(a.Name, b.Name)
	})
	return out
}

// DiscoverMotionProjects scans configured external directories (plus VIBEVALLEY_MOTION_DIRS / VIBEVALLEY_FILM_DIRS)
// and eagerly compiles each valid TSX/TS motion project via motion.OpenProject.
func DiscoverMotionProjects(extraDirs ...string) []*motionCatalogEntry {
	candidates := collectMotionCandidateDirs(extraDirs...)

	var out []*motionCatalogEntry
	if len(candidates) <= 2 {
		for _, abs := range candidates {
			if mp, merr := motion.OpenProject(abs); merr == nil {
				out = append(out, catalogEntryFromMotion(mp))
			}
		}
	} else {
		workers := min(6, max(1, runtime.GOMAXPROCS(0)))
		ch := make(chan string, len(candidates))
		for _, abs := range candidates {
			ch <- abs
		}
		close(ch)
		var outMu sync.Mutex
		var wg sync.WaitGroup
		tg := kitcore.NewTaskGroup(context.Background())
		for i := range workers {
			wg.Add(1)
			tg.Go(fmt.Sprintf("discover-motion-%d", i), func(_ context.Context) {
				defer wg.Done()
				for abs := range ch {
					if mp, merr := motion.OpenProject(abs); merr == nil {
						entry := catalogEntryFromMotion(mp)
						outMu.Lock()
						out = append(out, entry)
						outMu.Unlock()
					}
				}
			})
		}
		wg.Wait()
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
