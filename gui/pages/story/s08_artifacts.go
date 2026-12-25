package story

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	"vibevalley.dev/vibevalley/gui/components/chat"
	"vibevalley.dev/vibevalley/gui/components/ide"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/components/sharecard"
	"vibevalley.dev/vibevalley/gui/design"
)

func stories08Artifacts() []Spec {
	return []Spec{
		{
			ID: "markdown", Title: "VvMarkdown", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/rich.VvMarkdown",
			Status: StatusReady, Summary: "Rich Papertrails Markdown renderer with headings, lists, and code blocks.",
			Keywords: []string{"文档", "富文本", "markdown", "rich"},
			Snippet:  "rich.VvMarkdown(p, rich.VvMarkdownProps{Source: src, Width: 560})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				rich.VvMarkdown(p, rich.VvMarkdownProps{
					Source: fixtureMarkdown(d),
					Width:  540,
				})
			},
		},
		{
			ID: "code-block", Title: "Code Block", Group: GroupArtifacts, Ring: 1,
			GoPath: "gui/design.CodeBlock",
			Status: StatusReady, Summary: "Syntax-highlighted Go/TS code block with line numbers and copy button.",
			Keywords: []string{"代码块", "高亮", "code", "syntax", "shiki"},
			Snippet:  "design.CodeBlock(p, design.CodeBlockOptions{Language: \"go\", Code: src, ShowLineNumbers: true})",
			Knobs: func(k *Knobs) {
				k.Bool("lineNums", "Line Numbers", true)
				k.Bool("wrap", "Wrap Lines", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				lnSig := k.Bool("lineNums", "Line Numbers", true)
				wrapSig := k.Bool("wrap", "Wrap Lines", false)
				myui.Dynamic(func() {
					design.CodeBlock(p, design.CodeBlockOptions{
						Language:        "go",
						Code:            fixtureCode(d),
						ShowLineNumbers: lnSig.Get(),
						Wrap:            wrapSig.Get(),
						Highlight:       design.ShikiHighlight,
					})
				})
			},
		},
		{
			ID: "diff-view", Title: "Diff View", Group: GroupArtifacts, Ring: 1,
			GoPath: "gui/design.DiffView",
			Status: StatusReady, Summary: "Unified and split code diff viewer with hunk collapsing.",
			Keywords: []string{"差异", "对比", "diff", "git", "patch"},
			Snippet:  "design.DiffView(p, design.DiffViewOptions{Title: \"shell.go\", Lines: lines})",
			Knobs: func(k *Knobs) {
				k.Enum("mode", "Diff Mode", "unified", "unified", "split")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				modeSig := k.Enum("mode", "Diff Mode", "unified", "unified", "split")
				oldText, newText := fixtureDiffPair(d)
				lines := design.ComputeLineDiff(oldText, newText)
				myui.Dynamic(func() {
					mode := design.DiffUnified
					if modeSig.Get() == "split" {
						mode = design.DiffSplit
					}
					design.DiffView(p, design.DiffViewOptions{
						Title: "gui/desktop/shell.go",
						Mode:  mode,
						Lines: lines,
					})
				})
			},
		},
		{
			ID: "block-editor", Title: "Block Editor", Group: GroupArtifacts, Ring: 1,
			GoPath: "github.com/egoist/mygo/ui/editor.View",
			Status: StatusReady, Summary: "Native mygo/ui/editor retained document editor primitive.",
			Keywords: []string{"块编辑器", "笔记", "editor", "blocks", "notes"},
			Snippet:  "editor.View(&editor.State{Buffer: editor.NewBuffer(text), SoftWrap: true})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				buf := editor.NewBuffer(FixtureTitle(d) + "\n\n" + fixtureSubtitle(d) + "\n- Zero-rebuild Run-Once MyGo 1.0 primitives")
				st := &editor.State{
					Buffer:          buf,
					Font:            editor.Font{Family: design.DefaultTypography.Sans, Size: 13},
					LineHeight:      1.5,
					SoftWrap:        true,
					LineNumbers:     editor.LineNumbersOff,
					NoIndentGuides:  true,
					NoFolding:       true,
					NoScrollPastEnd: true,
					Label:           "story-block-editor",
					Theme: &editor.Theme{
						Background: p.Page,
						Text:       p.Ink,
						LineNumber: p.Faint,
						Selection:  p.Selected,
					},
				}
				myui.Box().Style(
					style.Width(520),
					style.Height(180),
					style.Background(p.Page),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
					style.Radius(design.DefaultRadii.MD),
					style.Overflow(style.Clip),
				).Children(func() {
					editor.View(st).Style(style.Width(style.Percent(100)), style.Height(style.Percent(100)), style.Padding(8))
				})
			},
		},
		{
			ID: "issue-chip", Title: "Issue Chip", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/rich.RenderIssueChip",
			Status: StatusReady, Summary: "Inline clickable #issue reference pill resolved from IssueDirectory.",
			Keywords: []string{"工单引用", "issue", "chip", "reference"},
			Snippet:  "rich.RenderIssueChip(p, 42, false, dir, onClick)",
			Knobs: func(k *Knobs) {
				k.Bool("compact", "Compact Chip", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				cmpSig := k.Bool("compact", "Compact Chip", false)
				issues := fixtureSampleIssues(d)
				entries := make([]rich.IssueEntry, len(issues))
				for i, iss := range issues {
					entries[i] = rich.IssueEntry{Number: iss.Number, Title: iss.Title, Status: string(iss.Status)}
				}
				rich.SetIssueDirectory(entries)
				myui.Dynamic(func() {
					cmp := cmpSig.Get()
					myui.Row().Style(style.Wrap(true), style.Gap(8)).Children(func() {
						for _, iss := range issues {
							rich.RenderIssueChip(p, uint32(iss.Number), cmp, nil, nil)
						}
					})
				})
			},
		},
		{
			ID: "file-link", Title: "File Link", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/rich.RenderFileLink",
			Status: StatusReady, Summary: "Inline local source file link with line-range pill and icon.",
			Keywords: []string{"文件链接", "源码", "file", "link", "path"},
			Snippet:  "rich.RenderFileLink(p, parsed, \"view.go:1\", onClick)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				raw := "file:///Users/lucasay/orca/projects/vibevalley/gui/pages/story/view.go"
				parsed, _ := rich.ParseMarkdownLocalFileURL(raw)
				lbl := "gui/pages/story/view.go"
				if d == DataWorstCase {
					lbl = "gui/pages/story/extremely_long_unbreakable_filename_for_stress_test.go:1-999"
				}
				rich.RenderFileLink(p, parsed, lbl, func(string) {})
			},
		},
		{
			ID: "share-card", Title: "Share Card", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/sharecard.RenderShareCardView",
			Status: StatusReady, Summary: "Exportable paper editorial share card preview.",
			Keywords: []string{"分享卡", "海报", "share", "card", "export"},
			Snippet:  "sharecard.RenderShareCardView(cfg, nil, 0, 0)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				sharecard.RenderShareCardView(sharecard.ShareCardConfig{
					Text:        fixtureSubtitle(d),
					SourceLabel: FixtureTitle(d),
					AuthorLabel: fixtureName(d),
					ModelLabel:  "VibeValley Story",
					Timestamp:   "2026.12.09 17:30",
					Style:       sharecard.ShareCardStylePaper,
				}, nil, 0, 0)
			},
		},
		{
			ID: "git-changes", Title: "Git Changes Pane", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/ide.ChangesPane",
			Status: StatusReady, Summary: "Staged/unstaged Git change list paired with commit bar and DiffView.",
			Keywords: []string{"变更", "提交", "git", "changes", "diff"},
			Snippet:  "ide.ChangesPane(p, ide.ChangesPaneProps{Changes: items, CommitMsg: msgSig, ListWidth: wSig})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				msgSig := myui.NewSignal("feat(story): add component catalog")
				wSig := myui.NewSignal[float32](220)
				oldText, newText := fixtureDiffPair(d)
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(240)).Children(func() {
					ide.ChangesPane(p, ide.ChangesPaneProps{
						Zh:               true,
						CommitMsg:        msgSig,
						ListWidth:        wSig,
						Changes:          fixtureGitChanges(d),
						CommitsCount:     4,
						DiffMode:         design.DiffUnified,
						SelectedDiffPath: "gui/desktop/shell.go",
						DiffOldText:      oldText,
						DiffNewText:      newText,
					})
				})
			},
		},
		{
			ID: "files-pane", Title: "Workspace Files Pane", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/ide.FilesPane",
			Status: StatusReady, Summary: "Repository file tree + open file tabs workspace pane.",
			Keywords: []string{"文件树", "工作区", "files", "workspace", "explorer"},
			Snippet:  "ide.FilesPane(p, ide.FilesPaneProps{RepoName: \"vibevalley\", Tree: nodes})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				wSig := myui.NewSignal[float32](200)
				visSig := myui.NewSignal(true)
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(200)).Children(func() {
					ide.FilesPane(p, ide.FilesPaneProps{
						RepoName:       "vibevalley",
						Tree:           fixtureFileTree(d),
						ExpandedDirs:   map[string]bool{"gui": true, "gui/pages": true},
						OpenFiles:      []ide.OpenFileTab{{Path: "gui/pages/story/view.go", Title: "view.go"}},
						ActiveOpenFile: "gui/pages/story/view.go",
						TreeWidth:      wSig,
						TreeVisible:    visSig,
						RenderOpenFile: func(tab ide.OpenFileTab) {
							myui.Box().Style(style.Padding(12)).Children(func() {
								myui.Text("Preview: "+tab.Path).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Ink))
							})
						},
					})
				})
			},
		},
		{
			ID: "canvas-host", Title: "GPU Canvas Host", Group: GroupArtifacts, Ring: 1,
			GoPath: "gui/design.CanvasHost",
			Status: StatusReady, Summary: "Direct mygo/ui GPU Painter surface for whiteboards, charts, and 2D/3D scenes.",
			Keywords: []string{"画布", "白板", "canvas", "painter", "gpu"},
			Snippet:  "design.CanvasHost(p, design.CanvasHostOptions{Label: \"demo\", Draw: drawFn})",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				cam := design.DefaultCameraState()
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(140)).Children(func() {
					design.CanvasHost(p, design.CanvasHostOptions{
						Label:      "story-demo-canvas",
						Kind:       design.HostWhiteboard,
						Camera:     &cam,
						Background: p.Card,
						Draw: func(pt *myui.Painter, vp myui.Rect, _ design.CameraState) {
							pt.Fill(myui.Rect{X: vp.X + 16, Y: vp.Y + 16, W: 96, H: 52}, p.Selected, 6)
							pt.Fill(myui.Rect{X: vp.X + 136, Y: vp.Y + 32, W: 112, H: 60}, p.Side, 6)
							pt.Fill(myui.Rect{X: vp.X + 24, Y: vp.Y + 24, W: 24, H: 24}, p.Accent, 4)
						},
					})
				})
			},
		},
		intelligentUI5KStory(),
	}
}

