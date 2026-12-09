package video

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	bizvideo "vibevalley.dev/vibevalley/gui/components/biz/videoeditor"
	"vibevalley.dev/vibevalley/kit/dolly"
	"vibevalley.dev/vibevalley/kit/vfs"
)

func scanDollyProjectAssetFiles(dir string) []dollyProjectAssetFile {
	if dir == "" || strings.HasPrefix(dir, "~") {
		return nil
	}
	info, err := os.Stat(dir)
	if err != nil || !info.IsDir() {
		return nil
	}
	var out []dollyProjectAssetFile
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
		out = append(out, dollyProjectAssetFile{
			Path:  e.RelPath,
			Name:  e.Name,
			Kind:  classifyDollyAssetKind(e.Name),
			Bytes: e.Size,
		})
		return true
	})
	slices.SortFunc(out, func(a, b dollyProjectAssetFile) int {
		return strings.Compare(a.Path, b.Path)
	})
	return out
}

func classifyDollyAssetKind(name string) string {
	lower := strings.ToLower(name)
	if lower == "dolly.json" || lower == "manifest.json" || lower == "package.json" {
		return "Manifest"
	}
	switch strings.ToLower(filepath.Ext(lower)) {
	case ".js", ".mjs", ".ts", ".tsx":
		return "Script"
	case ".json":
		return "Spec"
	case ".wav", ".mp3", ".ogg", ".flac", ".m4a":
		return "Audio"
	case ".png", ".jpg", ".jpeg", ".svg", ".webp", ".mp4", ".mov":
		return "Asset"
	default:
		return "Other"
	}
}

func ensureProjectFilesPopulated(entry *dollyCatalogEntry) {
	if entry == nil {
		return
	}
	if len(entry.Keyframes) == 0 {
		entry.Keyframes = defaultDollyKeyframes(entry.DurationSecs)
	}
	if len(entry.Files) > 0 {
		return
	}
	if scanned := scanDollyProjectAssetFiles(entry.Root); len(scanned) > 0 {
		entry.Files = scanned
		return
	}
	manifestJSON := fmt.Sprintf("{\n  \"name\": %q,\n  \"width\": %d,\n  \"height\": %d,\n  \"fps\": %d,\n  \"duration\": %.1f\n}\n",
		entry.Name, entry.Width, entry.Height, entry.FPS, entry.DurationSecs)
	introScript := defaultDollyScriptSource(entry.Name + " · Intro")
	outroScript := defaultDollyScriptSource(entry.Name + " · Outro")
	entry.FileSources = map[string]string{
		"dolly.json":      manifestJSON,
		"scenes/intro.js": introScript,
		"scenes/main.js":  entry.Script,
		"scenes/outro.js": outroScript,
	}
	entry.Files = []dollyProjectAssetFile{
		{Path: "dolly.json", Name: "dolly.json", Kind: "Manifest", Bytes: int64(len(manifestJSON))},
		{Path: "scenes/intro.js", Name: "intro.js", Kind: "Script", Bytes: int64(len(introScript))},
		{Path: "scenes/main.js", Name: "main.js", Kind: "Script", Bytes: int64(len(entry.Script))},
		{Path: "scenes/outro.js", Name: "outro.js", Kind: "Script", Bytes: int64(len(outroScript))},
		{Path: "audio/synth-pulse.wav", Name: "synth-pulse.wav", Kind: "Audio", Bytes: 128400},
	}
}

