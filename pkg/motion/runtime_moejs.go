package motion

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/MoeForge/moejs"
	"github.com/egoist/mygo/ui"
	"github.com/fsnotify/fsnotify"
	kitcore "vibevalley.dev/vibevalley/pkg/core"
)

const defaultRuntimeMemLim = 256 << 20 // 256 MiB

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
		return nil, errors.New("motion: empty project directory")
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
	Blurb      string        `json:"blurb"`
	Canvas     string        `json:"canvas"`
	Width      int           `json:"width"`
	Height     int           `json:"height"`
	FPS        float64       `json:"fps"`
	PosterTime float64       `json:"posterTime"`
	Background string        `json:"background"`
	Duration   float64       `json:"duration"`
	Fonts      []FontAsset   `json:"fonts"`
	Audio      []AudioClip   `json:"audio"`
	SFX        []SFXEvent    `json:"sfx"`
	Scenes     []rawSceneDTO `json:"scenes"`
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

// TranspileTSX rewrites JSX/TSX element syntax inside src into __jsx(...) calls
// while preserving exact newline counts (1:1 line-number parity with the input).
// Non-JSX TypeScript syntax (type annotations, generics, interfaces, arrow functions,
// comments, strings, template literals, and regexes) is preserved verbatim for moejs.CompileTS.
func TranspileTSX(src string) (out string, usedJSX bool) {
	t := &tsxTranspiler{src: src, n: len(src)}
	body := t.scanCode(0, false)
	if !t.usedJSX {
		return src, false
	}
	if !strings.Contains(body, "__jsx") {
		return body, false
	}
	// Prepend virtual runtime helper import on line 1 without adding any newline.
	const preamble = `import { __jsx, __Fragment } from "vv:motion"; `
	if strings.Contains(src, `"vv:motion"`) && strings.Contains(src, "__jsx") {
		return body, true
	}
	return preamble + body, true
}

type tsxTranspiler struct {
	src     string
	n       int
	pos     int
	usedJSX bool
}

// scanCode scans JS/TS code until EOF, or until a matching '}' when stopAtBrace is true.
func (t *tsxTranspiler) scanCode(braceDepth int, stopAtBrace bool) string {
	var sb strings.Builder
	sb.Grow(min(t.n-t.pos+32, 4096))

	// expectExpr tracks whether a `<` at the current position can start a JSX element
	// rather than a comparison operator or TypeScript generic argument list.
	expectExpr := true
	prevIdent := ""

	for t.pos < t.n {
		ch := t.src[t.pos]

		// Line comment
		if ch == '/' && t.pos+1 < t.n && t.src[t.pos+1] == '/' {
			start := t.pos
			t.pos += 2
			for t.pos < t.n && t.src[t.pos] != '\n' {
				t.pos++
			}
			sb.WriteString(t.src[start:t.pos])
			continue
		}
		// Block comment
		if ch == '/' && t.pos+1 < t.n && t.src[t.pos+1] == '*' {
			start := t.pos
			t.pos += 2
			for t.pos+1 < t.n && (t.src[t.pos] != '*' || t.src[t.pos+1] != '/') {
				t.pos++
			}
			if t.pos+1 < t.n {
				t.pos += 2
			}
			sb.WriteString(t.src[start:t.pos])
			continue
		}
		// Single or double quoted string
		if ch == '\'' || ch == '"' {
			sb.WriteString(t.scanString(ch))
			expectExpr = false
			prevIdent = ""
			continue
		}
		// Template literal (recursively transpile ${ ... } expressions!)
		if ch == '`' {
			sb.WriteString(t.scanTemplate())
			expectExpr = false
			prevIdent = ""
			continue
		}
		// Regex literal when in expression position
		if ch == '/' && expectExpr {
			sb.WriteString(t.scanRegex())
			expectExpr = false
			prevIdent = ""
			continue
		}

		// Brace tracking for JSX {expr} holes
		if ch == '{' {
			braceDepth++
			sb.WriteByte(ch)
			t.pos++
			expectExpr = true
			prevIdent = ""
			continue
		}
		if ch == '}' {
			if stopAtBrace && braceDepth == 0 {
				return sb.String()
			}
			if braceDepth > 0 {
				braceDepth--
			}
			sb.WriteByte(ch)
			t.pos++
			expectExpr = false
			prevIdent = ""
			continue
		}

		// Potential JSX element or fragment
		if ch == '<' && expectExpr && t.looksLikeJSX(prevIdent) {
			t.usedJSX = true
			sb.WriteString(t.parseJSXElement())
			expectExpr = false
			prevIdent = ""
			continue
		}

		// Whitespace: keep expectExpr unchanged
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			sb.WriteByte(ch)
			t.pos++
			continue
		}

		// Identifiers / keywords
		if isIdentStart(ch) {
			start := t.pos
			t.pos++
			for t.pos < t.n && isIdentPart(t.src[t.pos]) {
				t.pos++
			}
			word := t.src[start:t.pos]
			sb.WriteString(word)
			prevIdent = word
			expectExpr = isExprPrefixKeyword(word)
			continue
		}

		// Numbers
		if ch >= '0' && ch <= '9' {
			start := t.pos
			t.pos++
			for t.pos < t.n && (isIdentPart(t.src[t.pos]) || t.src[t.pos] == '.') {
				t.pos++
			}
			sb.WriteString(t.src[start:t.pos])
			expectExpr = false
			prevIdent = ""
			continue
		}

		// Two-char arrow `=>`
		if ch == '=' && t.pos+1 < t.n && t.src[t.pos+1] == '>' {
			sb.WriteString("=>")
			t.pos += 2
			expectExpr = true
			prevIdent = ""
			continue
		}

		// Punctuators
		sb.WriteByte(ch)
		t.pos++
		prevIdent = ""
		switch ch {
		case ')', ']':
			expectExpr = false
		case '(', '[', ',', ':', ';', '?', '=', '!', '&', '|', '+', '-', '*', '%', '^', '~', '<', '>':
			expectExpr = true
		case '.':
			expectExpr = false
		default:
			expectExpr = false
		}
	}
	return sb.String()
}