func intelligentUI5KStory() StorySpec {
	speeds := []string{"0.5x", "1x", "2x"}
	declare := func(k *Knobs) {
		k.Enum("speed", "Token Speed", "1x", speeds...)
		k.Bool("autoPlay", "Auto Stream Tokens", true)
	}
	renderStageSnapshot := func(p design.Palette, doc string, cut int, streaming bool) {
		prefix := doc
		if cut >= 0 && cut < len(doc) {
			prefix = doc[:cut]
		}
		rich.VvStreamingMarkdown(
			p,
			myui.NewSignal(prefix),
			rich.VvMarkdownProps{
				Width:              580,
				Streaming:          streaming,
				AllowInteractiveUI: true,
				StreamEngine:       rich.NewStreamDocEngine(false, true),
			},
		)
	}
	return StorySpec{
		ID: "intelligent-ui-5k", Title: "Intelligent UI · 5K Run Chart (moejs)", Group: GroupArtifacts, Ring: 2,
		GoPath: "gui/components/rich.VvStreamingMarkdown",
		Status: StatusReady, Summary: "OpenAI-style Card-first progressive token-streaming moejs TSX Intelligent UI: outer Card shell appears immediately, followed by header, KPI metrics, live clickable GPU chart, slider, and data table.",
		Keywords: []string{"智能界面", "渐进式", "吐token", "先出卡片", "五公里", "跑步图表", "intelligent-ui", "moejs", "progressive", "streaming", "5k", "genui"},
		Snippet:  "rich.VvStreamingMarkdownFunc(p, streamSrc, isStreaming, rich.VvMarkdownProps{Width: 580, AllowInteractiveUI: true})",
		Knobs:    declare,
		Render: func(p design.Palette, k *Knobs, d Dataset) {
			declare(k)
			renderIntelligentUI5KLiveSimulator(p, k, d)
		},
		Variants: []Variant{
			{Name: "1 · 先出卡片骨架 (Card Shell First)", Render: func(p design.Palette, _ *Knobs, d Dataset) {
				doc := fixtureFiveKIntelligentUIMarkdown(d)
				m := fiveKStreamMilestones(doc)
				renderStageSnapshot(p, doc, m.cardFirstByte, true)
			}},
			{Name: "2 · 头部与指标先亮起 (Header & KPIs)", Render: func(p design.Palette, _ *Knobs, d Dataset) {
				doc := fixtureFiveKIntelligentUIMarkdown(d)
				m := fiveKStreamMilestones(doc)
				renderStageSnapshot(p, doc, m.metricsReadyByte, true)
			}},
			{Name: "3 · 图表就绪且流式可点 (Chart Live Mid-Stream)", Render: func(p design.Palette, _ *Knobs, d Dataset) {
				doc := fixtureFiveKIntelligentUIMarkdown(d)
				m := fiveKStreamMilestones(doc)
				renderStageSnapshot(p, doc, m.chartReadyByte, true)
			}},
			{Name: "4 · 流式收口完成 (Settled Applet)", Render: func(p design.Palette, _ *Knobs, d Dataset) {
				doc := fixtureFiveKIntelligentUIMarkdown(d)
				renderStageSnapshot(p, doc, len(doc), false)
			}},
		},
	}
}

