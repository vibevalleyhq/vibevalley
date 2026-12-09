package chat

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/kit/ui/widgets"
	"vibevalley.dev/vibevalley/locales"
)

// ToolCallRowProps configures a stable single-line collapsible tool-call row.
// Never auto-expands or auto-merges during streaming; opens only on explicit user toggle or VerboseProcess.
type ToolCallRowProps struct {
	Seq                 int64
	ActionText          string
	Preview             ToolPreviewData
	DurationMs          int64
	Running             bool
	Denied              bool
	Embedded            bool
	HasWorkspace        bool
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

// ToolCallRow renders a calm parameter-aware single-line tool call with optional click-to-expand preview.
func ToolCallRow(p components.Palette, props ToolCallRowProps) {
	pv := props.Preview
	open := props.Open

	iconName := "bolt"
	switch pv.Kind {
	case ToolPreviewBash:
		iconName = "terminal"
	case ToolPreviewRead:
		iconName = "file"
	case ToolPreviewEdit:
		switch {
		case pv.IsDelete:
			iconName = "delete"
		case pv.IsWrite:
			iconName = "add"
		default:
			iconName = "edit"
		}
	case ToolPreviewSearch:
		iconName = "search"
	case ToolPreviewWeb:
		iconName = "web"
	case ToolPreviewTodo:
		iconName = "check"
	case ToolPreviewMCP:
		iconName = "plug"
	case ToolPreviewSubagent:
		iconName = "agents"
	}

	verb, headline := FormatToolNaturalSummary(props.ActionText, pv, props.Zh)
	iconCol := p.Faint
	if props.Denied {
		iconCol = p.WarnInk
	} else if pv.Failed {
		iconCol = p.Berry
	} else if props.Running {
		iconCol = p.Water
	}

	myui.Column().
		Label(fmt.Sprintf("chat-tool-%d", props.Seq)).
		Style(style.Width(style.Percent(100)), style.Overflow(style.Clip)).
		Children(func() {
			myui.Row().
				Style(style.MinHeight(22), style.Padding(0, 6, 0, 4), style.Gap(4), style.Align(style.Center), style.Width(style.Percent(100))).
				Children(func() {
					myui.ButtonBase().
						Label(fmt.Sprintf("chat-tool-toggle-%d", props.Seq)).
						Style(
							style.Direction(style.Horizontal),
							style.Grow(1),
							style.MinWidth(0),
							style.Padding(1.5, 4, 1.5, 4),
							style.Gap(6),
							style.Align(style.Center),
							style.Radius(5),
							style.Cursor(style.CursorPointer),
							style.Hover(style.Background(p.Hover)),
						).
						OnClick(func() {
							if props.OnToggle != nil {
								props.OnToggle()
							}
							if pv.Kind == ToolPreviewSubagent && props.ThreadID != "" && props.OnOpenSubagent != nil {
								props.OnOpenSubagent(props.ThreadID)
							}
						}).
						Children(func() {
							components.Icon(iconName, 13, iconCol)
							if verb != "" {
								verbCol := p.Ink
								if pv.Failed {
									verbCol = p.Muted
								}
								myui.Text(verb).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(12),
									style.FontWeight(500),
									style.TextColor(verbCol),
									style.SingleLine(true),
								)
							}
							headFont := components.DefaultTypography.Mono
							if pv.Kind == ToolPreviewWeb || pv.Kind == ToolPreviewTodo || pv.Kind == ToolPreviewSubagent || (pv.Kind == ToolPreviewBash && pv.Description != "") {
								headFont = components.DefaultTypography.Sans
							}
							headCol := p.Muted
							if pv.Failed {
								headCol = p.Faint
							}
							myui.Box().Style(style.Grow(1), style.MinWidth(0), style.Overflow(style.Clip)).Children(func() {
								if headline != "" {
									displayHeadline := TruncateRunes(headline, 64)
									if pv.Kind == ToolPreviewRead || pv.Kind == ToolPreviewEdit {
										displayHeadline = MiddleTruncatePath(headline, 64)
									}
									myui.Text(displayHeadline).Style(
										style.Font(headFont),
										style.FontSize(12),
										style.TextColor(headCol),
										style.SingleLine(true),
									)
								}
							})

							myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
								RenderToolHeaderChips(p, pv, props.Zh)
								if props.DurationMs >= 2000 {
									if dur := FormatDurationLocale(props.DurationMs, props.Zh); dur != "" {
										myui.Text(dur).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
									}
								}
								if props.Running {
									myui.Text(locales.ChatRunning()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.Water), style.SingleLine(true))
								} else if props.Denied {
									components.Icon("lock", 11.5, p.WarnInk)
									myui.Text(locales.ChatDenied()).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(10.5), style.TextColor(p.WarnInk), style.SingleLine(true))
								} else if pv.Failed {
									components.Icon("warn", 11.5, p.Berry)
								}
							})
						})

					if pv.FilePath != "" && props.HasWorkspace {
						fp := pv.FilePath
						if !pv.IsDelete && props.OnOpenFile != nil {
							components.CompactIconButton("file", locales.ChatOpenFile(), components.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-tool-open-file-%d", props.Seq)).
								OnClick(func() { props.OnOpenFile(fp) })
						}
						if pv.Kind == ToolPreviewEdit && props.OnOpenDiff != nil {
							components.CompactIconButton("diff", locales.ChatOpenDiff(), components.CompactToneDefault, p).
								Label(fmt.Sprintf("chat-tool-open-diff-%d", props.Seq)).
								OnClick(func() { props.OnOpenDiff(fp) })
						}
					}
					if pv.Kind == ToolPreviewSubagent && props.ThreadID != "" && props.OnOpenSubagent != nil {
						tid := props.ThreadID
						components.CompactIconButton("log", locales.ChatSubagentTranscript(), components.CompactToneDefault, p).
							Label(fmt.Sprintf("chat-subagent-open-%d", props.Seq)).
							OnClick(func() { props.OnOpenSubagent(tid) })
					}
				})

			if open {
				ToolPreviewBody(p, props)
			}

			if props.RenderChildToolRows != nil {
				props.RenderChildToolRows()
			}
		})
}