func defaultDollyKeyframes(dur float64) []dollyKeyframeItem {
	mid := math.Round(dur*0.35*10) / 10
	end := math.Round(dur*0.80*10) / 10
	return []dollyKeyframeItem{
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

func flattenDollyOutline(node *dolly.DollyNode, depth int) []dollyOutlineRow {
	if node == nil {
		return nil
	}
	id := node.ID
	if id == "" {
		id = fmt.Sprintf("node-%d", depth)
	}
	kind := node.Kind
	if kind == "" {
		kind = "node"
	}
	var x, y, w, h, rot float64
	op := 1.0
	if node.X != nil && node.X.Static != nil {
		x = *node.X.Static
	}
	if node.Y != nil && node.Y.Static != nil {
		y = *node.Y.Static
	}
	if node.Width != nil {
		w = *node.Width
	}
	if node.Height != nil {
		h = *node.Height
	}
	if node.Opacity != nil && node.Opacity.Static != nil {
		op = *node.Opacity.Static
	}
	if node.Rotation != nil && node.Rotation.Static != nil {
		rot = *node.Rotation.Static
	}
	fillHex := ""
	if node.Fill != nil {
		fillHex = node.Fill.Color
	}
	summary := node.Label
	if summary == "" {
		summary = node.Text
	}
	if runes := []rune(summary); len(runes) > 14 {
		summary = string(runes[:14]) + "…"
	}
	rows := []dollyOutlineRow{{
		ID:       id,
		Kind:     kind,
		Depth:    depth,
		X:        x,
		Y:        y,
		W:        w,
		H:        h,
		Opacity:  op,
		Rotation: rot,
		FillHex:  fillHex,
		Summary:  summary,
		NodePtr:  node,
	}}
	for i := range node.Children {
		rows = append(rows, flattenDollyOutline(&node.Children[i], depth+1)...)
	}
	return rows
}

func formatDollyDuration(secs float64) string {
	if secs <= 0 || math.IsNaN(secs) || math.IsInf(secs, 0) {
		return "--:--"
	}
	total := int(math.Round(secs))
	return fmt.Sprintf("%d:%02d", total/60, total%60)
}

func formatTimecode(secs float64, fps int) string {
	return bizvideo.FormatTimecode(secs, fps)
}

func defaultDollyScenes(dur float64) []dollySceneTrackItem {
	s1 := math.Round(dur*0.25*10) / 10
	s2 := math.Round(dur*0.50*10) / 10
	s3 := math.Max(1.0, math.Round((dur-s1-s2)*10)/10)
	return []dollySceneTrackItem{
		{ID: "sc-intro", Label: "Intro", File: "scenes/intro.js", StartSecs: 0, DurationSecs: s1},
		{ID: "sc-main", Label: "Main Stage", File: "scenes/main.js", StartSecs: s1, DurationSecs: s2},
		{ID: "sc-outro", Label: "Outro", File: "scenes/outro.js", StartSecs: s1 + s2, DurationSecs: s3},
	}
}

func defaultDollyScriptSource(name string) string {
	return fmt.Sprintf(`// Dolly Scene Script — %s
function scene(t) {
  const p = dolly.ease("cubicOut", Math.min(1, t / 2.0));
  return {
    width: 640,
    height: 360,
    duration: 3.0,
    background: "#161412",
    root: {
      kind: "node",
      id: "root",
      children: [
        {
          kind: "rect",
          id: "hero-card",
          x: 60 + p * 80,
          y: 90,
          width: 440,
          height: 180,
          radius: 18,
          fill: "#2A2438",
          stroke: "#7C5CFF",
          strokeWidth: 2,
          label: "%s"
        }
      ]
    }
  };
}
`, name, name)
}

// defaultDollyCatalog populates the 12 canonical Dolly showcase projects matching
// /tmp/vv-vdp-baseline/video-light.png 1:1, each backed by a real DollySceneSpec rendered via kit/dolly.PaintFrame.
func defaultDollyCatalog() []*dollyCatalogEntry {
	audio := []dollyAudioTrackItem{{ID: "bgm", Label: "Synth Pulse · 120 BPM", Gain: 0.78}}
	return []*dollyCatalogEntry{
		{
			ID: "P932-asset-code", Name: "P932-asset-code", Root: "~/dolly/P932-asset-code",
			Blurb: "motion-craft's P932 (code as an asset), ported scene for scene",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 548, PosterTime: 1.4,
			Spec: buildPosterSpecNodeGraph("P932-asset-code"), Script: defaultDollyScriptSource("P932-asset-code"),
			Scenes: defaultDollyScenes(548), AudioTracks: audio,
		},
		{
			ID: "P001-basic", Name: "P001-basic", Root: "~/dolly/P001-basic",
			Blurb: "the purple stage (紫光舞台样片), the channel's look, its scenes, the paper and grain shader...",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 162, PosterTime: 1.2,
			Spec: buildPosterSpecPurpleStage("1,284,930", "总播放量 · 最近 30 天", "+38% 同比上升"), Script: defaultDollyScriptSource("P001-basic"),
			Scenes: defaultDollyScenes(162), AudioTracks: audio,
		},
		{
			ID: "P002-llm", Name: "P002-llm", Root: "~/dolly/P002-llm",
			Blurb: "大模型 B-roll, diagrams under glass, six shader backgrounds, bloom, a moving camera",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 155, PosterTime: 1.1,
			Spec: buildPosterSpecLLMGrid(), Script: defaultDollyScriptSource("P002-llm"),
			Scenes: defaultDollyScenes(155), AudioTracks: audio,
		},
		{
			ID: "P003-raven", Name: "P003-raven", Root: "~/dolly/P003-raven",
			Blurb: "Raven tells how it was made, one commit at a time",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 128, PosterTime: 0.9,
			Spec: buildPosterSpecPaperStory("#F6F1E3", "#2A2622", "#8FB6D9", "I'll fly a long way for an answer,", "Deep research"), Script: defaultDollyScriptSource("P003-raven"),
			Scenes: defaultDollyScenes(128), AudioTracks: audio,
		},
		{
			ID: "P004-cherry", Name: "P004-cherry", Root: "~/dolly/P004-cherry",
			Blurb: "Cherry Studio, the story of the repo",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 133, PosterTime: 1.0,
			Spec: buildPosterSpecCherryRepo(), Script: defaultDollyScriptSource("P004-cherry"),
			Scenes: defaultDollyScenes(133), AudioTracks: audio,
		},
		{
			ID: "P005-lobehub", Name: "P005-lobehub", Root: "~/dolly/P005-lobehub",
			Blurb: "LobeHub · 一颗脑袋的脑洞",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 125, PosterTime: 1.0,
			Spec: buildPosterSpecPaperStory("#F4EFE3", "#36406B", "#D8894C", "2024年8月21日，我戴上学士帽，", "知识库"), Script: defaultDollyScriptSource("P005-lobehub"),
			Scenes: defaultDollyScenes(125), AudioTracks: audio,
		},
		{
			ID: "P006-cc-switch", Name: "P006-cc-switch", Root: "~/dolly/P006-cc-switch",
			Blurb: "CC Switch · 从一个开关，到一整面墙",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 127, PosterTime: 1.0,
			Spec: buildPosterSpecMCPSwitch(), Script: defaultDollyScriptSource("P006-cc-switch"),
			Scenes: defaultDollyScenes(127), AudioTracks: audio,
		},
		{
			ID: "P007-maka", Name: "P007-maka", Root: "~/dolly/P007-maka",
			Blurb: "Apache Maka, a ten-second sample",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 10, PosterTime: 0.6,
			Spec: buildPosterSpecPaperStory("#F7F3E9", "#78A9E6", "#A4C7F0", "2026年5月19日，我写下", "Apache Maka"), Script: defaultDollyScriptSource("P007-maka"),
			Scenes: defaultDollyScenes(10), AudioTracks: audio,
		},
		{
			ID: "P008-raven-promo-v3", Name: "P008-raven-promo-v3", Root: "~/dolly/P008-raven-promo-v3",
			Blurb: "the Raven 0.2.0 trailer, native",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 63, PosterTime: 0.8,
			Spec: buildPosterSpecPromoDeck(), Script: defaultDollyScriptSource("P008-raven-promo-v3"),
			Scenes: defaultDollyScenes(63), AudioTracks: audio,
		},
		{
			ID: "P009-showcase", Name: "P009-showcase", Root: "~/dolly/P009-showcase",
			Blurb: "every part of @dolly/graphics/2d in one project",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 28, PosterTime: 0.7,
			Spec: buildPosterSpecTaffyShowcase(), Script: defaultDollyScriptSource("P009-showcase"),
			Scenes: defaultDollyScenes(28), AudioTracks: audio,
		},
		{
			ID: "P010-video-wall", Name: "P010-video-wall", Root: "~/dolly/P010-video-wall",
			Blurb: "a wall of playing videos in depth around a title, video() on Canvas nodes",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 10, PosterTime: 0.5,
			Spec: buildPosterSpecVideoWall(), Script: defaultDollyScriptSource("P010-video-wall"),
			Scenes: defaultDollyScenes(10), AudioTracks: audio,
		},
		{
			ID: "P011-dolly-reel/ai", Name: "P011-dolly-reel/ai", Root: "~/dolly/P011-dolly-reel/ai",
			Blurb: "everything Dolly does, cut fast to 150 BPM, as a reel and as an AI lesson",
			Width: 1920, Height: 1080, FPS: 60, DurationSecs: 45, PosterTime: 1.0,
			Spec: buildPosterSpecWordVectors(), Script: defaultDollyScriptSource("P011-dolly-reel/ai"),
			Scenes: defaultDollyScenes(45), AudioTracks: audio,
		},
	}
}

func paintHex(c string) *dolly.DollyPaint { return &dolly.DollyPaint{Color: c} }

func buildPosterSpecNodeGraph(title string) *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#0D0D0F",
		Root: dolly.DollyNode{
			Kind: "node", ID: "root",
			Children: []dolly.DollyNode{
				{Kind: "rect", ID: "trigger", X: dolly.StaticNum(26), Y: dolly.StaticNum(32), Width: new(float64(180)), Height: new(float64(58)), Radius: dolly.StaticNum(10), Fill: paintHex("#1A1714"), Stroke: paintHex("#D97736"), StrokeWidth: dolly.StaticNum(2)},
				{Kind: "txt", ID: "t-trigger", X: dolly.StaticNum(42), Y: dolly.StaticNum(52), FontSize: dolly.StaticNum(14), Fill: paintHex("#F5A25D"), Text: "ON update"},
				{Kind: "rect", ID: "if-grounded", X: dolly.StaticNum(26), Y: dolly.StaticNum(122), Width: new(float64(170)), Height: new(float64(64)), Radius: dolly.StaticNum(10), Fill: paintHex("#181614"), Stroke: paintHex("#B96A2E"), StrokeWidth: dolly.StaticNum(1.8)},
				{Kind: "txt", ID: "t-if1", X: dolly.StaticNum(40), Y: dolly.StaticNum(145), FontSize: dolly.StaticNum(13), Fill: paintHex("#E7E2D8"), Text: "IF grounded"},
				{Kind: "rect", ID: "if-speed", X: dolly.StaticNum(220), Y: dolly.StaticNum(122), Width: new(float64(170)), Height: new(float64(64)), Radius: dolly.StaticNum(10), Fill: paintHex("#181614"), Stroke: paintHex("#B96A2E"), StrokeWidth: dolly.StaticNum(1.8)},
				{Kind: "txt", ID: "t-if2", X: dolly.StaticNum(234), Y: dolly.StaticNum(145), FontSize: dolly.StaticNum(13), Fill: paintHex("#E7E2D8"), Text: "IF speed > 0.1"},
				{Kind: "rect", ID: "if-walk", X: dolly.StaticNum(414), Y: dolly.StaticNum(122), Width: new(float64(190)), Height: new(float64(64)), Radius: dolly.StaticNum(10), Fill: paintHex("#181614"), Stroke: paintHex("#B96A2E"), StrokeWidth: dolly.StaticNum(1.8)},
				{Kind: "txt", ID: "t-if3", X: dolly.StaticNum(428), Y: dolly.StaticNum(145), FontSize: dolly.StaticNum(13), Fill: paintHex("#E7E2D8"), Text: "IF was_walking"},
				{Kind: "line", ID: "edge-1", X1: dolly.StaticNum(110), Y1: dolly.StaticNum(90), X2: dolly.StaticNum(110), Y2: dolly.StaticNum(122), Stroke: paintHex("#8A6238"), StrokeWidth: dolly.StaticNum(2)},
				{Kind: "line", ID: "edge-2", X1: dolly.StaticNum(305), Y1: dolly.StaticNum(186), X2: dolly.StaticNum(305), Y2: dolly.StaticNum(228), Stroke: paintHex("#8A6238"), StrokeWidth: dolly.StaticNum(2)},
				{Kind: "rect", ID: "anim-walk", X: dolly.StaticNum(110), Y: dolly.StaticNum(228), Width: new(float64(210)), Height: new(float64(64)), Radius: dolly.StaticNum(10), Fill: paintHex("#1A1917"), Stroke: paintHex("#D97736"), StrokeWidth: dolly.StaticNum(2)},
				{Kind: "txt", ID: "t-anim", X: dolly.StaticNum(126), Y: dolly.StaticNum(251), FontSize: dolly.StaticNum(13), Fill: paintHex("#F5C07A"), Text: "ANIMATION " + title},
				{Kind: "rect", ID: "set-param", X: dolly.StaticNum(346), Y: dolly.StaticNum(228), Width: new(float64(190)), Height: new(float64(64)), Radius: dolly.StaticNum(10), Fill: paintHex("#1A1917"), Stroke: paintHex("#A05B2C"), StrokeWidth: dolly.StaticNum(1.8)},
				{Kind: "txt", ID: "t-set", X: dolly.StaticNum(362), Y: dolly.StaticNum(251), FontSize: dolly.StaticNum(13), Fill: paintHex("#E7E2D8"), Text: "SET PARAM idle"},
			},
		},
	}
}