func (t *tsxTranspiler) scanString(quote byte) string {
	start := t.pos
	t.pos++
	for t.pos < t.n {
		c := t.src[t.pos]
		if c == '\\' && t.pos+1 < t.n {
			t.pos += 2
			continue
		}
		t.pos++
		if c == quote {
			break
		}
	}
	return t.src[start:t.pos]
}

func (t *tsxTranspiler) scanRegex() string {
	start := t.pos
	t.pos++ // skip opening '/'
	inClass := false
	for t.pos < t.n {
		c := t.src[t.pos]
		if c == '\\' && t.pos+1 < t.n {
			t.pos += 2
			continue
		}
		if c == '[' {
			inClass = true
		} else if c == ']' {
			inClass = false
		} else if c == '/' && !inClass {
			t.pos++
			for t.pos < t.n && isIdentPart(t.src[t.pos]) {
				t.pos++
			}
			break
		} else if c == '\n' {
			break
		}
		t.pos++
	}
	return t.src[start:t.pos]
}

func (t *tsxTranspiler) scanTemplate() string {
	var sb strings.Builder
	sb.WriteByte('`')
	t.pos++ // skip '`'
	for t.pos < t.n {
		c := t.src[t.pos]
		if c == '\\' && t.pos+1 < t.n {
			sb.WriteString(t.src[t.pos : t.pos+2])
			t.pos += 2
			continue
		}
		if c == '`' {
			sb.WriteByte('`')
			t.pos++
			break
		}
		if c == '$' && t.pos+1 < t.n && t.src[t.pos+1] == '{' {
			sb.WriteString("${")
			t.pos += 2
			sb.WriteString(t.scanCode(0, true))
			if t.pos < t.n && t.src[t.pos] == '}' {
				sb.WriteByte('}')
				t.pos++
			}
			continue
		}
		sb.WriteByte(c)
		t.pos++
	}
	return sb.String()
}