func renderToolMetaChip(p components.Palette, text string, mono bool, fg, bg style.Color) {
	fam := components.DefaultTypography.Sans
	if mono {
		fam = components.DefaultTypography.Mono
	}
	myui.Box().
		Style(style.Padding(1, 6, 1, 6), style.Radius(4), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Line)).
		Children(func() {
			myui.Text(text).Style(style.Font(fam), style.FontSize(10.5), style.TextColor(fg), style.SingleLine(true))
		})
}

// RenderToolHeaderChips renders parameter-aware compact header chips (line range, diff stats, match count, exit code).
func RenderToolHeaderChips(p components.Palette, pv ToolPreviewData, zh bool) {
	switch pv.Kind {
	case ToolPreviewRead:
		if pv.LineRange != "" {
			renderToolMetaChip(p, pv.LineRange, true, p.Muted, p.Page)
		} else if pv.OutputLines > 0 {
			renderToolMetaChip(p, pickLoc(zh, fmt.Sprintf("%d 行", pv.OutputLines), fmt.Sprintf("%d lines", pv.OutputLines)), false, p.Faint, p.Page)
		}
	case ToolPreviewEdit:
		if pv.Added > 0 {
			myui.Textf("+%d", pv.Added).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.OkInk), style.SingleLine(true))
		}
		if pv.Removed > 0 {
			myui.Textf("−%d", pv.Removed).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Berry), style.SingleLine(true))
		}
		if pv.Added == 0 && pv.Removed == 0 && pv.StreamingBytes > 0 {
			if sz := FormatByteSize(pv.StreamingBytes); sz != "" {
				renderToolMetaChip(p, sz, true, p.Water, p.Page)
			}
		}
	case ToolPreviewSearch:
		if pv.SearchDir != "" {
			renderToolMetaChip(p, TruncateRunes(filepath.Base(pv.SearchDir), 18), true, p.Muted, p.Page)
		}
		if pv.SearchMatchCount > 0 {
			lbl := pickLoc(zh, fmt.Sprintf("%d 处 · %d 文件", pv.SearchMatchCount, len(pv.SearchGroups)), fmt.Sprintf("%d hits · %d files", pv.SearchMatchCount, len(pv.SearchGroups)))
			renderToolMetaChip(p, lbl, false, p.Muted, p.Page)
		}
	case ToolPreviewWeb:
		if len(pv.WebSources) > 0 {
			lbl := pickLoc(zh, fmt.Sprintf("已阅读 %d 个网页", len(pv.WebSources)), fmt.Sprintf("%d pages", len(pv.WebSources)))
			renderToolMetaChip(p, lbl, false, p.Water, p.Page)
		} else if pv.WebDomain != "" {
			renderToolMetaChip(p, pv.WebDomain, true, p.Muted, p.Page)
		}
	case ToolPreviewBash:
		if pv.ExitCode != nil && *pv.ExitCode != 0 {
			renderToolMetaChip(p, fmt.Sprintf("exit %d", *pv.ExitCode), true, p.Berry, p.BadSoft)
		}
	case ToolPreviewTodo:
		if pv.TodoTotal > 0 {
			renderToolMetaChip(p, fmt.Sprintf("%d/%d", pv.TodoDone, pv.TodoTotal), true, p.OkInk, p.OkSoft)
		}
	case ToolPreviewSubagent:
		if pv.SubagentModel != "" {
			renderToolMetaChip(p, pv.SubagentModel, true, p.Muted, p.Page)
		}
	}
}

