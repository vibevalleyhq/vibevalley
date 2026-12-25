package chat

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

var (
	toolCodeSpanBase  = style.Of(design.FontMono(), style.FontSize(12), style.FixedLineHeight(18))
	toolParamChipGeom = style.Of(style.Align(style.Center), style.Gap(4), style.Padding(2, 7, 2, 7), style.Radius(5), style.BorderWidth(1))
)

// ToolUseBarProps configures a stable single-line collapsible tool-call row.
// Never auto-expands or auto-merges during streaming; opens only on explicit user toggle or VerboseProcess.
type ToolUseBarProps struct {
	Seq                 int64
	ActionText          string
	Preview             ToolPreviewData
	DurationMs          int64
	Running             bool
	Denied              bool
	Embedded            bool
	HasWorkspace        bool
	WorkspaceRoot       string
	Spine               TreeSpineProps
	ThreadID            string
	ActiveChildConvID   string
	ChildSteps          []ChildStep
	Open                bool
	OutputExpanded      bool
	OutputCopied        bool
	Zh                  bool
	OnToggle            func()
	OnToggleOutput      func()
	OnCopyText          func(string)
	OnCopyOutput        func(string)
	OnOpenFile          func(path string)
	OnOpenDiff          func(path string)
	OnOpenURL           func(url string)
	OnOpenSubagent      func(convID string)
	RenderChildToolRows func()
}

// ToolIconByName resolves a semantic Kubai icon name from a raw tool name.
// Always returns a non-empty icon registered in gui/design.
func ToolIconByName(toolName string) string {
	low := strings.ToLower(strings.TrimSpace(toolName))
	switch {
	case low == "":
		return "bolt"
	case strings.Contains(low, "plan") || strings.Contains(low, "todo") || strings.Contains(low, "update_steps"):
		return "listOrdered"
	case strings.Contains(low, "subagent") || strings.Contains(low, "swarm") || low == "task" || low == "agent":
		return "agents"
	case low == "ask" || strings.HasPrefix(low, "ask_") || strings.HasSuffix(low, "_ask") || strings.Contains(low, "question") || strings.Contains(low, "interact"):
		return "help"
	case low == "websearch" || low == "web_search" || low == "search_web" || strings.HasPrefix(low, "browser_") || strings.Contains(low, "web") || strings.Contains(low, "fetch") || strings.Contains(low, "url"):
		return "web"
	case strings.Contains(low, "list_dir") || low == "ls" || strings.Contains(low, "directory") || strings.Contains(low, "folder"):
		return "folder"
	case strings.Contains(low, "search") || strings.Contains(low, "grep") || strings.Contains(low, "glob") || strings.Contains(low, "find") || low == "rg":
		return "search"
	case strings.Contains(low, "delete") || strings.Contains(low, "remove") || strings.Contains(low, "unlink") || low == "rm":
		return "delete"
	case strings.Contains(low, "write_file") || strings.Contains(low, "write_to_file") || strings.Contains(low, "create_file") || low == "write":
		return "add"
	case strings.Contains(low, "edit") || strings.Contains(low, "replace") || strings.Contains(low, "patch"):
		return "edit"
	case strings.Contains(low, "read") || strings.Contains(low, "view_file") || strings.Contains(low, "view_code") || low == "cat":
		return "file"
	case strings.HasPrefix(low, "mcp_") || strings.Contains(low, "mcp"):
		return "plug"
	case low == "bash" || low == "shell" || low == "exec" || low == "execute" || strings.Contains(low, "command") || strings.Contains(low, "terminal") || strings.HasPrefix(low, "run_"):
		return "terminal"
	case strings.Contains(low, "diff"):
		return "diff"
	case strings.Contains(low, "git") || strings.Contains(low, "branch"):
		return "branch"
	case strings.Contains(low, "memory") || strings.Contains(low, "recall"):
		return "memory"
	case strings.Contains(low, "note") || strings.Contains(low, "wiki"):
		return "notes"
	case strings.Contains(low, "issue") || strings.Contains(low, "board"):
		return "issues"
	case strings.Contains(low, "message") || strings.Contains(low, "channel") || strings.Contains(low, "chat"):
		return "chat"
	case strings.Contains(low, "schedule") || strings.Contains(low, "cron") || strings.Contains(low, "timer") || strings.Contains(low, "wait"):
		return "clock"
	case strings.Contains(low, "image") || strings.Contains(low, "screenshot"):
		return "image"
	case strings.Contains(low, "audio") || strings.Contains(low, "speech") || strings.Contains(low, "voice"):
		return "audio"
	case strings.Contains(low, "video"):
		return "video"
	case strings.Contains(low, "skill"):
		return "skill"
	default:
		return "bolt"
	}
}

