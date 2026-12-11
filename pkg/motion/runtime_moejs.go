package motion

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/MoeForge/moejs"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/shader"
)

const (
	defaultCompileTimeout = 15 * time.Second
	defaultRuntimeMemLim  = 256 << 20 // 256 MiB
)

var (
	vvMotionModOnce sync.Once
	vvMotionMod     *moejs.Module
	vvMotionModErr  error
)

func getVVMotionModule() (*moejs.Module, error) {
	vvMotionModOnce.Do(func() {
		vvMotionMod, vvMotionModErr = moejs.CompileTS("vv:motion", vvMotionModuleTS)
	})
	return vvMotionMod, vvMotionModErr
}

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
		if spec == "vv:motion/_jsx" {
			return getVVMotionModule()
		}
		if spec == "vv:motion/_scene2d" {
			return getVVScene2DModule()
		}
		if m, err := resolveDollyBuiltinModule(spec); m != nil || err != nil {
			return m, err
		}
		if absDir == "" {
			return nil, fmt.Errorf("motion: cannot resolve %q without project directory", spec)
		}
		if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
			return nil, fmt.Errorf("motion: external import %q is disallowed (use relative paths or vv:motion)", spec)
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
	Scenes     []rawSceneDTO  `json:"scenes"`
}

type rawSceneDTO struct {
	ID         string          `json:"id"`
	Name       string          `json:"name"`
	Start      float64         `json:"start"`
	Duration   float64         `json:"duration"`
	Background string          `json:"background"`
	Transition *TransitionSpec `json:"transition"`
	Root       *rawNodeDTO     `json:"root"`
	Tracks     []rawTrackDTO   `json:"tracks"`
	Cues       []CueMarker     `json:"cues"`
}

type rawNodeDTO struct {
	ID       string          `json:"id"`
	Kind     string          `json:"kind"`
	Props    json.RawMessage `json:"props"`
	Children []*rawNodeDTO   `json:"children"`
}