// ToolPreviewBody renders the expanded parameter-aware body of a ToolCallRow.
func ToolPreviewBody(p components.Palette, props ToolCallRowProps) {
	pv := props.Preview
	zh := props.Zh
	copyFn := func(text string) {
		if props.OnCopyText != nil {
			props.OnCopyText(text)
		}
	}
	myui.Column().
		Label(fmt.Sprintf("chat-tool-preview-%d", props.Seq)).
		Style(style.Width(style.Percent(100)), style.Padding(3, 4, 5, 16), style.Gap(6)).
		Children(func() {
			hasRich := false
			switch pv.Kind {
			case ToolPreviewBash:
				hasRich = true
				renderBashToolCard(p, props)

			case ToolPreviewRead:
				if pv.Output != "" && !pv.Failed {
					hasRich = true
					code, startLn := CleanReadOutput(pv.Output, pv.StartLine)
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:        pv.Language,
						Code:            code,
						Highlight:       widgets.ShikiHighlight,
						ShowLineNumbers: true,
						StartLine:       startLn,
						OnCopy:          copyFn,
					})
				}

			case ToolPreviewEdit:
				if len(pv.DiffLines) > 0 {
					hasRich = true
					widgets.DiffView(p, widgets.DiffViewOptions{
						Title:        pv.FilePath,
						Mode:         widgets.DiffUnified,
						Lines:        pv.DiffLines,
						ContextLines: 3,
						OnCopy:       copyFn,
					})
				} else if pv.IsWrite && pv.WriteContent != "" {
					hasRich = true
					widgets.CodeBlock(p, widgets.CodeBlockOptions{
						Language:        pv.Language,
						Code:            strings.TrimSuffix(pv.WriteContent, "\n"),
						Highlight:       widgets.ShikiHighlight,
						ShowLineNumbers: true,
						OnCopy:          copyFn,
					})
				}

			case ToolPreviewSearch:
				hasRich = true
				myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6)).Children(func() {
					if pv.Subtitle != "" {
						renderToolMetaChip(p, locales.ChatPattern()+pv.Subtitle, true, p.Ink, p.Side)
					}
					if pv.SearchDir != "" {
						renderToolMetaChip(p, "dir: "+pv.SearchDir, true, p.Muted, p.Side)
					}
					if pv.SearchGlob != "" {
						renderToolMetaChip(p, "glob: "+pv.SearchGlob, true, p.Muted, p.Side)
					}
				})
				if len(pv.SearchGroups) > 0 {
					myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
						for _, grp := range pv.SearchGroups {
							g := grp
							myui.Column().
								Style(style.Width(style.Percent(100)), style.Radius(6), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Overflow(style.Clip)).
								Children(func() {
									myui.ButtonBase().
										Style(style.Direction(style.Horizontal), style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6), style.Padding(5, 8, 5, 8), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
										OnClick(func() {
											if props.HasWorkspace && props.OnOpenFile != nil {
												props.OnOpenFile(g.FilePath)
											}
										}).
										Children(func() {
											components.FileIcon(g.FilePath, false, false, 12.5, p)
											myui.Text(g.FilePath).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
											if len(g.Matches) > 0 {
												myui.Textf("%d", len(g.Matches)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint))
											}
										})
									if len(g.Matches) > 0 {
										myui.Column().
											Style(style.Width(style.Percent(100)), style.Padding(4, 8, 6, 8), style.Gap(3), style.Background(p.Page), style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line)).
											Children(func() {
												for _, m := range g.Matches {
													myui.Row().Style(style.Gap(8), style.Align(style.Start), style.Width(style.Percent(100))).Children(func() {
														if m.Line > 0 {
															myui.Textf("L%d", m.Line).Style(style.Width(36), style.NoShrink(true), style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
														}
														myui.Text(TruncateRunes(m.Text, 120)).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
													})
												}
											})
									}
								})
						}
					})
				} else if pv.Output != "" {
					myui.Text(TruncateRunes(pv.Output, 600)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.TextColor(p.Muted))
				}

			case ToolPreviewWeb:
				hasRich = true
				if len(pv.WebSources) > 0 {
					myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
						for idx, src := range pv.WebSources {
							item := src
							myui.ButtonBase().
								Style(style.Direction(style.Vertical), style.Width(style.Percent(100)), style.Padding(7, 10, 7, 10), style.Gap(3), style.Radius(7), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
								OnClick(func() {
									if item.URL != "" {
										if props.OnOpenURL != nil {
											props.OnOpenURL(item.URL)
										} else if c := myui.Current(); c != nil {
											c.OpenURL(item.URL)
										}
									}
								}).
								Children(func() {
									myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(6)).Children(func() {
										renderToolMetaChip(p, fmt.Sprintf("%d", idx+1), true, p.Muted, p.Page)
										myui.Text(item.Title).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(500), style.TextColor(p.Ink), style.SingleLine(true))
										myui.Text(item.Domain).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
									})
									if item.Snippet != "" {
										myui.Text(item.Snippet).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FixedLineHeight(17), style.TextColor(p.Muted))
									}
								})
						}
					})
				} else if pv.Output != "" {
					myui.Text(TruncateRunes(pv.Output, 600)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FixedLineHeight(18), style.TextColor(p.Muted)).Selectable()
				}

			case ToolPreviewTodo:
				hasRich = true
				renderInlineTodoPreview(p, pv, zh)

			case ToolPreviewSubagent:
				hasRich = true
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
					myui.Box().
						Style(style.Width(style.Percent(100)), style.Padding(6, 10, 6, 10), style.Radius(6), style.Background(p.Side)).
						Children(func() {
							myui.Text(TruncateRunes(pv.SubagentPrompt, 280)).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11.5), style.FixedLineHeight(17), style.TextColor(p.Muted))
						})
				}
				if props.ThreadID != "" && props.ActiveChildConvID == props.ThreadID && len(props.ChildSteps) > 0 {
					myui.Column().
						Style(style.Width(style.Percent(100)), style.Padding(4, 0, 2, 10), style.Gap(4), style.BorderWidth(0, 0, 0, 2), style.BorderColor(p.Line)).
						Children(func() {
							for _, child := range props.ChildSteps {
								ChildStepRow(p, child)
							}
						})
				}

			case ToolPreviewMCP, ToolPreviewOther:
				if pv.Subtitle != "" || len(pv.Params) > 0 {
					hasRich = true
					if pv.Subtitle != "" {
						renderToolMetaChip(p, "MCP · "+pv.Subtitle, true, p.Muted, p.Side)
					}
					renderStructuredToolParams(p, props, pv.Params)
				}
			}

			if pv.Kind != ToolPreviewBash && (!hasRich || ShouldRenderPreviewFailureOutput(pv.Failed, hasRich, pv.Output) || pv.Kind == ToolPreviewMCP || pv.Kind == ToolPreviewOther) && pv.Output != "" {
				renderToolOutputBox(p, props, pv.Output, pv.Failed, 700)
			}
		})
}