// looksLikeJSX checks whether `<` at t.pos starts a JSX element/fragment rather than a TS generic.
func (t *tsxTranspiler) looksLikeJSX(prevIdent string) bool {
	if prevIdent == "type" || prevIdent == "interface" || prevIdent == "extends" || prevIdent == "implements" || prevIdent == "as" {
		return false
	}
	if t.pos+1 >= t.n {
		return false
	}
	next := t.src[t.pos+1]
	// Fragment `<>`
	if next == '>' {
		return true
	}
	if !isIdentStart(next) {
		return false
	}
	// Scan tag name (`Foo` or `Foo.Bar`)
	i := t.pos + 1
	for i < t.n && (isIdentPart(t.src[i]) || t.src[i] == '.' || t.src[i] == '-') {
		i++
	}
	if i >= t.n {
		return false
	}
	// Reject TS generic arrow `<T,>(...)` or `<T extends ...>`
	j := i
	for j < t.n && (t.src[j] == ' ' || t.src[j] == '\t') {
		j++
	}
	if j < t.n && t.src[j] == ',' {
		return false
	}
	if strings.HasPrefix(t.src[j:], "extends") && (j+7 >= t.n || !isIdentPart(t.src[j+7])) {
		return false
	}
	// After tag name must come whitespace, `/`, or `>`.
	c := t.src[i]
	if c == '>' {
		// Disambiguate `<T>(x) =>` vs `<Rect>...</Rect>`: if immediately followed by `(` without closing tag, it's TS generic.
		after := i + 1
		for after < t.n && (t.src[after] == ' ' || t.src[after] == '\t') {
			after++
		}
		if after < t.n && t.src[after] == '(' && !strings.Contains(t.src[after:min(t.n, after+200)], "</") {
			return false
		}
		return true
	}
	return c == '/' || c == ' ' || c == '\t' || c == '\n' || c == '\r'
}

func (t *tsxTranspiler) parseJSXElement() string {
	// Skip '<'
	t.pos++
	// Fragment `<>...</>`
	if t.pos < t.n && t.src[t.pos] == '>' {
		t.pos++
		children := t.parseJSXChildren("")
		var sb strings.Builder
		sb.WriteString("__jsx(__Fragment, null")
		for _, ch := range children {
			sb.WriteString(", ")
			sb.WriteString(ch)
		}
		sb.WriteByte(')')
		return sb.String()
	}

	tagStart := t.pos
	for t.pos < t.n && (isIdentPart(t.src[t.pos]) || t.src[t.pos] == '.' || t.src[t.pos] == '-') {
		t.pos++
	}
	tagName := t.src[tagStart:t.pos]

	tagExpr := tagName
	if len(tagName) > 0 && unicode.IsLower(rune(tagName[0])) && !strings.Contains(tagName, ".") {
		tagExpr = strconv.Quote(tagName)
	}

	propsExpr, selfClosing := t.parseJSXProps()
	var children []string
	if !selfClosing {
		children = t.parseJSXChildren(tagName)
	}

	var sb strings.Builder
	sb.WriteString("__jsx(")
	sb.WriteString(tagExpr)
	sb.WriteString(", ")
	sb.WriteString(propsExpr)
	for _, ch := range children {
		sb.WriteString(", ")
		sb.WriteString(ch)
	}
	sb.WriteByte(')')
	return sb.String()
}