type fiveKMilestones struct {
	cardFirstByte    int
	metricsReadyByte int
	chartReadyByte   int
}

func fiveKStreamMilestones(doc string) fiveKMilestones {
	cardIdx := strings.Index(doc, "const RUNS")
	if cardIdx <= 0 {
		cardIdx = min(len(doc), 260)
	}
	metricsIdx := strings.Index(doc, "<Chart")
	if metricsIdx <= 0 {
		metricsIdx = min(len(doc), len(doc)/2)
	}
	chartIdx := strings.Index(doc, "<Slider")
	if chartIdx <= 0 {
		chartIdx = min(len(doc), len(doc)*4/5)
	}
	return fiveKMilestones{
		cardFirstByte:    cardIdx,
		metricsReadyByte: metricsIdx,
		chartReadyByte:   chartIdx,
	}
}

func tokenizeMockStream(doc string) []int {
	var offsets []int
	i, n := 0, len(doc)
	for i < n {
		stepRunes := 0
		for i < n && stepRunes < 6 {
			r, w := utf8.DecodeRuneInString(doc[i:])
			i += w
			stepRunes++
			if r == '\n' || r == '>' || r == ';' || r == '，' || r == '。' {
				break
			}
		}
		offsets = append(offsets, i)
	}
	if len(offsets) == 0 || offsets[len(offsets)-1] != n {
		offsets = append(offsets, n)
	}
	return offsets
}