func renderBashToolCard(p components.Palette, props ToolCallRowProps) {
	pv := props.Preview
	rawCmd := strings.TrimRight(pv.Command, "\n")
	cleanedOut := strings.TrimRight(StripANSI(pv.Output), "\n")
	if rawCmd == "" && cleanedOut == "" {
		return
	}

	myui.Column().
		Label(fmt.Sprintf("chat-tool-bash-%d", props.Seq)).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(components.DefaultRadii.LG),
			style.Background(p.CodeBg),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		Children(func() {
			if rawCmd != "" {
				lines := widgets.ShikiHighlight("bash", rawCmd, p.Dark)
				if len(lines) == 0 {
					lines = widgets.PlainCodeLines(rawCmd, p.CodeInk)
				}
				myui.Column().
					Style(style.Width(style.Percent(100)), style.Padding(8, 10, 8, 12), style.Gap(4), style.Background(p.CodeBg)).
					Children(func() {
						if pv.Cwd != "" {
							myui.Text(pv.Cwd).Style(
								style.Font(components.DefaultTypography.Mono),
								style.FontSize(10.5),
								style.TextColor(p.Faint),
								style.SingleLine(true),
							)
						}
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(8)).Children(func() {
							myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(0)).Children(func() {
								for _, l := range lines {
									renderHighlightedCodeLine(p, l)
								}
							})
							if props.OnCopyText != nil {
								cmd := rawCmd
								components.CompactIconButton("copy", locales.ChatCopy(), components.CompactToneDefault, p).
									Label(fmt.Sprintf("chat-tool-cmd-copy-%d", props.Seq)).
									OnClick(func() { props.OnCopyText(cmd) })
							}
						})
					})
			}

			if cleanedOut != "" {
				bg, fg := p.Page, p.Muted
				if pv.Failed {
					bg, fg = p.BadSoft, p.Berry
				}
				outAttrs := []style.Attr{
					style.Width(style.Percent(100)),
					style.Padding(8, 10, 8, 12),
					style.Gap(6),
					style.Background(bg),
				}
				if rawCmd != "" {
					outAttrs = append(outAttrs, style.BorderWidth(1, 0, 0, 0), style.BorderColor(p.Line))
				}
				if props.OutputExpanded {
					outAttrs = append(outAttrs, style.MaxHeight(320), style.Overflow(style.Scroll))
				}
				myui.Column().Style(outAttrs...).Children(func() {
					renderToolOutputContent(p, props, cleanedOut, fg, 1200)
				})
			}
		})
}