func (t *tsxTranspiler) parseJSXProps() (propsExpr string, selfClosing bool) {
	type propSeg struct {
		isSpread bool
		text     string
	}
	var segs []propSeg
	var curKV []string
	flushKV := func() {
		if len(curKV) > 0 {
			segs = append(segs, propSeg{text: "{" + strings.Join(curKV, ", ") + "}"})
			curKV = nil
		}
	}

	var trailingNewlines strings.Builder
	for t.pos < t.n {
		// Preserve newlines inside opening tags to keep 1:1 line numbering!
		for t.pos < t.n {
			c := t.src[t.pos]
			if c == ' ' || c == '\t' || c == '\r' {
				t.pos++
			} else if c == '\n' {
				trailingNewlines.WriteByte('\n')
				t.pos++
			} else {
				break
			}
		}
		if t.pos >= t.n {
			break
		}
		if t.src[t.pos] == '/' && t.pos+1 < t.n && t.src[t.pos+1] == '/' {
			t.pos += 2
			for t.pos < t.n && t.src[t.pos] != '\n' {
				t.pos++
			}
			continue
		}
		if t.src[t.pos] == '/' && t.pos+1 < t.n && t.src[t.pos+1] == '*' {
			t.pos += 2
			for t.pos+1 < t.n && (t.src[t.pos] != '*' || t.src[t.pos+1] != '/') {
				if t.src[t.pos] == '\n' {
					trailingNewlines.WriteByte('\n')
				}
				t.pos++
			}
			if t.pos+1 < t.n {
				t.pos += 2
			}
			continue
		}
		if t.src[t.pos] == '/' && t.pos+1 < t.n && t.src[t.pos+1] == '>' {
			t.pos += 2
			selfClosing = true
			break
		}
		if t.src[t.pos] == '>' {
			t.pos++
			break
		}
		// Spread attribute `{...expr}`
		if t.src[t.pos] == '{' {
			nl := trailingNewlines.String()
			trailingNewlines.Reset()
			t.pos++
			expr := strings.TrimSpace(t.scanCode(0, true))
			if t.pos < t.n && t.src[t.pos] == '}' {
				t.pos++
			}
			expr = strings.TrimPrefix(expr, "...")
			flushKV()
			segs = append(segs, propSeg{isSpread: true, text: nl + "(" + expr + ")"})
			continue
		}
		// Attribute name
		nl := trailingNewlines.String()
		trailingNewlines.Reset()
		nameStart := t.pos
		for t.pos < t.n && (isIdentPart(t.src[t.pos]) || t.src[t.pos] == '-' || t.src[t.pos] == ':') {
			t.pos++
		}
		attrName := t.src[nameStart:t.pos]
		if attrName == "" {
			t.pos++
			continue
		}
		keyExpr := attrName
		if strings.ContainsAny(attrName, "-:") {
			keyExpr = strconv.Quote(attrName)
		}
		// Skip horizontal whitespace before '='
		for t.pos < t.n && (t.src[t.pos] == ' ' || t.src[t.pos] == '\t') {
			t.pos++
		}
		if t.pos >= t.n || t.src[t.pos] != '=' {
			curKV = append(curKV, nl+keyExpr+": true")
			continue
		}
		t.pos++ // skip '='
		for t.pos < t.n && (t.src[t.pos] == ' ' || t.src[t.pos] == '\t') {
			t.pos++
		}
		if t.pos >= t.n {
			break
		}
		var valExpr string
		switch t.src[t.pos] {
		case '"', '\'':
			valExpr = t.scanString(t.src[t.pos])
		case '{':
			t.pos++
			valExpr = t.scanCode(0, true)
			if t.pos < t.n && t.src[t.pos] == '}' {
				t.pos++
			}
		default:
			valExpr = "true"
		}
		curKV = append(curKV, nl+keyExpr+": "+valExpr)
	}
	flushKV()

	nlTail := trailingNewlines.String()
	switch len(segs) {
	case 0:
		return "null" + nlTail, selfClosing
	case 1:
		if segs[0].isSpread {
			return "Object.assign({}, " + segs[0].text + ")" + nlTail, selfClosing
		}
		return segs[0].text + nlTail, selfClosing
	default:
		parts := make([]string, 0, len(segs)+1)
		parts = append(parts, "{}")
		for _, s := range segs {
			parts = append(parts, s.text)
		}
		return "Object.assign(" + strings.Join(parts, ", ") + ")" + nlTail, selfClosing
	}
}