func buildPosterSpecPurpleStage(metric, subtitle, badge string) *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#0D0B18",
		Root: dolly.DollyNode{
			Kind: "node", ID: "purple-root",
			Children: []dolly.DollyNode{
				{Kind: "circle", ID: "glow-outer", CX: dolly.StaticNum(320), CY: dolly.StaticNum(320), Radius: dolly.StaticNum(230), Fill: paintHex("#4D3599"), Opacity: dolly.StaticNum(0.45)},
				{Kind: "circle", ID: "glow-inner", CX: dolly.StaticNum(320), CY: dolly.StaticNum(290), Radius: dolly.StaticNum(145), Fill: paintHex("#7B5CE8"), Opacity: dolly.StaticNum(0.55)},
				{Kind: "txt", ID: "sub", X: dolly.StaticNum(220), Y: dolly.StaticNum(112), FontSize: dolly.StaticNum(16), Fill: paintHex("#B9B2D9"), Text: subtitle},
				{Kind: "txt", ID: "metric", X: dolly.StaticNum(138), Y: dolly.StaticNum(154), FontSize: dolly.StaticNum(58), Fill: paintHex("#F8F7FC"), Text: metric},
				{Kind: "rect", ID: "pill", X: dolly.StaticNum(238), Y: dolly.StaticNum(236), Width: new(float64(164)), Height: new(float64(32)), Radius: dolly.StaticNum(16), Fill: paintHex("#3E2B7A"), Stroke: paintHex("#9A7FFF"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "txt", ID: "pill-txt", X: dolly.StaticNum(264), Y: dolly.StaticNum(244), FontSize: dolly.StaticNum(13), Fill: paintHex("#EAE4FF"), Text: badge},
			},
		},
	}
}