func tokenIndexAtOrAfter(offsets []int, targetByte int) int {
	for i, off := range offsets {
		if off >= targetByte {
			return i + 1
		}
	}
	return len(offsets)
}

func describeFiveKStreamPhase(bytePos int, m fiveKMilestones, fullLen int) string {
	switch {
	case bytePos >= fullLen:
		return "流式完成"
	case bytePos >= m.chartReadyByte:
		return "图表已可交互 · 加载控件与表格"
	case bytePos >= m.metricsReadyByte:
		return "头部与 KPI 指标已就绪 · 生成图表"
	case bytePos >= m.cardFirstByte-40:
		return "先出卡片骨架"
	default:
		return "流式输出结论摘要"
	}
}

func renderIntelligentUI5KLiveSimulator(p design.Palette, k *Knobs, d Dataset) {
	speedSig := k.Enum("speed", "Token Speed", "1x", "0.5x", "1x", "2x")
	autoSig := k.Bool("autoPlay", "Auto Stream Tokens", true)
	fullDoc := fixtureFiveKIntelligentUIMarkdown(d)
	offsets := tokenizeMockStream(fullDoc)
	totalTokens := len(offsets)
	milestones := fiveKStreamMilestones(fullDoc)

	initTokens := totalTokens
	if autoSig.Peek() {
		initTokens = 1
	}
	tokenSig := myui.NewSignal(initTokens)
	playingSig := myui.NewSignal(autoSig.Peek())

	myui.Watch(autoSig.Get, func(on, _ bool) {
		if on {
			if tokenSig.Peek() >= totalTokens {
				tokenSig.Set(1)
			}
			playingSig.Set(true)
		} else {
			playingSig.Set(false)
		}
	})

	myui.Effect(func() {
		playing := playingSig.Get()
		speed := speedSig.Get()
		if !playing {
			return
		}
		c := myui.Current()
		if c == nil {
			return
		}
		interval := 38 * time.Millisecond
		batch := 10
		switch speed {
		case "0.5x":
			interval, batch = 48*time.Millisecond, 5
		case "2x":
			interval, batch = 24*time.Millisecond, 20
		}
		var cancel func()
		var tick func()
		tick = func() {
			cur := tokenSig.Peek()
			if cur >= totalTokens {
				playingSig.Set(false)
				return
			}
			next := min(totalTokens, cur+batch)
			tokenSig.Set(next)
			if next >= totalTokens {
				playingSig.Set(false)
				return
			}
			cancel = c.After(interval, tick)
		}
		cancel = c.After(interval, tick)
		myui.OnCleanup(func() {
			if cancel != nil {
				cancel()
			}
		})
	})

	streamSrc := myui.NewMemo(func() string {
		idx := tokenSig.Get()
		if idx <= 0 {
			return ""
		}
		if idx >= totalTokens {
			return fullDoc
		}
		return fullDoc[:offsets[idx-1]]
	})
	eng := rich.NewStreamDocEngine(false, true)

	jumpToByte := func(byteTarget int, keepPlaying bool) {
		playingSig.Set(keepPlaying)
		tokenSig.Set(tokenIndexAtOrAfter(offsets, byteTarget))
	}

	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(12)).Children(func() {
		renderFiveKStreamToolbar(p, tokenSig, playingSig, totalTokens, offsets, milestones, len(fullDoc), jumpToByte)
		chat.MessageBubble(p, chat.MessageBubbleProps{
			Seq:  1,
			Text: "把我最近八次 5 公里跑的成绩画成图表。",
		})
		rich.VvStreamingMarkdownFunc(
			p,
			streamSrc.Get,
			func() bool { return tokenSig.Get() < totalTokens },
			rich.VvMarkdownProps{
				Width:              580,
				AllowInteractiveUI: true,
				StreamEngine:       eng,
			},
		)
	})
}