func (t *tsxTranspiler) parseJSXChildren(closingTag string) []string {
	var children []string
	var pendingNL strings.Builder

	for t.pos < t.n {
		// Closing tag `</Tag>` or `</>`
		if t.src[t.pos] == '<' && t.pos+1 < t.n && t.src[t.pos+1] == '/' {
			t.pos += 2
			for t.pos < t.n && t.src[t.pos] != '>' {
				if t.src[t.pos] == '\n' {
					pendingNL.WriteByte('\n')
				}
				t.pos++
			}
			if t.pos < t.n && t.src[t.pos] == '>' {
				t.pos++
			}
			if pendingNL.Len() > 0 && len(children) > 0 {
				children[len(children)-1] += pendingNL.String()
			}
			return children
		}
		// Nested JSX element
		if t.src[t.pos] == '<' {
			el := pendingNL.String() + t.parseJSXElement()
			pendingNL.Reset()
			children = append(children, el)
			continue
		}
		// Expression container `{expr}`
		if t.src[t.pos] == '{' {
			t.pos++
			expr := t.scanCode(0, true)
			if t.pos < t.n && t.src[t.pos] == '}' {
				t.pos++
			}
			trimmed := strings.TrimSpace(expr)
			if trimmed == "" || isCommentOnly(trimmed) {
				// Keep newlines from empty/comment-only `{/* comment */}` blocks!
				for i := range len(expr) {
					if expr[i] == '\n' {
						pendingNL.WriteByte('\n')
					}
				}
				continue
			}
			children = append(children, pendingNL.String()+"("+expr+")")
			pendingNL.Reset()
			continue
		}
		// Raw JSX text until next '<' or '{'
		textStart := t.pos
		for t.pos < t.n && t.src[t.pos] != '<' && t.src[t.pos] != '{' {
			t.pos++
		}
		raw := t.src[textStart:t.pos]
		nlCount := strings.Count(raw, "\n")
		cleaned := cleanJSXText(raw)
		if cleaned == "" {
			for range nlCount {
				pendingNL.WriteByte('\n')
			}
			continue
		}
		children = append(children, pendingNL.String()+strconv.Quote(cleaned)+strings.Repeat("\n", nlCount))
		pendingNL.Reset()
	}
	return children
}

func cleanJSXText(raw string) string {
	lines := strings.Split(raw, "\n")
	var out []string
	for i, line := range lines {
		l := line
		if i > 0 {
			l = strings.TrimLeft(l, " \t\r")
		}
		if i < len(lines)-1 {
			l = strings.TrimRight(l, " \t\r")
		}
		if l != "" {
			out = append(out, l)
		}
	}
	return strings.Join(out, " ")
}

func isCommentOnly(s string) bool {
	return strings.HasPrefix(s, "/*") && strings.HasSuffix(s, "*/") && strings.Index(s, "*/") == len(s)-2
}

func isIdentStart(c byte) bool {
	return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c == '_' || c == '$'
}

func isIdentPart(c byte) bool {
	return isIdentStart(c) || (c >= '0' && c <= '9')
}

func isExprPrefixKeyword(w string) bool {
	switch w {
	case "return", "yield", "await", "throw", "case", "default", "typeof", "void", "delete", "in", "instanceof", "of", "else", "do", "new", "export":
		return true
	default:
		return false
	}
}

//go:embed sdk/jsx_runtime.ts
var sdkJSXRuntimeTS string

//go:embed sdk/scene2d_core.ts
var sdkScene2DCoreTS string

//go:embed sdk/scene2d_nodes.ts
var sdkScene2DNodesTS string

//go:embed sdk/scene2d_layout.ts
var sdkScene2DLayoutTS string

//go:embed sdk/painter2d.ts
var sdkPainter2DTS string

//go:embed sdk/world3d.ts
var sdkWorld3DTS string

//go:embed sdk/gpu.ts
var sdkGPUTS string

//go:embed sdk/core.ts
var sdkCoreTS string

//go:embed sdk/kit.ts
var sdkKitTS string

//go:embed sdk/kit_composer.ts
var sdkKitComposerTS string

//go:embed sdk/kit_ruby.ts
var sdkKitRubyTS string

func sdkKitSource() string {
	return sdkKitTS + "\n" + sdkKitComposerTS + "\n" + sdkKitRubyTS
}

var (
	sdkModMu    sync.Mutex
	sdkModCache = make(map[string]*moejs.Module)
)

func compileCachedSDKModule(name, src string) (*moejs.Module, error) {
	sdkModMu.Lock()
	defer sdkModMu.Unlock()
	if m, ok := sdkModCache[name]; ok {
		return m, nil
	}
	m, err := moejs.CompileTS(name, src)
	if err != nil {
		return nil, err
	}
	sdkModCache[name] = m
	return m, nil
}