func mediaIconForFilePath(fp string) string {
	clean, _ := ParseFileLineURL(fp)
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(clean))) {
	case ".png", ".jpg", ".jpeg", ".webp", ".gif", ".svg", ".bmp", ".ico", ".tif", ".tiff", ".avif", ".heic", ".heif":
		return "image"
	case ".mp3", ".wav", ".m4a", ".aac", ".ogg", ".flac":
		return "audio"
	case ".mp4", ".mov", ".webm", ".mkv", ".m4v":
		return "video"
	default:
		return ""
	}
}

func imageReadTargetPath(pv ToolPreviewData, actionText string) string {
	if pv.Kind != ToolPreviewRead {
		return ""
	}
	if fp := strings.TrimSpace(pv.FilePath); fp != "" {
		clean, _ := ParseFileLineURL(fp)
		return clean
	}
	for _, cand := range []string{actionText, pv.Title} {
		if op, p := SplitPrefixedFileToolTitle(cand); (op == "read" || op == "file") && p != "" {
			clean, _ := ParseFileLineURL(p)
			return clean
		}
		if t := strings.TrimSpace(cand); looksLikeFilePath(t) {
			clean, _ := ParseFileLineURL(t)
			return clean
		}
	}
	return ""
}

func isImageReadPreview(pv ToolPreviewData, actionText string) bool {
	if pv.Kind != ToolPreviewRead {
		return false
	}
	if mediaIconForFilePath(imageReadTargetPath(pv, actionText)) == "image" {
		return true
	}
	return strings.Contains(strings.ToLower(pv.Output), "showing binary file of type image/")
}

func shouldRenderToolPreviewBody(pv ToolPreviewData, actionText string) bool {
	return !isImageReadPreview(pv, actionText) || pv.Failed
}

func openableImageReadTarget(props ToolUseBarProps) string {
	if props.Denied || props.Preview.Failed || props.OnOpenFile == nil {
		return ""
	}
	if !isImageReadPreview(props.Preview, props.ActionText) {
		return ""
	}
	return imageReadTargetPath(props.Preview, props.ActionText)
}

// ToolKindIcon returns the canonical leading Kubai icon name for a parsed ToolPreviewData.
func ToolKindIcon(pv ToolPreviewData) string {
	switch pv.Kind {
	case ToolPreviewControl:
		if strings.HasPrefix(pv.ToolName, "browser_") {
			return "web"
		}
		return "terminal"
	case ToolPreviewBash:
		return "terminal"
	case ToolPreviewRead:
		if ic := mediaIconForFilePath(pv.FilePath); ic != "" {
			return ic
		}
		if isImageReadPreview(pv, "") {
			return "image"
		}
		return "file"
	case ToolPreviewEdit:
		switch {
		case pv.IsDelete:
			return "delete"
		case pv.IsWrite:
			return "add"
		default:
			return "edit"
		}
	case ToolPreviewSearch:
		low := strings.ToLower(strings.TrimSpace(pv.ToolName))
		if low == "list_dir" || low == "ls" || strings.Contains(low, "list_dir") {
			return "folder"
		}
		return "search"
	case ToolPreviewWeb:
		return "web"
	case ToolPreviewTodo:
		return "listOrdered"
	case ToolPreviewMCP:
		return "plug"
	case ToolPreviewSubagent:
		return "agents"
	default:
		return ToolIconByName(pv.ToolName)
	}
}