func renderFiveKStreamToolbar(
	p design.Palette,
	tokenSig *myui.Signal[int],
	playingSig *myui.Signal[bool],
	totalTokens int,
	offsets []int,
	m fiveKMilestones,
	fullLen int,
	jumpToByte func(int, bool),
) {
	myui.Column().
		Label("story-5k-stream-toolbar").
		Style(
			style.Width(580),
			style.Gap(8),
			style.Padding(10, 12, 10, 12),
			style.Radius(design.DefaultRadii.MD),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(8)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.PillButton("重新吐 Token", p.Accent, p.Accent, style.RGB(255, 255, 255), func() {
						playingSig.Set(false)
						tokenSig.Set(1)
						playingSig.Set(true)
					}).Label("story-5k-replay")

					myui.Dynamic(func() {
						lbl := "继续"
						if playingSig.Get() {
							lbl = "暂停"
						}
						design.PillButton(lbl, p.Page, p.Line, p.Ink, func() {
							if !playingSig.Peek() && tokenSig.Peek() >= totalTokens {
								tokenSig.Set(1)
							}
							playingSig.Set(!playingSig.Peek())
						}).Label("story-5k-play-toggle")
					})
				})

				myui.Dynamic(func() {
					idx := tokenSig.Get()
					bytePos := 0
					if idx > 0 && idx <= len(offsets) {
						bytePos = offsets[idx-1]
					}
					phase := describeFiveKStreamPhase(bytePos, m, fullLen)
					design.Text(
						fmt.Sprintf("Tokens %d/%d · %s", idx, totalTokens, phase),
						design.RoleCaption,
						p,
						design.FontMono(),
						style.TextColor(p.Muted),
					)
				})
			})

			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6), style.Wrap(true)).Children(func() {
				design.PillButton("1 · 先出卡片", p.Page, p.Line, p.Muted, func() { jumpToByte(m.cardFirstByte, false) }).Label("story-5k-stage-card")
				design.PillButton("2 · 指标就绪", p.Page, p.Line, p.Muted, func() { jumpToByte(m.metricsReadyByte, false) }).Label("story-5k-stage-metrics")
				design.PillButton("3 · 图表可点", p.Page, p.Line, p.Muted, func() { jumpToByte(m.chartReadyByte, false) }).Label("story-5k-stage-chart")
				design.PillButton("4 · 完整收口", p.Page, p.Line, p.Muted, func() { jumpToByte(fullLen, false) }).Label("story-5k-stage-done")
			})

			myui.Box().Style(style.Width(style.Percent(100)), style.Height(4), style.Radius(999), style.Background(p.Hover), style.Overflow(style.Clip)).Children(func() {
				myui.Box().Style(
					style.Height(4),
					style.Radius(999),
					style.Background(p.Accent),
					style.Width(func() style.Length {
						if totalTokens <= 0 {
							return style.Percent(0)
						}
						pct := float32(tokenSig.Get()) * 100 / float32(totalTokens)
						return style.Percent(max(0, min(100, pct)))
					}),
				)
			})
		})
}