func buildPosterSpecLLMGrid() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#121024",
		Root: dolly.DollyNode{
			Kind: "node", ID: "llm-root",
			Children: []dolly.DollyNode{
				{Kind: "line", ID: "h1", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(245), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(245), Stroke: paintHex("#3D376B"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "line", ID: "h2", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(285), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(285), Stroke: paintHex("#3D376B"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "line", ID: "h3", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(325), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(325), Stroke: paintHex("#3D376B"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "line", ID: "v1", X1: dolly.StaticNum(120), Y1: dolly.StaticNum(220), X2: dolly.StaticNum(40), Y2: dolly.StaticNum(360), Stroke: paintHex("#494280"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "line", ID: "v2", X1: dolly.StaticNum(320), Y1: dolly.StaticNum(220), X2: dolly.StaticNum(320), Y2: dolly.StaticNum(360), Stroke: paintHex("#494280"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "line", ID: "v3", X1: dolly.StaticNum(520), Y1: dolly.StaticNum(220), X2: dolly.StaticNum(600), Y2: dolly.StaticNum(360), Stroke: paintHex("#494280"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "rect", ID: "glass-card", X: dolly.StaticNum(175), Y: dolly.StaticNum(92), Width: new(float64(290)), Height: new(float64(144)), Radius: dolly.StaticNum(14), Fill: paintHex("#211D3B"), Stroke: paintHex("#7269B8"), StrokeWidth: dolly.StaticNum(1.8)},
				{Kind: "txt", ID: "label", X: dolly.StaticNum(202), Y: dolly.StaticNum(126), FontSize: dolly.StaticNum(14), Fill: paintHex("#9E96D1"), Text: "输入"},
				{Kind: "txt", ID: "prompt", X: dolly.StaticNum(202), Y: dolly.StaticNum(164), FontSize: dolly.StaticNum(20), Fill: paintHex("#F5F4FC"), Text: "天空为什么是蓝色的？|"},
			},
		},
	}
}

func buildPosterSpecPaperStory(bg, primary, secondary, line1, badge string) *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: bg,
		Root: dolly.DollyNode{
			Kind: "node", ID: "story-root",
			Children: []dolly.DollyNode{
				{Kind: "line", ID: "rule-1", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(110), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(110), Stroke: paintHex("#E0D9C8"), StrokeWidth: dolly.StaticNum(1)},
				{Kind: "line", ID: "rule-2", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(175), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(175), Stroke: paintHex("#E0D9C8"), StrokeWidth: dolly.StaticNum(1)},
				{Kind: "line", ID: "rule-3", X1: dolly.StaticNum(0), Y1: dolly.StaticNum(240), X2: dolly.StaticNum(640), Y2: dolly.StaticNum(240), Stroke: paintHex("#E0D9C8"), StrokeWidth: dolly.StaticNum(1)},
				{Kind: "circle", ID: "hero-shape", CX: dolly.StaticNum(315), CY: dolly.StaticNum(190), Radius: dolly.StaticNum(62), Fill: paintHex(primary)},
				{Kind: "rect", ID: "accent-bar", X: dolly.StaticNum(520), Y: dolly.StaticNum(180), Width: new(float64(120)), Height: new(float64(180)), Radius: dolly.StaticNum(10), Fill: paintHex(secondary), Opacity: dolly.StaticNum(0.7)},
				{Kind: "txt", ID: "caption", X: dolly.StaticNum(36), Y: dolly.StaticNum(40), FontSize: dolly.StaticNum(18), Fill: paintHex("#3B352E"), Text: line1},
				{Kind: "txt", ID: "badge", X: dolly.StaticNum(470), Y: dolly.StaticNum(36), FontSize: dolly.StaticNum(16), Fill: paintHex("#5E5852"), Text: badge},
			},
		},
	}
}

func buildPosterSpecCherryRepo() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#F3EFE4",
		Root: dolly.DollyNode{
			Kind: "node", ID: "cherry-root",
			Children: []dolly.DollyNode{
				{Kind: "line", ID: "stem", X1: dolly.StaticNum(320), Y1: dolly.StaticNum(120), X2: dolly.StaticNum(320), Y2: dolly.StaticNum(345), Stroke: paintHex("#74A046"), StrokeWidth: dolly.StaticNum(5)},
				{Kind: "circle", ID: "c1", CX: dolly.StaticNum(320), CY: dolly.StaticNum(110), Radius: dolly.StaticNum(14), Fill: paintHex("#D9534F")},
				{Kind: "circle", ID: "c2", CX: dolly.StaticNum(140), CY: dolly.StaticNum(250), Radius: dolly.StaticNum(12), Fill: paintHex("#E8A338")},
				{Kind: "circle", ID: "c3", CX: dolly.StaticNum(220), CY: dolly.StaticNum(290), Radius: dolly.StaticNum(11), Fill: paintHex("#74A046")},
				{Kind: "circle", ID: "c4", CX: dolly.StaticNum(430), CY: dolly.StaticNum(265), Radius: dolly.StaticNum(13), Fill: paintHex("#D9534F")},
				{Kind: "txt", ID: "header", X: dolly.StaticNum(380), Y: dolly.StaticNum(34), FontSize: dolly.StaticNum(16), Fill: paintHex("#5E5852"), Text: "知识库 · 它会先读你的文件"},
			},
		},
	}
}