// ToolUseBar renders a calm parameter-aware single-line tool call with curved branch gutter,
// pulsing p.Water active node, hover-revealed actions, and click-to-expand preview.
func ToolUseBar(p design.Palette, props ToolUseBarProps) {
	pv := props.Preview
	iconName := ToolKindIcon(pv)
	verb, headline := FormatToolNaturalSummary(props.ActionText, pv, props.Zh)
	if pv.Kind == ToolPreviewTodo && props.Open {
		headline = ""
	}
	iconCol := resolveToolUseIconColor(p, props)
	renderBody := func() {
		renderToolUseBody(p, props, iconName, iconCol, verb, headline)
	}

	if props.Spine.Enabled {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Stretch), style.Overflow(style.Clip)).Children(func() {
			renderToolBranchGutter(p, props.Spine, pv.Kind, props.Running, pv.Failed, props.Denied)
			renderBody()
		})
		return
	}
	if props.Embedded {
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Stretch), style.PaddingLeft(6), style.Overflow(style.Clip)).Children(func() {
			renderSubBranchGutter(p, props.Spine.ConnectBelow, props.Running, pv.Failed)
			renderBody()
		})
		return
	}
	renderBody()
}

func resolveToolUseIconColor(p design.Palette, props ToolUseBarProps) style.Color {
	pv := props.Preview
	switch {
	case props.Denied:
		return p.WarnInk
	case pv.Failed:
		return p.Berry
	case props.Running:
		return p.Water
	case pv.Kind == ToolPreviewTodo && pv.TodoTotal > 0 && pv.TodoDone == pv.TodoTotal:
		return p.OkInk
	default:
		return p.Faint
	}
}

func renderToolUseBody(p design.Palette, props ToolUseBarProps, iconName string, iconCol style.Color, verb, headline string) {
	rowMinH := float32(22)
	rowPad := style.Padding(0, 6, 0, 4)
	if props.Spine.Enabled {
		rowMinH = 26
		rowPad = style.Padding(0.5, 6, 0.5, 0)
	}
	myui.Column().
		Label(fmt.Sprintf("chat-tool-%d", props.Seq)).
		Style(style.Grow(1), style.MinWidth(0), style.Width(style.Percent(100)), style.Overflow(style.Clip)).
		Children(func() {
			myui.Row().
				Group().
				Style(style.MinHeight(rowMinH), rowPad, style.Gap(4), style.Align(style.Center), style.Width(style.Percent(100))).
				Children(func() {
					renderToolUseHeaderButton(p, props, iconName, iconCol, verb, headline)
					renderToolOpenImageAction(p, props)
					renderToolSubagentAction(p, props.Seq, props.Preview, props.ThreadID, props.OnOpenSubagent)
				})
			if props.Open && shouldRenderToolPreviewBody(props.Preview, props.ActionText) {
				ToolPreviewBody(p, props)
			}
			if props.RenderChildToolRows != nil {
				props.RenderChildToolRows()
			}
		})
}