func renderHighlightedCodeLine(p components.Palette, l widgets.CodeLine) {
	spans := make([]myui.Span, 0, len(l.Tokens))
	for _, tok := range l.Tokens {
		fg := tok.Color
		if fg.A == 0 {
			fg = p.CodeInk
		}
		attrs := []style.Attr{
			style.Font(components.DefaultTypography.Mono),
			style.FontSize(12),
			style.FixedLineHeight(18),
			style.TextColor(fg),
		}
		if tok.Bold {
			attrs = append(attrs, style.FontWeight(600))
		}
		if tok.Italic {
			attrs = append(attrs, style.Italic(true))
		}
		if tok.Underline {
			attrs = append(attrs, style.Underline(true))
		}
		spans = append(spans, myui.Span{
			Text:  tok.Text,
			Style: style.Of(attrs...),
		})
	}
	if len(spans) == 0 {
		spans = append(spans, myui.Span{
			Text: " ",
			Style: style.Of(
				style.Font(components.DefaultTypography.Mono),
				style.FontSize(12),
				style.FixedLineHeight(18),
				style.TextColor(p.CodeInk),
			),
		})
	}
	myui.RichText(func() {
		myui.Spans(spans)
	}).Style(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Font(components.DefaultTypography.Mono),
		style.FontSize(12),
		style.FixedLineHeight(18),
	).PreserveSpaces().Selectable()
}