func buildPosterSpecMCPSwitch() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#EFEAD9",
		Root: dolly.DollyNode{
			Kind: "node", ID: "mcp-root",
			Children: []dolly.DollyNode{
				{Kind: "rect", ID: "wall", X: dolly.StaticNum(220), Y: dolly.StaticNum(148), Width: new(float64(150)), Height: new(float64(110)), Radius: dolly.StaticNum(10), Fill: paintHex("#262938"), Stroke: paintHex("#525B7A"), StrokeWidth: dolly.StaticNum(2)},
				{Kind: "txt", ID: "wall-lbl", X: dolly.StaticNum(250), Y: dolly.StaticNum(194), FontSize: dolly.StaticNum(14), Fill: paintHex("#DCE1F5"), Text: "MCP Wall"},
				{Kind: "rect", ID: "lever", X: dolly.StaticNum(130), Y: dolly.StaticNum(210), Width: new(float64(96)), Height: new(float64(28)), Radius: dolly.StaticNum(14), Fill: paintHex("#D67A3A")},
				{Kind: "circle", ID: "knob", CX: dolly.StaticNum(198), CY: dolly.StaticNum(224), Radius: dolly.StaticNum(20), Fill: paintHex("#5BBFB2")},
				{Kind: "txt", ID: "title", X: dolly.StaticNum(34), Y: dolly.StaticNum(34), FontSize: dolly.StaticNum(17), Fill: paintHex("#3B352E"), Text: "MCP 服务器，你加一次，勾"},
				{Kind: "txt", ID: "ver", X: dolly.StaticNum(470), Y: dolly.StaticNum(34), FontSize: dolly.StaticNum(17), Fill: paintHex("#5E5852"), Text: "v3.5.0 · MCP"},
			},
		},
	}
}