func renderToolUseHeaderButton(p design.Palette, props ToolUseBarProps, iconName string, iconCol style.Color, verb, headline string) {
	pv := props.Preview
	myui.ButtonBase().
		Label(fmt.Sprintf("chat-tool-toggle-%d", props.Seq)).
		Style(style.Direction(style.Horizontal), style.Grow(1), style.MinWidth(0), style.Padding(1.5, 4, 1.5, 4), style.Gap(6), style.Align(style.Center), style.Radius(5), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
		OnClick(func() {
			if imgTarget := openableImageReadTarget(props); imgTarget != "" {
				props.OnOpenFile(imgTarget)
				return
			}
			if props.OnToggle != nil {
				props.OnToggle()
			}
			if pv.Kind == ToolPreviewSubagent && props.ThreadID != "" && props.OnOpenSubagent != nil {
				props.OnOpenSubagent(props.ThreadID)
			}
		}).
		Children(func() {
			design.Icon(iconName, 13, iconCol)
			if verb != "" {
				renderToolUseVerb(p, pv, verb)
			}
			renderToolUseHeadline(p, props, headline)
			renderToolUseTrailingStatus(p, props)
		})
}

func renderToolUseVerb(p design.Palette, pv ToolPreviewData, verb string) {
	verbCol := p.Ink
	if pv.Failed {
		verbCol = p.Muted
	}
	verbWeight := design.FontWeightRegular
	if pv.Kind == ToolPreviewTodo {
		verbWeight = design.FontWeightMedium
	}
	design.Text(verb, design.RoleMuted, p, style.TextColor(verbCol), style.FontWeight(verbWeight), style.SingleLine(true), style.Translate(0, -1))
}

func renderToolUseHeadline(p design.Palette, props ToolUseBarProps, headline string) {
	pv := props.Preview
	useSans := pv.Kind == ToolPreviewWeb || pv.Kind == ToolPreviewTodo || pv.Kind == ToolPreviewSubagent || (pv.Kind == ToolPreviewBash && pv.Description != "")
	headFont := design.FontMono()
	if useSans {
		headFont = design.FontSans()
	}
	headCol := p.Muted
	if pv.Failed {
		headCol = p.Faint
	}
	myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip), style.Translate(0, -1)).Children(func() {
		if headline == "" {
			return
		}
		displayHeadline := formatToolUseDisplayHeadline(props, headline)
		if props.Running {
			shimmerAttr := toolTreeMono12Shimmer
			if useSans {
				shimmerAttr = toolTreeSans12Shimmer
			}
			agentShimmerText(displayHeadline, shimmerAttr, headCol, p.Ink, true)
			return
		}
		myui.Text(displayHeadline).Style(headFont, style.FontSize(12), style.TextColor(headCol), style.SingleLine(true))
	})
}

func formatToolUseDisplayHeadline(props ToolUseBarProps, headline string) string {
	pv := props.Preview
	if pv.Kind == ToolPreviewRead || pv.Kind == ToolPreviewEdit {
		rawPath := headline
		if pv.FilePath != "" {
			rawPath = pv.FilePath
		}
		return MiddleTruncatePath(RelativizeWorkspacePath(rawPath, props.WorkspaceRoot), 64)
	}
	return design.TruncateRunes(headline, 64)
}

func renderToolUseTrailingStatus(p design.Palette, props ToolUseBarProps) {
	pv := props.Preview
	myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
		RenderToolHeaderChips(p, pv, props.Zh)
		if props.DurationMs >= 2000 {
			if dur := FormatDuration(props.DurationMs); dur != "" {
				design.Text(dur, design.RoleCaption, p, style.SingleLine(true))
			}
		}
		switch {
		case props.Running:
			design.Text(locales.ChatRunning(), design.RoleCaption, p, style.TextColor(p.Water), style.SingleLine(true))
		case props.Denied:
			design.Icon("lock", 11.5, p.WarnInk)
			design.Text(locales.ChatDenied(), design.RoleCaption, p, style.TextColor(p.WarnInk), style.SingleLine(true))
		case pv.Failed:
			design.Icon("warn", 11.5, p.Berry)
		}
	})
}

func renderToolMetaChip(p design.Palette, text string, mono bool, fg, bg style.Color) {
	font := design.FontSans()
	if mono {
		font = design.FontMono()
	}
	myui.Box().
		Style(style.Padding(1, 6, 1, 6), style.Radius(4), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() {
			myui.Text(text).Style(font, style.FontSize(10.5), style.TextColor(fg), style.SingleLine(true))
		})
}