func renderToolOutputBox(p components.Palette, props ToolCallRowProps, rawOutput string, failed bool, previewLimit int) {
	cleaned := strings.TrimRight(StripANSI(rawOutput), "\n")
	if cleaned == "" {
		return
	}
	bg, fg := p.Side, p.Muted
	if failed {
		bg, fg = p.BadSoft, p.Berry
	}
	boxStyle := []style.Attr{style.Width(style.Percent(100)), style.Padding(8, 10, 8, 10), style.Gap(6), style.Radius(6), style.Background(bg), style.BorderWidth(1), style.BorderColor(p.Line)}
	if props.OutputExpanded {
		boxStyle = append(boxStyle, style.MaxHeight(320), style.Overflow(style.Scroll))
	}
	myui.Column().Style(boxStyle...).Children(func() {
		renderToolOutputContent(p, props, cleaned, fg, previewLimit)
	})
}

func renderToolOutputContent(p components.Palette, props ToolCallRowProps, cleaned string, fg style.Color, previewLimit int) {
	isLong := len([]rune(cleaned)) > previewLimit
	shown := cleaned
	if isLong && !props.OutputExpanded {
		shown = TruncateRunes(cleaned, previewLimit)
	}
	if props.HasWorkspace && props.OnOpenFile != nil {
		renderOutputLocationChips(p, props.Seq, cleaned, props.OnOpenFile)
	}
	myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Start), style.Gap(6)).Children(func() {
		myui.Text(shown).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Mono), style.FontSize(11.5), style.FixedLineHeight(17), style.TextColor(fg)).Selectable()
		copyIcon, copyTone := "copy", components.CompactToneDefault
		if props.OutputCopied {
			copyIcon, copyTone = "check", components.CompactToneAccent
		}
		components.CompactIconButton(copyIcon, locales.ChatCopy(), copyTone, p).
			Label(fmt.Sprintf("chat-tool-out-copy-%d", props.Seq)).
			OnClick(func() {
				if props.OnCopyOutput != nil {
					props.OnCopyOutput(cleaned)
				} else if props.OnCopyText != nil {
					props.OnCopyText(cleaned)
				}
			})
	})
	if isLong && props.OnToggleOutput != nil {
		lbl := pickLoc(props.Zh, "展开全部输出", "Show full output")
		if props.OutputExpanded {
			lbl = pickLoc(props.Zh, "收起", "Show less")
		}
		myui.ButtonBase().
			Label(fmt.Sprintf("chat-tool-out-expand-%d", props.Seq)).
			Style(style.Padding(2, 4, 0, 0), style.Cursor(style.CursorPointer), style.Align(style.Start)).
			OnClick(props.OnToggleOutput).
			Children(func() {
				myui.Text(lbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.FontWeight(500), style.TextColor(p.Accent))
			})
	}
}

func renderOutputLocationChips(p components.Palette, seq int64, cleaned string, onOpenFile func(string)) {
	locs := ExtractOutputFileLocations(cleaned, 6)
	if len(locs) == 0 {
		return
	}
	myui.Row().
		Label(fmt.Sprintf("chat-tool-locs-%d", seq)).
		Style(style.Wrap(true), style.Align(style.Center), style.Gap(5)).
		Children(func() {
			for idx, loc := range locs {
				l := loc
				myui.ButtonBase().
					Label(fmt.Sprintf("chat-tool-loc-%d-%d", seq, idx)).
					Tooltip(fmt.Sprintf("%s:%d", l.Path, l.Line)).
					Style(style.Direction(style.Horizontal), style.Height(22), style.PaddingX(7), style.Gap(4), style.Align(style.Center), style.Radius(5), style.Background(p.Page), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
					OnClick(func() {
						target := l.Path
						if l.Line > 0 {
							target = fmt.Sprintf("%s:%d", target, l.Line)
						}
						onOpenFile(target)
					}).
					Children(func() {
						components.FileIcon(l.Path, false, false, 11.5, p)
						myui.Text(l.Label).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Ink), style.SingleLine(true))
					})
			}
		})
}