func buildPosterSpecPromoDeck() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#F5F2EB",
		Root: dolly.DollyNode{
			Kind: "node", ID: "promo-root",
			Children: []dolly.DollyNode{
				{Kind: "rect", ID: "sheet", X: dolly.StaticNum(42), Y: dolly.StaticNum(46), Width: new(float64(556)), Height: new(float64(264)), Radius: dolly.StaticNum(12), Fill: paintHex("#FFFFFF"), Stroke: paintHex("#E0DDD6"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "txt", ID: "heading", X: dolly.StaticNum(72), Y: dolly.StaticNum(82), FontSize: dolly.StaticNum(22), Fill: paintHex("#1C1917"), Text: "AI coding products"},
				{Kind: "rect", ID: "bar1", X: dolly.StaticNum(72), Y: dolly.StaticNum(156), Width: new(float64(220)), Height: new(float64(16)), Radius: dolly.StaticNum(4), Fill: paintHex("#D8B86A")},
				{Kind: "rect", ID: "bar2", X: dolly.StaticNum(72), Y: dolly.StaticNum(192), Width: new(float64(170)), Height: new(float64(16)), Radius: dolly.StaticNum(4), Fill: paintHex("#9AB58E")},
				{Kind: "rect", ID: "caption-pill", X: dolly.StaticNum(214), Y: dolly.StaticNum(302), Width: new(float64(212)), Height: new(float64(30)), Radius: dolly.StaticNum(8), Fill: paintHex("#22201D")},
				{Kind: "txt", ID: "caption-txt", X: dolly.StaticNum(242), Y: dolly.StaticNum(309), FontSize: dolly.StaticNum(13), Fill: paintHex("#F5F2EB"), Text: "Every claim is cited"},
			},
		},
	}
}