// RenderToolHeaderChips renders compact header metadata (diff stats, match count, progress).
func RenderToolHeaderChips(p design.Palette, pv ToolPreviewData, zh bool) {
	switch pv.Kind {
	case ToolPreviewEdit:
		if pv.Added > 0 {
			myui.Textf("+%d", pv.Added).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.OkInk), style.SingleLine(true))
		}
		if pv.Removed > 0 {
			myui.Textf("−%d", pv.Removed).Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Berry), style.SingleLine(true))
		}
		if pv.Added == 0 && pv.Removed == 0 && pv.StreamingBytes > 0 {
			if sz := FormatByteSize(pv.StreamingBytes); sz != "" {
				design.Text(sz, design.RoleCaption, p, style.TextColor(p.Water), style.SingleLine(true))
			}
		}
	case ToolPreviewSearch:
		if pv.SearchMatchCount > 0 {
			lbl := design.PickLocale(zh, fmt.Sprintf("%d 处 · %d 文件", pv.SearchMatchCount, len(pv.SearchGroups)), fmt.Sprintf("%d hits · %d files", pv.SearchMatchCount, len(pv.SearchGroups)))
			design.Text(lbl, design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true))
		}
	case ToolPreviewWeb:
		if len(pv.WebSources) > 0 {
			lbl := design.PickLocale(zh, fmt.Sprintf("已阅读 %d 个网页", len(pv.WebSources)), fmt.Sprintf("%d pages", len(pv.WebSources)))
			design.Text(lbl, design.RoleCaption, p, style.TextColor(p.Water), style.SingleLine(true))
		}
	case ToolPreviewTodo:
		if pv.TodoTotal > 0 {
			col := p.Muted
			if pv.TodoDone >= pv.TodoTotal {
				col = p.OkInk
			}
			design.Text(fmt.Sprintf("%d/%d", pv.TodoDone, pv.TodoTotal), design.RoleCode, p, style.FontSize(11), style.TextColor(col), style.SingleLine(true))
		}
	case ToolPreviewSubagent:
		if pv.SubagentModel != "" {
			design.Text(pv.SubagentModel, design.RoleCaption, p, style.TextColor(p.Faint), style.SingleLine(true))
		}
	}
}

func renderToolOpenImageAction(p design.Palette, props ToolUseBarProps) {
	target := openableImageReadTarget(props)
	if target == "" {
		return
	}
	tip := design.PickLocale(props.Zh, "在右侧打开图片", "Open image in right pane")
	design.CompactIconButton("sidebarRight", tip, design.CompactToneDefault, p).
		Label(fmt.Sprintf("chat-tool-open-image-%d", props.Seq)).
		OnClick(func() { props.OnOpenFile(target) })
}

// ToolPreviewBody renders the expanded parameter-aware body of a ToolUseBar.
func ToolPreviewBody(p design.Palette, props ToolUseBarProps) {
	if !shouldRenderToolPreviewBody(props.Preview, props.ActionText) {
		return
	}
	pv := props.Preview
	bodyPad := style.Padding(3, 4, 5, 16)
	if pv.Kind == ToolPreviewTodo && props.Spine.Enabled {
		bodyPad = style.Padding(2, 4, 6, 4)
	}
	myui.Column().
		Label(fmt.Sprintf("chat-tool-preview-%d", props.Seq)).
		Style(style.Width(style.Percent(100)), bodyPad, style.Gap(6)).
		Children(func() {
			hasRich := renderRichToolPreviewKind(p, props)
			if pv.Kind != ToolPreviewBash && (!hasRich || ShouldRenderPreviewFailureOutput(pv.Failed, hasRich, pv.Output) || pv.Kind == ToolPreviewMCP || pv.Kind == ToolPreviewOther) && pv.Output != "" {
				renderToolOutputBox(p, props, pv.Output, pv.Failed, 700)
			}
		})
}

