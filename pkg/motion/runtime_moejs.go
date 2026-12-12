package motion

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/egoist/mygo/ui"
)

const (
	defaultCompileTimeout = 15 * time.Second
	defaultRuntimeMemLim  = 256 << 20 // 256 MiB
)

// FindEntryFile locates project.tsx or project.ts inside dir.
func FindEntryFile(dir string) string {
	for _, name := range []string{"project.tsx", "project.ts"} {
		p := filepath.Join(dir, name)
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			return name
		}
	}
	return ""
}

// OpenProject compiles and evaluates a direct TSX/TS motion project directory via moejs.
func OpenProject(dir string) (*Project, error) {
	return OpenProjectContext(context.Background(), dir)
}

// OpenProjectContext compiles and evaluates a motion project directory with cancellation/timeout.
func OpenProjectContext(ctx context.Context, dir string) (*Project, error) {
	if strings.TrimSpace(dir) == "" {
		return nil, fmt.Errorf("motion: empty project directory")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("motion: resolve dir: %w", err)
	}
	entryName := FindEntryFile(absDir)
	if entryName == "" {
		return nil, fmt.Errorf("motion: no project.tsx or project.ts in %s", absDir)
	}
	return CompileProjectFile(ctx, absDir, entryName)
}

// CompileProjectSource compiles a standalone in-memory TSX/TS source string (e.g. starter/tests).
func CompileProjectSource(ctx context.Context, baseDir, entryName, source string) (*Project, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, defaultCompileTimeout)
	defer cancel()

	compiled, err := compileModuleSource(runCtx, entryName, source)
	if err != nil {
		return nil, err
	}
	absDir := ""
	if baseDir != "" {
		absDir, _ = filepath.Abs(baseDir)
	}
	linked, loadedFiles, err := linkProjectGraph(runCtx, absDir, compiled)
	if err != nil {
		return nil, err
	}
	return evaluateLinkedProject(runCtx, absDir, entryName, linked, loadedFiles)
}

// CompileProjectFile compiles entryName inside absDir using moejs.CompileTS + jailed ESM Link.
func CompileProjectFile(ctx context.Context, absDir, entryName string) (*Project, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithTimeout(ctx, defaultCompileTimeout)
	defer cancel()

	raw, err := os.ReadFile(filepath.Join(absDir, entryName))
	if err != nil {
		return nil, fmt.Errorf("motion: read %s: %w", entryName, err)
	}
	entryMod, err := compileModuleSource(runCtx, entryName, string(raw))
	if err != nil {
		return nil, err
	}
	linked, loadedFiles, err := linkProjectGraph(runCtx, absDir, entryMod)
	if err != nil {
		return nil, err
	}
	return evaluateLinkedProject(runCtx, absDir, entryName, linked, loadedFiles)
}

func compileModuleSource(ctx context.Context, relName, src string) (*moejs.Module, error) {
	lower := strings.ToLower(relName)
	code := src
	isTS := true
	switch {
	case strings.HasSuffix(lower, ".json"):
		trimmed := strings.TrimSpace(src)
		if trimmed == "" {
			trimmed = "{}"
		}
		quoted, err := json.Marshal(trimmed)
		if err != nil {
			return nil, fmt.Errorf("motion compile %s: %w", relName, err)
		}
		code = "export default JSON.parse(" + string(quoted) + ");\n"
		isTS = false
	case strings.HasSuffix(lower, ".glsl"), strings.HasSuffix(lower, ".wgsl"),
		strings.HasSuffix(lower, ".metal"), strings.HasSuffix(lower, ".vert"),
		strings.HasSuffix(lower, ".frag"), strings.HasSuffix(lower, ".txt"):
		quoted, err := json.Marshal(src)
		if err != nil {
			return nil, fmt.Errorf("motion compile %s: %w", relName, err)
		}
		code = "export default " + string(quoted) + ";\n"
		isTS = false
	case strings.HasSuffix(lower, ".tsx"), strings.HasSuffix(lower, ".jsx"):
		code, _ = TranspileTSX(src)
	}
	mod, err := moejs.CompileWith(relName, code, moejs.CompileOptions{
		TypeScript: isTS,
		Context:    ctx,
	})
	if err != nil {
		return nil, fmt.Errorf("motion compile %s: %w", relName, err)
	}
	return mod, nil
}