func renderInlineTodoPreview(p components.Palette, pv ToolPreviewData, zh bool) {
	if pv.TodoTotal > 0 {
		pct := float32(pv.TodoDone) * 100 / float32(pv.TodoTotal)
		myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(8)).Children(func() {
			myui.Box().Style(style.Grow(1), style.Height(4), style.Radius(2), style.Background(p.Side), style.Overflow(style.Clip)).Children(func() {
				myui.Box().Style(style.Width(style.Percent(pct)), style.Height(4), style.Radius(2), style.Background(p.Accent))
			})
			lbl := pickLoc(zh, fmt.Sprintf("已完成 %d/%d", pv.TodoDone, pv.TodoTotal), fmt.Sprintf("%d/%d done", pv.TodoDone, pv.TodoTotal))
			myui.Text(lbl).Style(style.Font(components.DefaultTypography.Sans), style.FontSize(11), style.TextColor(p.Muted), style.SingleLine(true))
		})
	}
	myui.Column().Style(style.Width(style.Percent(100)), style.Gap(4)).Children(func() {
		for _, item := range pv.TodoItems {
			st := strings.ToLower(strings.TrimSpace(item.Status))
			textCol, weight := p.Muted, 400
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Gap(7)).Children(func() {
				switch st {
				case "done", "completed":
					components.Icon("ticked", 12, p.OkInk)
				case "in_progress", "working", "running":
					components.Icon("partly", 12, p.Water)
					textCol, weight = p.Ink, 500
				case "failed", "error":
					components.Icon("warn", 12, p.Berry)
					textCol = p.Berry
				default:
					components.Icon("wait", 12, p.Faint)
				}
				myui.Text(item.Title).Style(style.Grow(1), style.MinWidth(0), style.Font(components.DefaultTypography.Sans), style.FontSize(12), style.FontWeight(weight), style.TextColor(textCol))
			})
		}
	})
}

func renderStructuredToolParams(p components.Palette, props ToolCallRowProps, params []ToolParamKV) {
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
	if len(shortParams) > 0 {
		myui.Row().Style(style.Wrap(true), style.Align(style.Center), style.Gap(6)).Children(func() {
			for _, kv := range shortParams {
				item := kv
				if (item.IsPath && props.HasWorkspace && props.OnOpenFile != nil) || item.IsURL {
					myui.ButtonBase().
						Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(4), style.Padding(2, 7, 2, 7), style.Radius(5), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line), style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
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
						Children(func() {
							myui.Text(item.Key+":").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
							myui.Text(TruncateRunes(item.Value, 48)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Ink), style.Underline(true), style.SingleLine(true))
						})
				} else {
					myui.Row().
						Style(style.Align(style.Center), style.Gap(4), style.Padding(2, 7, 2, 7), style.Radius(5), style.Background(p.Side), style.BorderWidth(1), style.BorderColor(p.Line)).
						Children(func() {
							myui.Text(item.Key+":").Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
							myui.Text(TruncateRunes(item.Value, 48)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.TextColor(p.Ink), style.SingleLine(true))
						})
				}
			}
		})
	}
	for _, kv := range longParams {
		myui.Column().Style(style.Width(style.Percent(100)), style.Gap(3)).Children(func() {
			myui.Text(kv.Key).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(10.5), style.FontWeight(500), style.TextColor(p.Faint))
			myui.Box().Style(style.Width(style.Percent(100)), style.Padding(6, 8, 6, 8), style.Radius(6), style.Background(p.Side)).Children(func() {
				myui.Text(TruncateRunes(kv.Value, 420)).Style(style.Font(components.DefaultTypography.Mono), style.FontSize(11), style.FixedLineHeight(16.5), style.TextColor(p.Ink)).Selectable()
			})
		})
	}
}