func renderRichToolPreviewKind(p design.Palette, props ToolUseBarProps) bool {
	pv := props.Preview
	copyFn := func(text string) {
		if props.OnCopyText != nil {
			props.OnCopyText(text)
		}
	}
	switch pv.Kind {
	case ToolPreviewBash:
		renderBashToolCard(p, props)
		return true
	case ToolPreviewRead:
		if pv.Output == "" || pv.Failed {
			return false
		}
		code, startLn := CleanReadOutput(pv.Output, pv.StartLine)
		design.CodeBlock(p, design.CodeBlockOptions{Language: pv.Language, Code: code, Highlight: design.ShikiHighlight, ShowLineNumbers: true, StartLine: startLn, OnCopy: copyFn})
		return true
	case ToolPreviewEdit:
		return renderEditPreviewBody(p, pv, copyFn)
	case ToolPreviewSearch:
		if pv.Output != "" {
			renderToolOutputBox(p, props, pv.Output, pv.Failed, 1600)
		}
		return true
	case ToolPreviewWeb:
		renderWebPreviewBody(p, props)
		return true
	case ToolPreviewTodo:
		renderInlineTodoPreview(p, pv)
		return true
	case ToolPreviewSubagent:
		renderSubagentPreviewBody(p, props)
		return true
	case ToolPreviewMCP, ToolPreviewOther:
		if pv.Subtitle == "" && len(pv.Params) == 0 {
			return false
		}
		if pv.Subtitle != "" {
			renderToolMetaChip(p, "MCP · "+pv.Subtitle, true, p.Muted, p.Side)
		}
		renderStructuredToolParams(p, props, pv.Params)
		return true
	default:
		return false
	}
}

func renderEditPreviewBody(p design.Palette, pv ToolPreviewData, copyFn func(string)) bool {
	if len(pv.DiffLines) > 0 {
		design.DiffView(p, design.DiffViewOptions{Title: pv.FilePath, Mode: design.DiffUnified, Lines: pv.DiffLines, ContextLines: 3, HideHeader: true, OnCopy: copyFn})
		return true
	}
	if pv.IsWrite && pv.WriteContent != "" {
		design.CodeBlock(p, design.CodeBlockOptions{Language: pv.Language, Code: strings.TrimSuffix(pv.WriteContent, "\n"), Highlight: design.ShikiHighlight, ShowLineNumbers: true, OnCopy: copyFn})
		return true
	}
	return false
}

func renderWebPreviewBody(p design.Palette, props ToolUseBarProps) {
	pv := props.Preview
	if len(pv.WebSources) > 0 {
		sources := make([]WebSearchSource, 0, len(pv.WebSources))
		for _, src := range pv.WebSources {
			sources = append(sources, WebSearchSource{Title: src.Title, Domain: src.Domain, Snippet: src.Snippet, URL: src.URL})
		}
		SearchSourceList(SearchSourceListProps{Sources: sources, OnOpenURL: props.OnOpenURL, LabelPrefix: fmt.Sprintf("chat-tool-web-%d", props.Seq)}, p)
	} else if pv.Output != "" {
		design.Text(design.TruncateRunes(pv.Output, 600), design.RoleMuted, p, style.FixedLineHeight(18)).Selectable()
	}
}

func renderSubagentPreviewBody(p design.Palette, props ToolUseBarProps) {
	pv := props.Preview
	if pv.SubagentRole != "" || pv.SubagentModel != "" {
		myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6)).Children(func() {
			if pv.SubagentRole != "" {
				renderToolMetaChip(p, pv.SubagentRole, false, p.Ink, p.Side)
			}
			if pv.SubagentModel != "" {
				renderToolMetaChip(p, pv.SubagentModel, true, p.Muted, p.Side)
			}
		})
	}
	if pv.SubagentPrompt != "" {
		myui.Box().Style(style.Width(style.Percent(100)), style.Padding(6, 10, 6, 10), style.Radius(6), style.Background(p.Side)).Children(func() {
			design.Text(design.TruncateRunes(pv.SubagentPrompt, 280), design.RoleMuted, p, style.FixedLineHeight(17))
		})
	}
	if props.ThreadID != "" && props.ActiveChildConvID == props.ThreadID && len(props.ChildSteps) > 0 {
		myui.Column().Style(style.Width(style.Percent(100)), style.Padding(4, 0, 2, 10), style.Gap(4), style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Line)).Children(func() {
			for _, child := range props.ChildSteps {
				ChildStepRow(p, child)
			}
		})
	}
}