type rawTrackDTO struct {
	Op        string          `json:"op"`
	NodeID    string          `json:"nodeId"`
	Start     float64         `json:"start"`
	End       float64         `json:"end"`
	Ease      string          `json:"ease"`
	Stiffness float64         `json:"stiffness"`
	Damping   float64         `json:"damping"`
	Mass      float64         `json:"mass"`
	From      json.RawMessage `json:"from"`
	Props     json.RawMessage `json:"props"`
	Queries   []string        `json:"queries"`
	Clear     bool            `json:"clear"`
	Code      string          `json:"code"`
	Lang      string          `json:"lang"`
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
			return fmt.Errorf("motion: %s must export default defineProject({...})", entryName)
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
	if dto.Reactive {
		if _, _, shErr := getBuiltinShaders(); shErr != nil {
			return nil, shErr
		}
		proj.reactiveRT = rt
		proj.gpuBox = gpuHost
	}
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

	scenes := make([]*Scene, 0, len(dto.Scenes))
	for _, rsc := range dto.Scenes {
		nodeByID := make(map[string]*Node)
		root := decodeNodeTree(absDir, rsc.Root, nodeByID)
		tl := newTimeline()
		for _, tr := range rsc.Tracks {
			applyTrackDTO(tl, tr)
		}
		tl.Finalize(nodeByID)
		sc := &Scene{
			ID:         rsc.ID,
			Name:       rsc.Name,
			Start:      rsc.Start,
			Duration:   max(0.01, rsc.Duration),
			Background: rsc.Background,
			Root:       root,
			NodeByID:   nodeByID,
			Tracks:     tl,
			Cues:       rsc.Cues,
			CodeCache:  make(map[string]*compiledCode),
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
		Scenes: scenes,
		Files:  files,
	}, nil
}

func decodeNodeTree(absDir string, rn *rawNodeDTO, byID map[string]*Node) *Node {
	if rn == nil {
		return nil
	}
	n := &Node{
		ID:    rn.ID,
		Kind:  NodeKind(strings.ToLower(rn.Kind)),
		Props: decodeNodeProps(rn.Props),
	}
	if n.Kind == KindRow && n.Props.Direction == "" {
		n.Props.Direction = "row"
	} else if n.Kind == KindCol && n.Props.Direction == "" {
		n.Props.Direction = "column"
	}
	if n.Kind == KindShader && n.Props.ShaderSrc != "" {
		if sh, err := shader.Compile(n.Props.ShaderSrc); err == nil {
			n.CompiledSh = sh
		}
	}
	if n.Kind == KindSvg && n.Props.Src != "" {
		if data, err := os.ReadFile(resolveAssetPath(absDir, n.Props.Src)); err == nil {
			if parsed, err := ui.ParseSVG(data); err == nil {
				n.LoadedSVG = parsed
			}
		}
	}
	if n.Kind == KindImg && n.Props.Src != "" {
		if data, err := os.ReadFile(resolveAssetPath(absDir, n.Props.Src)); err == nil {
			if bm, err := ui.DecodeBitmap(data); err == nil {
				n.LoadedImg = bm
			}
		}
	}
	if n.ID != "" {
		byID[n.ID] = n
	}
	if len(rn.Children) > 0 {
		n.Children = make([]*Node, 0, len(rn.Children))
		for _, ch := range rn.Children {
			if child := decodeNodeTree(absDir, ch, byID); child != nil {
				n.Children = append(n.Children, child)
			}
		}
	}
	return n
}

func decodeNodeProps(raw json.RawMessage) NodeProps {
	var p NodeProps
	p.Opacity = 1
	p.ScaleX = 1
	p.ScaleY = 1
	p.TrimEnd = 1
	if len(raw) == 0 || string(raw) == "null" {
		return p
	}
	var bag struct {
		X             *float64           `json:"x"`
		Y             *float64           `json:"y"`
		Width         float64            `json:"width"`
		Height        float64            `json:"height"`
		Grow          float64            `json:"grow"`
		Opacity       *float64           `json:"opacity"`
		Scale         *float64           `json:"scale"`
		ScaleX        *float64           `json:"scaleX"`
		ScaleY        *float64           `json:"scaleY"`
		Rotation      float64            `json:"rotation"`
		Radius        float64            `json:"radius"`
		Direction     string             `json:"direction"`
		Gap           float64            `json:"gap"`
		Padding       json.RawMessage    `json:"padding"`
		Align         string             `json:"align"`
		Justify       string             `json:"justify"`
		Clip          bool               `json:"clip"`
		Fill          string             `json:"fill"`
		Stroke        string             `json:"stroke"`
		StrokeWidth   float64            `json:"strokeWidth"`
		ShadowBlur    float64            `json:"shadowBlur"`
		ShadowY       float64            `json:"shadowY"`
		ShadowColor   string             `json:"shadowColor"`
		LineDash      []float64          `json:"lineDash"`
		DashOffset    float64            `json:"dashOffset"`
		TrimStart     float64            `json:"trimStart"`
		TrimEnd       *float64           `json:"trimEnd"`
		StartArrow    bool               `json:"startArrow"`
		EndArrow      bool               `json:"endArrow"`
		PathData      string             `json:"d"`
		Points        [][2]float64       `json:"points"`
		Text          string             `json:"text"`
		Font          string             `json:"font"`
		FontSize      float64            `json:"fontSize"`
		FontWeight    int                `json:"fontWeight"`
		Color         string             `json:"color"`
		TextAlign     string             `json:"textAlign"`
		LineHeight    float64            `json:"lineHeight"`
		LetterSpacing float64            `json:"letterSpacing"`
		Lang          string             `json:"lang"`
		Theme         string             `json:"theme"`
		Code          string             `json:"code"`
		ScrollY       float64            `json:"scrollY"`
		Src           string             `json:"src"`
		Fit           string             `json:"fit"`
		ShaderSrc     string             `json:"shader"`
		Uniforms      map[string]float64 `json:"uniforms"`
	}
	if err := json.Unmarshal(raw, &bag); err != nil {
		return p
	}
	if bag.X != nil {
		p.HasX, p.X = true, *bag.X
	}
	if bag.Y != nil {
		p.HasY, p.Y = true, *bag.Y
	}
	p.Width, p.Height, p.Grow = bag.Width, bag.Height, bag.Grow
	if bag.Opacity != nil {
		p.HasOpacity, p.Opacity = true, *bag.Opacity
	}
	if bag.Scale != nil {
		p.ScaleX, p.ScaleY = *bag.Scale, *bag.Scale
	}
	if bag.ScaleX != nil {
		p.ScaleX = *bag.ScaleX
	}
	if bag.ScaleY != nil {
		p.ScaleY = *bag.ScaleY
	}
	p.Rotation, p.Radius = bag.Rotation, bag.Radius
	p.Direction, p.Gap, p.Align, p.Justify, p.Clip = bag.Direction, bag.Gap, bag.Align, bag.Justify, bag.Clip
	p.PadTop, p.PadRight, p.PadBottom, p.PadLeft = decodePadding(bag.Padding)
	p.Fill, p.Stroke, p.StrokeWidth = bag.Fill, bag.Stroke, bag.StrokeWidth
	p.ShadowBlur, p.ShadowY, p.ShadowColor = bag.ShadowBlur, bag.ShadowY, bag.ShadowColor
	p.LineDash, p.DashOffset = bag.LineDash, bag.DashOffset
	p.TrimStart = bag.TrimStart
	if bag.TrimEnd != nil {
		p.HasTrimEnd, p.TrimEnd = true, *bag.TrimEnd
	}
	p.StartArrow, p.EndArrow, p.PathData, p.Points = bag.StartArrow, bag.EndArrow, bag.PathData, bag.Points
	p.Text, p.Font, p.FontSize, p.FontWeight = bag.Text, bag.Font, bag.FontSize, bag.FontWeight
	p.Color, p.TextAlign, p.LineHeight, p.LetterSpacing = bag.Color, bag.TextAlign, bag.LineHeight, bag.LetterSpacing
	p.Lang, p.Theme, p.Code, p.ScrollY = bag.Lang, bag.Theme, bag.Code, bag.ScrollY
	p.Src, p.Fit, p.ShaderSrc, p.Uniforms = bag.Src, bag.Fit, bag.ShaderSrc, bag.Uniforms
	return p
}

func decodePadding(raw json.RawMessage) (top, right, bottom, left float64) {
	if len(raw) == 0 {
		return 0, 0, 0, 0
	}
	var single float64
	if json.Unmarshal(raw, &single) == nil {
		return single, single, single, single
	}
	var arr []float64
	if json.Unmarshal(raw, &arr) == nil {
		switch len(arr) {
		case 1:
			return arr[0], arr[0], arr[0], arr[0]
		case 2:
			return arr[0], arr[1], arr[0], arr[1]
		case 4:
			return arr[0], arr[1], arr[2], arr[3]
		}
	}
	return 0, 0, 0, 0
}

func applyTrackDTO(tl *Timeline, tr rawTrackDTO) {
	if tr.NodeID == "" {
		return
	}
	switch tr.Op {
	case "morphCode":
		tl.addCodeMorph(tr.NodeID, CodeMorphSegment{
			Start:  tr.Start,
			End:    tr.End,
			ToCode: tr.Code,
			ToLang: tr.Lang,
			Ease:   tr.Ease,
		})
		return
	case "selectCode":
		tl.addCodeSelect(tr.NodeID, CodeSelectSegment{
			Start:   tr.Start,
			End:     tr.End,
			Queries: tr.Queries,
			Clear:   tr.Clear,
			Ease:    tr.Ease,
		})
		return
	}

	var toMap map[string]json.RawMessage
	if err := json.Unmarshal(tr.Props, &toMap); err != nil {
		return
	}
	var fromMap map[string]json.RawMessage
	if len(tr.From) > 0 {
		_ = json.Unmarshal(tr.From, &fromMap)
	}
	var sp *SpringParams
	if tr.Op == "spring" {
		sp = &SpringParams{Stiffness: tr.Stiffness, Damping: tr.Damping, Mass: tr.Mass}
	}

	for key, rawVal := range toMap {
		if key == "uniforms" {
			var uMap map[string]float64
			if json.Unmarshal(rawVal, &uMap) == nil {
				for uk, uv := range uMap {
					tl.addFloat(tr.NodeID, "u."+uk, FloatSegment{
						Start: tr.Start, End: tr.End, To: uv, Ease: tr.Ease, Spring: sp,
					})
				}
			}
			continue
		}
		if key == "fill" || key == "stroke" || key == "color" {
			var s string
			if json.Unmarshal(rawVal, &s) == nil {
				if col, ok := ParseColor(s); ok {
					seg := ColorSegment{Start: tr.Start, End: tr.End, To: col, Ease: tr.Ease}
					if fRaw, okF := fromMap[key]; okF {
						var fs string
						if json.Unmarshal(fRaw, &fs) == nil {
							if fc, okC := ParseColor(fs); okC {
								seg.From, seg.HasFrom = fc, true
							}
						}
					}
					tl.addColor(tr.NodeID, key, seg)
				}
			}
			continue
		}
		if key == "text" {
			var s string
			if json.Unmarshal(rawVal, &s) == nil {
				tl.addString(tr.NodeID, "text", StringEvent{AtSecs: tr.End, Value: s})
			}
			continue
		}
		var num float64
		if json.Unmarshal(rawVal, &num) == nil {
			seg := FloatSegment{Start: tr.Start, End: tr.End, To: num, Ease: tr.Ease, Spring: sp}
			if fRaw, okF := fromMap[key]; okF {
				var fn float64
				if json.Unmarshal(fRaw, &fn) == nil {
					seg.From, seg.HasFrom = fn, true
				}
			}
			if key == "scale" {
				tl.addFloat(tr.NodeID, "scaleX", seg)
				tl.addFloat(tr.NodeID, "scaleY", seg)
			} else {
				tl.addFloat(tr.NodeID, key, seg)
			}
		}
	}
}