func linkProjectGraph(ctx context.Context, absDir string, entry *moejs.Module) (*moejs.Module, []string, error) {
	cache := make(map[string]*moejs.Module)
	loadedFiles := []string{entry.Name()}
	seenFiles := map[string]bool{entry.Name(): true}

	resolver := func(ref moejs.Referrer, spec string) (*moejs.Module, error) {
		internalAllowed := ref != nil && strings.HasPrefix(ref.Name(), "vv:motion")
		if m, err := resolveBuiltinModule(spec, internalAllowed); m != nil || err != nil {
			return m, err
		}
		if absDir == "" {
			return nil, fmt.Errorf("motion: cannot resolve %q without project directory", spec)
		}
		if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
			return nil, fmt.Errorf("motion: external import %q is disallowed (use relative paths, \"vv:motion\", or \"vv:motion/kit\")", spec)
		}
		refDir := absDir
		if ref != nil && ref.Name() != "" {
			refDir = filepath.Dir(filepath.Join(absDir, filepath.FromSlash(ref.Name())))
		}
		target, relPath, err := resolveJailedTSFile(absDir, refDir, spec)
		if err != nil {
			return nil, err
		}
		if m, ok := cache[relPath]; ok {
			return m, nil
		}
		raw, err := os.ReadFile(target)
		if err != nil {
			return nil, fmt.Errorf("motion: read %s: %w", relPath, err)
		}
		m, err := compileModuleSource(ctx, relPath, string(raw))
		if err != nil {
			return nil, err
		}
		cache[relPath] = m
		if !seenFiles[relPath] {
			seenFiles[relPath] = true
			loadedFiles = append(loadedFiles, relPath)
		}
		return m, nil
	}

	linked, err := moejs.Link(entry, resolver)
	if err != nil {
		return nil, nil, fmt.Errorf("motion link: %w", err)
	}
	return linked, loadedFiles, nil
}

func resolveJailedTSFile(absRoot, refDir, spec string) (absPath, relPath string, err error) {
	if before, _, ok := strings.Cut(spec, "?"); ok {
		spec = before
	}
	base := filepath.Clean(filepath.Join(refDir, filepath.FromSlash(spec)))
	candidates := []string{base}
	if filepath.Ext(base) == "" {
		candidates = append(candidates,
			base+".tsx", base+".ts", base+".jsx", base+".js",
			filepath.Join(base, "index.tsx"), filepath.Join(base, "index.ts"),
		)
	} else if stem, ok := strings.CutSuffix(base, ".js"); ok {
		candidates = append(candidates, stem+".tsx", stem+".ts")
	}
	rootPrefix := absRoot + string(filepath.Separator)
	for _, cand := range candidates {
		clean := filepath.Clean(cand)
		if clean != absRoot && !strings.HasPrefix(clean, rootPrefix) {
			return "", "", fmt.Errorf("motion: import %q escapes project root", spec)
		}
		if info, statErr := os.Stat(clean); statErr == nil && !info.IsDir() {
			rel, _ := filepath.Rel(absRoot, clean)
			return clean, filepath.ToSlash(rel), nil
		}
	}
	return "", "", fmt.Errorf("motion: module %q not found", spec)
}

type rawProjectDTO struct {
	Reactive   bool          `json:"reactive"`
	Title      string        `json:"title"`
	Blurb      string         `json:"blurb"`
	Canvas     string         `json:"canvas"`
	Width      int            `json:"width"`
	Height     int            `json:"height"`
	FPS        float64        `json:"fps"`
	PosterTime float64        `json:"posterTime"`
	Background string         `json:"background"`
	Duration   float64        `json:"duration"`
	Fonts      []FontAsset    `json:"fonts"`
	Audio      []AudioClip    `json:"audio"`
	SFX        []SFXEvent     `json:"sfx"`
	Scenes     []rawSceneDTO  `json:"scenes"`
}

type rawSceneDTO struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Start      float64         `json:"start"`
	Duration   float64         `json:"duration"`
	Background string          `json:"background"`
	Transition *TransitionSpec `json:"transition"`
	Cues       []CueMarker     `json:"cues"`
}