func renderBashToolCard(p design.Palette, props ToolUseBarProps) {
	pv := props.Preview
	if testRes, ok := ParseTestRunOutput(pv.Command, pv.Output); ok {
		if props.HasWorkspace && props.OnOpenFile != nil {
			testRes.OnOpenTest = func(ft FailedTest) {
				if ft.File != "" {
					props.OnOpenFile(ft.File)
				}
			}
		}
		TestResultCard(testRes, p)
	}
	CommandRunCard(CommandRunCardProps{
		Label: fmt.Sprintf("chat-tool-bash-%d", props.Seq), CmdCopyLabel: fmt.Sprintf("chat-tool-cmd-copy-%d", props.Seq),
		OutCopyLabel: fmt.Sprintf("chat-tool-out-copy-%d", props.Seq), OutExpandLabel: fmt.Sprintf("chat-tool-out-expand-%d", props.Seq),
		LocsSeq: props.Seq, Command: pv.Command, Cwd: pv.Cwd, Output: pv.Output, Failed: pv.Failed, Running: props.Running,
		HasWorkspace: props.HasWorkspace, OutputExpanded: props.OutputExpanded, OutputCopied: props.OutputCopied,
		PreviewLimit: 1200, Zh: props.Zh, OnCopyCommand: props.OnCopyText, OnCopyOutput: props.OnCopyOutput,
		OnToggleOutput: props.OnToggleOutput, OnOpenFile: props.OnOpenFile,
	}, p)
}

func renderHighlightedCodeLine(p design.Palette, l design.CodeLine) {
	spans := make([]myui.Span, 0, max(1, len(l.Tokens)))
	for _, tok := range l.Tokens {
		fg := tok.Color
		if fg.A == 0 {
			fg = p.CodeInk
		}
		attrs := []style.Attr{toolCodeSpanBase, style.TextColor(fg)}
		if tok.Bold {
			attrs = append(attrs, style.FontWeight(design.FontWeightMedium))
		}
		if tok.Italic {
			attrs = append(attrs, style.Italic(true))
		}
		if tok.Underline {
			attrs = append(attrs, style.Underline(true))
		}
		spans = append(spans, myui.Span{Text: tok.Text, Style: style.Of(attrs...)})
	}
	if len(spans) == 0 {
		emptyAttrs := []style.Attr{toolCodeSpanBase, style.TextColor(p.CodeInk)}
		spans = append(spans, myui.Span{Text: " ", Style: style.Of(emptyAttrs...)})
	}
	myui.RichText(func() { myui.Spans(spans) }).
		Style(style.Width(style.Percent(100)), style.MinWidth(0), toolCodeSpanBase).
		PreserveSpaces().Selectable()
}

func renderToolOutputBox(p design.Palette, props ToolUseBarProps, rawOutput string, failed bool, previewLimit int) {
	cleaned := strings.TrimRight(StripANSI(rawOutput), "\n")
	if cleaned == "" {
		return
	}
	bg, fg := p.Side, p.Muted
	if failed {
		bg, fg = p.BadSoft, p.Berry
	}
	onCopy := props.OnCopyOutput
	if onCopy == nil {
		onCopy = props.OnCopyText
	}
	renderFloatingOutputPane(p, floatingOutputPaneProps{
		wrapAttrs:      []style.Attr{commandRunOutWrap, style.Radius(6), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Clip)},
		cleaned:        cleaned,
		fg:             fg,
		previewLimit:   previewLimit,
		outputExpanded: props.OutputExpanded,
		outputCopied:   props.OutputCopied,
		zh:             props.Zh,
		copyLabel:      fmt.Sprintf("chat-tool-out-copy-%d", props.Seq),
		expandLabel:    fmt.Sprintf("chat-tool-out-expand-%d", props.Seq),
		onCopy:         onCopy,
		onToggle:       props.OnToggleOutput,
	})
}

