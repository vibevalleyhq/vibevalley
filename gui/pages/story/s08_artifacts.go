package story

import (
	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/git"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/components/sharecard"
	"vibevalley.dev/vibevalley/gui/components/workspace"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/widgets"
)

func stories08Artifacts() []StorySpec {
	return []StorySpec{
		{
			ID: "markdown", Title: "VvMarkdown", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/rich.VvMarkdown", BoardUI: "https://www.boardui.com/components/markdown",
			Status: StatusReady, Summary: "Rich Papertrails Markdown renderer with headings, lists, and code blocks.",
			Keywords: []string{"文档", "富文本", "markdown", "rich"},
			Snippet:  "rich.VvMarkdown(p, rich.VvMarkdownProps{Source: src, Width: 560})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				rich.VvMarkdown(p, rich.VvMarkdownProps{
					Source: FixtureMarkdown(d),
					Width:  540,
				})
			},
		},
		{
			ID: "code-block", Title: "Code Block", Group: GroupArtifacts, Ring: 1,
			GoPath: "gui/widgets.CodeBlock", BoardUI: "https://www.boardui.com/components/code-block",
			Status: StatusReady, Summary: "Syntax-highlighted Go/TS code block with line numbers and copy button.",
			Keywords: []string{"代码块", "高亮", "code", "syntax", "shiki"},
			Snippet:  "widgets.CodeBlock(p, widgets.CodeBlockOptions{Language: \"go\", Code: src, ShowLineNumbers: true})",
			Knobs: func(k *Knobs) {
				k.Bool("lineNums", "Line Numbers", true)
				k.Bool("wrap", "Wrap Lines", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				lnSig := k.Bool("lineNums", "Line Numbers", true)
				wrapSig := k.Bool("wrap", "Wrap Lines", false)
				myui.Dynamic(func() {
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:        "go",
						Code:            FixtureCode(d),
						ShowLineNumbers: lnSig.Get(),
						Wrap:            wrapSig.Get(),
						Highlight:       widgets.ShikiHighlight,
					})
				})
			},
		},
		{
			ID: "diff-view", Title: "Diff View", Group: GroupArtifacts, Ring: 1,
			GoPath: "gui/widgets.DiffView", BoardUI: "https://www.boardui.com/components/diff-view",
			Status: StatusReady, Summary: "Unified and split code diff viewer with hunk collapsing.",
			Keywords: []string{"差异", "对比", "diff", "git", "patch"},
			Snippet:  "widgets.DiffView(p, widgets.DiffViewOptions{Title: \"shell.go\", Lines: lines})",
			Knobs: func(k *Knobs) {
				k.Enum("mode", "Diff Mode", "unified", "unified", "split")
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				modeSig := k.Enum("mode", "Diff Mode", "unified", "unified", "split")
				oldText, newText := FixtureDiffPair(d)
				lines := widgets.ComputeLineDiff(oldText, newText)
				myui.Dynamic(func() {
					mode := widgets.DiffUnified
					if modeSig.Get() == "split" {
						mode = widgets.DiffSplit
					}
					widgets.DiffView(p, widgets.DiffViewOptions{
						Title: "gui/shell/desktop/shell.go",
						Mode:  mode,
						Lines: lines,
					})
				})
			},
		},
		{
			ID: "block-editor", Title: "Block Editor", Group: GroupArtifacts, Ring: 1,
			GoPath: "gui/widgets.BlockEditor", BoardUI: "https://www.boardui.com/components/block-editor",
			Status: StatusReady, Summary: "Structured multi-block document editor primitive.",
			Keywords: []string{"块编辑器", "笔记", "editor", "blocks", "notes"},
			Snippet:  "widgets.BlockEditor(p, state, 560)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				st := widgets.NewBlockEditorState([]widgets.EditorBlock{
					{ID: "b1", Kind: widgets.BlockHeading1, Text: FixtureTitle(d)},
					{ID: "b2", Kind: widgets.BlockParagraph, Text: FixtureSubtitle(d)},
					{ID: "b3", Kind: widgets.BlockListItem, Text: "Zero-rebuild Run-Once MyGo 1.0 primitives"},
				}, nil)
				widgets.BlockEditor(p, st, 520)
			},
		},
		{
			ID: "issue-chip", Title: "Issue Chip", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/rich.RenderIssueChip", BoardUI: "https://www.boardui.com/components/chip",
			Status: StatusReady, Summary: "Inline clickable #issue reference pill resolved from IssueDirectory.",
			Keywords: []string{"工单引用", "issue", "chip", "reference"},
			Snippet:  "rich.RenderIssueChip(p, 42, false, dir, onClick)",
			Knobs: func(k *Knobs) {
				k.Bool("compact", "Compact Chip", false)
			},
			Render: func(p design.Palette, k *Knobs, d Dataset) {
				cmpSig := k.Bool("compact", "Compact Chip", false)
				issues := FixtureSampleIssues(d)
				rich.SetIssueDirectory(issues)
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
			GoPath: "gui/components/rich.RenderFileLink", BoardUI: "https://www.boardui.com/components/link-button",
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
			GoPath: "gui/components/sharecard.RenderShareCardView", BoardUI: "https://www.boardui.com/components/share-card",
			Status: StatusReady, Summary: "Exportable paper editorial share card preview.",
			Keywords: []string{"分享卡", "海报", "share", "card", "export"},
			Snippet:  "sharecard.RenderShareCardView(cfg, nil, 0, 0)",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				sharecard.RenderShareCardView(sharecard.ShareCardConfig{
					Text:        FixtureSubtitle(d),
					SourceLabel: FixtureTitle(d),
					AuthorLabel: FixtureName(d),
					ModelLabel:  "VibeValley Story",
					Timestamp:   "2026.12.09 17:30",
					Style:       sharecard.ShareCardStylePaper,
				}, nil, 0, 0)
			},
		},
		{
			ID: "git-changes", Title: "Git Changes Pane", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/git.ChangesPane", BoardUI: "https://www.boardui.com/components/git-changes",
			Status: StatusReady, Summary: "Staged/unstaged Git change list paired with commit bar and DiffView.",
			Keywords: []string{"变更", "提交", "git", "changes", "diff"},
			Snippet:  "git.ChangesPane(p, git.ChangesPaneProps{Changes: items, CommitMsg: msgSig, ListWidth: wSig})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				msgSig := myui.NewSignal("feat(story): add component catalog")
				wSig := myui.NewSignal[float32](220)
				oldText, newText := FixtureDiffPair(d)
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(240)).Children(func() {
					git.ChangesPane(p, git.ChangesPaneProps{
						Zh:               true,
						CommitMsg:        msgSig,
						ListWidth:        wSig,
						Changes:          FixtureGitChanges(d),
						CommitsCount:     4,
						DiffMode:         widgets.DiffUnified,
						SelectedDiffPath: "gui/shell/desktop/shell.go",
						DiffOldText:      oldText,
						DiffNewText:      newText,
					})
				})
			},
		},
		{
			ID: "files-pane", Title: "Workspace Files Pane", Group: GroupArtifacts, Ring: 2,
			GoPath: "gui/components/workspace.FilesPane", BoardUI: "https://www.boardui.com/components/files-pane",
			Status: StatusReady, Summary: "Repository file tree + open file tabs workspace pane.",
			Keywords: []string{"文件树", "工作区", "files", "workspace", "explorer"},
			Snippet:  "workspace.FilesPane(p, workspace.FilesPaneProps{RepoName: \"vibevalley\", Tree: nodes})",
			Render: func(p design.Palette, _ *Knobs, d Dataset) {
				wSig := myui.NewSignal[float32](200)
				visSig := myui.NewSignal(true)
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(200)).Children(func() {
					workspace.FilesPane(p, workspace.FilesPaneProps{
						RepoName:       "vibevalley",
						Tree:           FixtureFileTree(d),
						ExpandedDirs:   map[string]bool{"gui": true, "gui/pages": true},
						OpenFiles:      []workspace.OpenFileTab{{Path: "gui/pages/story/view.go", Title: "view.go"}},
						ActiveOpenFile: "gui/pages/story/view.go",
						TreeWidth:      wSig,
						TreeVisible:    visSig,
						RenderOpenFile: func(tab workspace.OpenFileTab) {
							myui.Box().Style(style.Padding(12)).Children(func() {
								myui.Text("Preview: " + tab.Path).Style(style.Font(design.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Ink))
							})
						},
					})
				})
			},
		},
		{
			ID: "canvas-host", Title: "GPU Canvas Host", Group: GroupArtifacts, Ring: 1,
			GoPath: "gui/widgets.CanvasHost", BoardUI: "https://www.boardui.com/components/canvas-host",
			Status: StatusReady, Summary: "Direct mygo/ui GPU Painter surface for whiteboards, charts, and 2D/3D scenes.",
			Keywords: []string{"画布", "白板", "canvas", "painter", "gpu"},
			Snippet:  "widgets.CanvasHost(p, widgets.CanvasHostOptions{Label: \"demo\", Draw: drawFn})",
			Render: func(p design.Palette, _ *Knobs, _ Dataset) {
				cam := widgets.DefaultCameraState()
				myui.Box().Style(style.Width(style.Percent(100)), style.Height(140)).Children(func() {
					widgets.CanvasHost(p, widgets.CanvasHostOptions{
						Label:      "story-demo-canvas",
						Kind:       widgets.HostWhiteboard,
						Camera:     &cam,
						Background: p.Card,
						Draw: func(pt *myui.Painter, vp myui.Rect, _ widgets.CameraState) {
							pt.Fill(myui.Rect{X: vp.X + 16, Y: vp.Y + 16, W: 96, H: 52}, p.Selected, 6)
							pt.Fill(myui.Rect{X: vp.X + 136, Y: vp.Y + 32, W: 112, H: 60}, p.Side, 6)
							pt.Fill(myui.Rect{X: vp.X + 24, Y: vp.Y + 24, W: 24, H: 24}, p.Accent, 4)
						},
					})
				})
			},
		},
	}
}