func buildPosterSpecTaffyShowcase() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#14151A",
		Root: dolly.DollyNode{
			Kind: "node", ID: "taffy-root",
			Children: []dolly.DollyNode{
				{Kind: "txt", ID: "heading", X: dolly.StaticNum(196), Y: dolly.StaticNum(60), FontSize: dolly.StaticNum(24), Fill: paintHex("#F2F3F7"), Text: "Laid out in Swift, by Taffy"},
				{Kind: "rect", ID: "c1", X: dolly.StaticNum(58), Y: dolly.StaticNum(124), Width: new(float64(164)), Height: new(float64(122)), Radius: dolly.StaticNum(12), Fill: paintHex("#1F222B"), Stroke: paintHex("#363B4B"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "txt", ID: "t-c1", X: dolly.StaticNum(78), Y: dolly.StaticNum(172), FontSize: dolly.StaticNum(16), Fill: paintHex("#E7E9F0"), Text: "Nodes"},
				{Kind: "rect", ID: "c2", X: dolly.StaticNum(238), Y: dolly.StaticNum(124), Width: new(float64(164)), Height: new(float64(122)), Radius: dolly.StaticNum(12), Fill: paintHex("#1F222B"), Stroke: paintHex("#363B4B"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "txt", ID: "t-c2", X: dolly.StaticNum(258), Y: dolly.StaticNum(172), FontSize: dolly.StaticNum(16), Fill: paintHex("#E7E9F0"), Text: "Layout"},
				{Kind: "rect", ID: "c3", X: dolly.StaticNum(418), Y: dolly.StaticNum(124), Width: new(float64(164)), Height: new(float64(122)), Radius: dolly.StaticNum(12), Fill: paintHex("#1F222B"), Stroke: paintHex("#363B4B"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "txt", ID: "t-c3", X: dolly.StaticNum(438), Y: dolly.StaticNum(172), FontSize: dolly.StaticNum(16), Fill: paintHex("#E7E9F0"), Text: "Timelines"},
				{Kind: "rect", ID: "prog", X: dolly.StaticNum(116), Y: dolly.StaticNum(286), Width: new(float64(340)), Height: new(float64(8)), Radius: dolly.StaticNum(4), Fill: paintHex("#E07E3E")},
			},
		},
	}
}

func buildPosterSpecVideoWall() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#151126",
		Root: dolly.DollyNode{
			Kind: "node", ID: "wall-root",
			Children: []dolly.DollyNode{
				{Kind: "rect", ID: "tile-1", X: dolly.StaticNum(40), Y: dolly.StaticNum(40), Width: new(float64(148)), Height: new(float64(96)), Radius: dolly.StaticNum(10), Fill: paintHex("#2B2347"), Stroke: paintHex("#5B4E8A"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "rect", ID: "tile-2", X: dolly.StaticNum(228), Y: dolly.StaticNum(34), Width: new(float64(184)), Height: new(float64(126)), Radius: dolly.StaticNum(10), Fill: paintHex("#ECEAE4"), Stroke: paintHex("#9A8CD1"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "rect", ID: "tile-3", X: dolly.StaticNum(454), Y: dolly.StaticNum(44), Width: new(float64(146)), Height: new(float64(96)), Radius: dolly.StaticNum(10), Fill: paintHex("#252042"), Stroke: paintHex("#5B4E8A"), StrokeWidth: dolly.StaticNum(1.2)},
				{Kind: "txt", ID: "sub", X: dolly.StaticNum(220), Y: dolly.StaticNum(184), FontSize: dolly.StaticNum(16), Fill: paintHex("#D7D0F0"), Text: "Every card is a video"},
				{Kind: "txt", ID: "title", X: dolly.StaticNum(66), Y: dolly.StaticNum(214), FontSize: dolly.StaticNum(44), Fill: paintHex("#B9A4FF"), Text: "HARDWARE DECODED"},
			},
		},
	}
}

func buildPosterSpecWordVectors() *dolly.DollySceneSpec {
	return &dolly.DollySceneSpec{
		Width: new(float64(640)), Height: new(float64(360)), Duration: new(float64(10)), Background: "#08080A",
		Root: dolly.DollyNode{
			Kind: "node", ID: "vec-root",
			Children: []dolly.DollyNode{
				{Kind: "line", ID: "v-1", X1: dolly.StaticNum(248), Y1: dolly.StaticNum(162), X2: dolly.StaticNum(302), Y2: dolly.StaticNum(84), Stroke: paintHex("#8254D1"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "line", ID: "v-2", X1: dolly.StaticNum(248), Y1: dolly.StaticNum(162), X2: dolly.StaticNum(368), Y2: dolly.StaticNum(224), Stroke: paintHex("#D97A36"), StrokeWidth: dolly.StaticNum(1.5)},
				{Kind: "circle", ID: "n-queen", CX: dolly.StaticNum(302), CY: dolly.StaticNum(84), Radius: dolly.StaticNum(16), Fill: paintHex("#D94A8C")},
				{Kind: "circle", ID: "n-king", CX: dolly.StaticNum(248), CY: dolly.StaticNum(162), Radius: dolly.StaticNum(18), Fill: paintHex("#E06D3E")},
				{Kind: "circle", ID: "n-man", CX: dolly.StaticNum(212), CY: dolly.StaticNum(216), Radius: dolly.StaticNum(15), Fill: paintHex("#E8A338")},
				{Kind: "circle", ID: "n-woman", CX: dolly.StaticNum(368), CY: dolly.StaticNum(224), Radius: dolly.StaticNum(17), Fill: paintHex("#C95C9E")},
				{Kind: "circle", ID: "n-peer", CX: dolly.StaticNum(418), CY: dolly.StaticNum(202), Radius: dolly.StaticNum(14), Fill: paintHex("#D98C36")},
				{Kind: "txt", ID: "lbl", X: dolly.StaticNum(24), Y: dolly.StaticNum(316), FontSize: dolly.StaticNum(18), Fill: paintHex("#C9C6BE"), Text: "词向量"},
			},
		},
	}
}