func renderInlineTodoPreview(p design.Palette, pv ToolPreviewData) {
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
		for _, item := range pv.TodoItems {
			st := strings.ToLower(strings.TrimSpace(item.Status))
			textCol, weight := p.Muted, 400
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
				switch st {
				case "done", "completed":
					design.Icon("ticked", 12, p.OkInk)
				case "in_progress", "working", "running":
					renderTodoActiveDot(p.Water)
					textCol, weight = p.Ink, 500
				case "failed", "error":
					design.Icon("warn", 12, p.Berry)
					textCol, weight = p.Berry, 500
				default:
					renderTodoPendingRing(p.Faint)
				}
				design.Text(item.Title, design.RoleMuted, p, style.TextColor(textCol), style.Grow(1), style.MinWidth(0), style.FontWeight(weight))
			})
		}
	})
}

func renderTodoActiveDot(col style.Color) {
	myui.Box().Style(style.Size(12, 12), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
		var halo, core myui.Path
		halo.Circle(cx, cy, 4.8)
		pt.FillPath(&halo, col.Alpha(0.18))
		core.Circle(cx, cy, 2.4)
		pt.FillPath(&core, col)
	})
}

func renderTodoPendingRing(col style.Color) {
	myui.Box().Style(style.Size(12, 12), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		var ring myui.Path
		ring.Circle(r.X+r.W*0.5, r.Y+r.H*0.5, 3.8)
		pt.StrokePath(&ring, 1.2, col)
	})
}

func renderStructuredToolParams(p design.Palette, props ToolUseBarProps, params []ToolParamKV) {
	if len(params) == 0 {
		return
	}
	var shortParams, longParams []ToolParamKV
	for _, kv := range params {
		if kv.Long {
			longParams = append(longParams, kv)
		} else {
			shortParams = append(shortParams, kv)
		}
	}
	renderChipText := func(item ToolParamKV, underline bool) {
		myui.Text(item.Key+":").Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
		myui.Text(design.TruncateRunes(item.Value, 48)).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Ink), style.Underline(underline), style.SingleLine(true))
	}
	if len(shortParams) > 0 {
		myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6)).Children(func() {
			for _, kv := range shortParams {
				item := kv
				if (item.IsPath && props.HasWorkspace && props.OnOpenFile != nil) || item.IsURL {
					myui.ButtonBase().
						Style(style.Direction(style.Horizontal), toolParamChipGeom, style.Background(p.Side), style.BorderColor(p.Line), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
						OnClick(func() {
							if item.IsURL {
								if props.OnOpenURL != nil {
									props.OnOpenURL(item.Value)
								} else if c := myui.Current(); c != nil {
									c.OpenURL(item.Value)
								}
							} else if item.IsPath && props.OnOpenFile != nil {
								props.OnOpenFile(item.Value)
							}
						}).
						Children(func() { renderChipText(item, true) })
				} else {
					myui.Row().Style(toolParamChipGeom, style.Background(p.Side), style.BorderColor(p.Line)).Children(func() { renderChipText(item, false) })
				}
			}
		})
	}
	for _, kv := range longParams {
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
			myui.Text(kv.Key).Style(design.FontMono(), style.FontSize(10.5), style.FontWeight(design.FontWeightRegular), style.TextColor(p.Faint))
			myui.Box().Style(style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Radius(6), style.Background(p.Side)).Children(func() {
				design.Text(design.TruncateRunes(kv.Value, 420), design.RoleCode, p, style.FixedLineHeight(16.5)).Selectable()
			})
		})
	}
}