// resolveBuiltinModule compiles (once per process) and returns the built-in
// "vv:motion" and "vv:motion/kit" virtual ES modules. Internal "vv:motion/_*"
// modules are only accessible to built-in SDK modules, never to user scripts.
func resolveBuiltinModule(spec string, internalAllowed bool) (*moejs.Module, error) {
	switch spec {
	case "vv:motion":
		return compileCachedSDKModule("vv:motion", sdkCoreTS)
	case "vv:motion/kit":
		return compileCachedSDKModule("vv:motion/kit", sdkKitSource())
	}
	if !internalAllowed {
		return nil, nil
	}
	switch spec {
	case "vv:motion/_jsx":
		return compileCachedSDKModule("vv:motion/_jsx", sdkJSXRuntimeTS)
	case "vv:motion/_scene2d":
		return compileCachedSDKModule("vv:motion/_scene2d", sdkScene2DCoreTS+"\n"+sdkScene2DNodesTS+"\n"+sdkScene2DLayoutTS)
	case "vv:motion/_painter2d":
		return compileCachedSDKModule("vv:motion/_painter2d", sdkPainter2DTS)
	case "vv:motion/_world3d":
		return compileCachedSDKModule("vv:motion/_world3d", sdkWorld3DTS)
	case "vv:motion/_gpu":
		return compileCachedSDKModule("vv:motion/_gpu", sdkGPUTS)
	default:
		return nil, nil
	}
}

const envDTSContent = `declare module "vv:motion" {
  export function defineMotion(cfg: any): any;
  export function scene(id: string, optsOrFn: any, fn?: any): any;
  export function val<T>(initial: T): { (): T; set(v: T): void; map<U>(fn: (v: T) => U): () => U };
  export function ref<T = any>(): { (v?: T): T; current: T | null };
  export function refs<T = any>(): T[] & { (v?: T): T[] };
  export function at(start: number, end: number, easeFn?: any): number;
  export function springAt(start: number, opts?: { mass?: number; stiffness?: number; damping?: number }): number;
  export const ease: Record<string, (t: number) => number> & { cubicBezier(x1: number, y1: number, x2: number, y2: number): (t: number) => number };
  export const fx: {
    paper(preset?: any): any;
    grain(amount?: number): any;
    blur(radius: number): any;
    shadow(opts: { blur?: number; color?: string; offset?: [number, number] }): any;
    bloom(strength: number, threshold?: number, radius?: number): any;
    vignette(amount?: number): any;
    glass(opts?: { blur?: number; tint?: string; sheen?: number }): any;
    sheen(amount?: number, angle?: number): any;
    shader(msl: string, uniforms?: Record<string, any>): any;
  };
  export const grad: {
    linear(angleDeg: number, stops: [number, string][]): any;
    radial(stops: [number, string][], cx?: number, cy?: number, r?: number): any;
  };
  export const geo: Record<string, (...args: any[]) => any>;
  export const mat: Record<string, (...args: any[]) => any>;
  export const gpu: Record<string, (...args: any[]) => any>;
  export function createLayer(w: number, h: number, fn: (p: any) => void): any;
  export function Box(props?: any, ...children: any[]): any;
  export function Text(props?: any, ...children: any[]): any;
  export function Vector(props?: any, ...children: any[]): any;
  export function Media(props?: any, ...children: any[]): any;
  export function Audio(props?: any): any;
  export function Canvas(props?: any): any;
  export function Shader(props?: any): any;
  export function World3D(props?: any, ...children: any[]): any;
  export function Group3D(props?: any, ...children: any[]): any;
  export function Mesh3D(props?: any): any;
  export function Light3D(props?: any): any;
  export function Sky3D(props?: any): any;
  export function Dust3D(props?: any): any;
  export function svgPath(d: string): any;
  export function createDiscBatch(capacity?: number): any;
  export function createLineBatch(capacity?: number): any;
  export function readJSON<T = any>(relPath: string): T | null;
  export function useTime(): number;
  export function useStage(): { width: number; height: number; fps: number };
  export function measureText(str: string, font?: any): { width: number; height: number };
  export function layoutTextRuns(str: string, opts?: any): { width: number; height: number; lineCount: number; runs: any[] };
  export function tokenizeCode(code: string, lang?: string, theme?: string): any[];
  export function __jsx(tag: any, props: any, ...children: any[]): any;
  export const __Fragment: unique symbol;
}

declare module "vv:motion/kit" {
  type RubyValue = number | (() => number);
  export interface RubyProps {
    size?: number;
    sides?: number;
    color?: string | (() => string);
    speed?: number;
    angle?: RubyValue;
    tilt?: RubyValue;
    rotate?: RubyValue;
    x?: RubyValue;
    y?: RubyValue;
    scale?: RubyValue;
    opacity?: RubyValue;
  }
  export function Ruby(props?: RubyProps): any;
  export function story(cfg: any): any;
  export function Subtitles(props: any): any;
  export function CodeView(props: any): any;
  export function WindowFrame(props: any, ...children: any[]): any;
  export function Camera2D(props: any, ...children: any[]): any;
  export const sketch: { wobblePath(pts: [number, number][], opts?: any): string; hatchRect(w: number, h: number, opts?: any): string };
  export function RoughBox(props: any, ...children: any[]): any;
  export function WriteOn(props: any): any;
  export function NumberTicker(props: any): any;
  export function LineChart(props: any): any;
  export function BarGroup(props: any): any;
  export function Callout(props: any): any;
  export function SplitText(props: any): any;
  export function CodeMorph(props: any): any;
  export function CursorRig(props: any): any;
  export function StageCamera(props: any, ...children: any[]): any;
  export function MorphSurface(props: any): any;
}
`