func evaluateLinkedProject(ctx context.Context, absDir, entryName string, linked *moejs.Module, files []string) (*Project, error) {
	rt := moejs.NewRuntime(moejs.Options{
		MemoryLimit:        defaultRuntimeMemLim,
		DisableDynamicCode: true,
		TimeZone:           time.UTC,
	})
	gpuHost := &gpuHostBox{}
	installReactiveHostGlobals(rt, absDir, gpuHost)
	var jsonBytes []byte
	err := rt.RunContext(ctx, func(rt *moejs.Runtime) error {
		if err := rt.Load(linked); err != nil {
			if exc, ok := err.(*moejs.Exception); ok {
				return fmt.Errorf("%w\n%s", err, rt.StackTrace(exc))
			}
			return err
		}
		defVal, ok := rt.Export("default")
		if !ok || defVal.IsUndefined() || defVal.IsNull() {
			return fmt.Errorf("motion: %s must export default defineMotion({...})", entryName)
		}
		out, err := rt.AppendJSON(nil, defVal)
		if err != nil {
			return err
		}
		jsonBytes = out
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("motion eval %s: %w", entryName, err)
	}

	var dto rawProjectDTO
	if err := json.Unmarshal(jsonBytes, &dto); err != nil {
		return nil, fmt.Errorf("motion decode blueprint: %w", err)
	}
	proj, err := buildCompiledProject(absDir, entryName, &dto, files)
	if err != nil {
		return nil, err
	}
	if !dto.Reactive {
		return nil, fmt.Errorf("motion: %s must export default defineMotion({...})", entryName)
	}
	if _, _, shErr := getBuiltinShaders(); shErr != nil {
		return nil, shErr
	}
	proj.linkedMod = linked
	proj.reactiveRT = rt
	proj.gpuBox = gpuHost
	return proj, nil
}

func buildCompiledProject(absDir, entryName string, dto *rawProjectDTO, files []string) (*Project, error) {
	cw, ch := CanonicalCanvas(dto.Canvas, dto.Width, dto.Height)
	fps := dto.FPS
	if fps <= 0 {
		fps = 60
	}
	dur := dto.Duration
	if dur <= 0 {
		dur = 1.0
	}
	if (strings.TrimSpace(dto.Title) == "" || dto.Title == "Untitled Motion") && absDir != "" {
		dto.Title = filepath.Base(absDir)
	}
	if dto.PosterTime <= 0 && dur > 0.5 {
		dto.PosterTime = min(1.5, dur*0.25)
	}
	blurb := dto.Blurb
	if blurb == "" {
		blurb = fmt.Sprintf("1080p Canvas (%d×%d) · 4K Direct TSX · %dfps", cw, ch, int(fps))
	}

	// Register declared project fonts into mygo once.
	for _, f := range dto.Fonts {
		if f.Src == "" {
			continue
		}
		full := resolveAssetPath(absDir, f.Src)
		if data, err := os.ReadFile(full); err == nil && len(data) > 0 {
			fam := f.Family
			if fam == "" {
				fam = strings.TrimSuffix(filepath.Base(full), filepath.Ext(full))
			}
			registerCoreTextFontFile(full)
			if ui.RegisterFont(data, fam) == nil {
				markFontFamilyRegistered(fam)
			}
		}
	}

	// Resolve audio clips.
	audios := make([]AudioClip, 0, len(dto.Audio))
	for i, a := range dto.Audio {
		if a.Src == "" {
			continue
		}
		full := resolveAssetPath(absDir, a.Src)
		if info, err := os.Stat(full); err != nil || info.IsDir() {
			continue
		}
		if a.ID == "" {
			a.ID = fmt.Sprintf("aud-%d", i)
		}
		if a.Label == "" {
			a.Label = strings.TrimSuffix(filepath.Base(full), filepath.Ext(full))
		}
		if a.Duration <= 0 {
			a.Duration = dur
		}
		a.FullPath = full
		audios = append(audios, a)
	}
	// If no audio clip resolved on disk (e.g. procedural sfx or uncopied .m4a), fall back to pre-mixed assets/master.wav.
	if len(audios) == 0 && absDir != "" {
		masterPath := filepath.Join(absDir, "assets", "master.wav")
		if info, err := os.Stat(masterPath); err == nil && !info.IsDir() {
			audios = append(audios, AudioClip{
				ID:       "master",
				Label:    "Master",
				Src:      "assets/master.wav",
				FullPath: masterPath,
				Start:    0,
				Duration: dur,
			})
		}
	}

	scenes := make([]*Scene, 0, len(dto.Scenes))
	for _, rsc := range dto.Scenes {
		sc := &Scene{
			ID:         rsc.ID,
			Name:       rsc.Name,
			Start:      rsc.Start,
			Duration:   max(0.01, rsc.Duration),
			Background: rsc.Background,
			Cues:       rsc.Cues,
		}
		if rsc.Transition != nil {
			sc.Transition = *rsc.Transition
		}
		scenes = append(scenes, sc)
	}

	return &Project{
		Dir:        absDir,
		EntryFile:  entryName,
		Title:      dto.Title,
		Blurb:      blurb,
		PosterTime: max(0, min(dur, dto.PosterTime)),
		Stage: StageSpec{
			Width:      cw,
			Height:     ch,
			FPS:        fps,
			Duration:   dur,
			Background: dto.Background,
		},
		Fonts:  dto.Fonts,
		Audio:  audios,
		SFX:    dto.SFX,
		Scenes: scenes,
		Files:  files,
	}, nil
}