// WriteEnvDTS writes env.d.ts and tsconfig.json into dir for IDE / AI Agent TSX autocomplete.
func WriteEnvDTS(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "env.d.ts"), []byte(envDTSContent), 0o644); err != nil {
		return err
	}
	const tsconfig = "{\n  \"compilerOptions\": {\n    \"target\": \"ES2022\",\n    \"module\": \"ESNext\",\n    \"jsx\": \"preserve\",\n    \"strict\": true,\n    \"noEmit\": true\n  },\n  \"include\": [\"**/*.ts\", \"**/*.tsx\", \"env.d.ts\"]\n}\n"
	return os.WriteFile(filepath.Join(dir, "tsconfig.json"), []byte(tsconfig), 0o644)
}

// Watcher monitors a motion project directory for .ts/.tsx edits and triggers
// debounced hot-reloads without interrupting Studio playback.
type Watcher struct {
	fw      *fsnotify.Watcher
	tasks   *kitcore.TaskGroup
	closeMu sync.Mutex
	closed  bool
}

// WatchProject watches dir (and scenes/ if present) and invokes onReload with the freshly
// compiled *Project (or compile error) whenever a .ts/.tsx/.js/.jsx file changes.
func WatchProject(dir string, onReload func(proj *Project, err error)) (*Watcher, error) {
	fw, err := fsnotify.NewWatcher()
	if err != nil {
		return nil, err
	}
	_ = fw.Add(dir)
	for _, sub := range []string{"scenes", "components", "nodes", "src"} {
		p := filepath.Join(dir, sub)
		if info, err := os.Stat(p); err == nil && info.IsDir() {
			_ = fw.Add(p)
		}
	}

	tg := kitcore.NewTaskGroup(context.Background())
	w := &Watcher{fw: fw, tasks: tg}
	tg.Go("motion-watch", func(ctx context.Context) {
		var timer *time.Timer
		var timerC <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				if timer != nil {
					timer.Stop()
				}
				return
			case ev, ok := <-fw.Events:
				if !ok {
					return
				}
				ext := strings.ToLower(filepath.Ext(ev.Name))
				if ext != ".tsx" && ext != ".ts" && ext != ".jsx" && ext != ".js" {
					continue
				}
				if timer != nil {
					timer.Stop()
				}
				timer = time.NewTimer(45 * time.Millisecond)
				timerC = timer.C
			case <-timerC:
				timerC = nil
				proj, rErr := OpenProjectContext(ctx, dir)
				if ctx.Err() == nil && onReload != nil {
					onReload(proj, rErr)
				}
			case _, ok := <-fw.Errors:
				if !ok {
					return
				}
			}
		}
	})
	return w, nil
}

// Close stops watching and releases the fsnotify descriptor.
func (w *Watcher) Close() {
	if w == nil {
		return
	}
	w.closeMu.Lock()
	if w.closed {
		w.closeMu.Unlock()
		return
	}
	w.closed = true
	w.closeMu.Unlock()
	_ = w.tasks.Shutdown(time.Second)
	_ = w.fw.Close()
}
