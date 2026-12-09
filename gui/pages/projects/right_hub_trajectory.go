package projects

import (
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

func renderCompanionTrajectoryMinimap(p components.Palette, s *shell.Shell, pg *Page, repo *RepoEntry) {
	pg.mu.Lock()
	var sid string
	if sw := repo.Layout.ActiveSessionPtr(); sw != nil {
		sid = sw.SessionID()
	}
	events := append([]protocol.SessionEvent(nil), pg.SessionEvents[sid]...)
	pg.mu.Unlock()

	editedFiles := ExtractHudEditedFiles(events)

	myui.Column().
		Label("projects-companion-history").
		Style(style.Padding(12), style.Gap(10), style.Width(style.Percent(100))).
		Children(func() {
			if len(editedFiles) > 0 {
				myui.Column().Style(style.Gap(4)).Children(func() {
					myui.Textf("%s (%d)", locales.ProjectsEditedFiles(), len(editedFiles)).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
					)
					for _, fp := range editedFiles {
						item := fp
						myui.ButtonBase().
							Label("traj-file-"+sanitizeProjectSlug(filepath.Base(item.Path))).
							Style(
								style.Direction(style.Horizontal),
								style.Width(style.Percent(100)),
								style.Height(26),
								style.PaddingX(8),
								style.Gap(6),
								style.Align(style.Center),
								style.Radius(6),
								style.Background(p.Elevated),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								pg.openFileInPrimarySource(s, repo, item.Path)
							}).
							Children(func() {
								components.Icon("file", 12, p.Accent)
								myui.Text(item.Path).Style(
									style.Grow(1),
									style.MinWidth(0),
									style.Font(components.DefaultTypography.Mono),
									style.FontSize(11.5),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
								if item.Added > 0 || item.Removed > 0 {
									myui.Textf("+%d -%d", item.Added, item.Removed).Style(
										style.Font(components.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
							})
					}
				})
			}

			myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					components.CompactIconButton("back", locales.CommonFiles(), components.CompactToneDefault, p).
						Label("trajectory-back-files").
						OnClick(func() {
							pg.switchRightHubTab(s, RightTabFiles, false)
						})
					myui.Text(locales.ProjectsExecutionTrajectory()).Style(
						style.Font(components.DefaultTypography.Sans),
						style.FontSize(12),
						style.FontWeight(500),
						style.TextColor(p.Ink),
					)
				})
				if sid != "" {
					components.IconButton("refresh", locales.ProjectsRefreshTrajectory(), false, p).OnClick(func() {
						pg.loadSessionEventsRPC(s, sid)
						pg.bumpDomains(s, DomainRightHub|DomainFeed)
					})
				}
			})
			if len(events) == 0 {
				myui.Text(locales.ProjectsNoPersistedTrajectoryEvents()).Style(
					style.Font(components.DefaultTypography.Sans),
					style.FontSize(12),
					style.TextColor(p.Faint),
					style.Padding(6),
				)
				return
			}
			stepDurations := ComputeStepDurations(events)
			zh := s != nil && s.Locale == protocol.LocaleZh
			for _, ev := range events {
				cur := ev
				if cur.Type == protocol.SessionEventTypeLlmUsage || cur.Type == protocol.SessionEventTypeRunStart || cur.Type == protocol.SessionEventTypeRunEnd {
					continue
				}
				dotCol := p.Leaf
				if cur.IsFailure() || (cur.Ok != nil && !*cur.Ok) {
					dotCol = p.Berry
				} else if cur.Type == protocol.SessionEventTypePermissionRequest || cur.Type == protocol.SessionEventTypeInteractionRequest {
					dotCol = p.Wheat
				} else if cur.Type == protocol.SessionEventTypeAssistantThinking {
					dotCol = p.Muted
				} else if cur.Type == protocol.SessionEventTypeToolCall && cur.Ok == nil {
					dotCol = p.Water
				}
				title := string(cur.Type)
				detail := cur.Summary()
				var pv ToolPreviewData
				isTool := cur.Type == protocol.SessionEventTypeToolCall
				switch cur.Type {
				case protocol.SessionEventTypeUserMessage:
					if zh {
						title = "用户消息"
					} else {
						title = "User"
					}
				case protocol.SessionEventTypeAssistantMessage:
					if zh {
						title = "回复"
					} else {
						title = "Assistant"
					}
				case protocol.SessionEventTypeAssistantThinking:
					if zh {
						title = "深度思考"
					} else {
						title = "Thinking"
					}
				case protocol.SessionEventTypeToolCall:
					pv = BuildToolPreview(cur)
					verb := ToolOperationVerb(cur, pv, zh)
					if verb != "" {
						title = verb
					} else {
						title = pv.ToolName
					}
					detail = pv.Title
				}
				dur := FormatChatDurationLocale(stepDurations[cur.Seq], zh)
				myui.Column().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(7, 10, 7, 10),
						style.Gap(4),
						style.Radius(8),
						style.Background(p.Elevated),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Gap(6)).Children(func() {
							myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Grow(1), style.MinWidth(0)).Children(func() {
								components.StatusDot(6, dotCol)
								myui.Text(title).Style(
									style.Font(components.DefaultTypography.Sans),
									style.FontSize(11.5),
									style.FontWeight(500),
									style.TextColor(p.Ink),
									style.SingleLine(true),
								)
							})
							myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
								if isTool {
									renderToolHeaderChips(p, pv, zh)
								}
								if dur != "" {
									myui.Text(dur).Style(
										style.Font(components.DefaultTypography.Sans),
										style.FontSize(10.5),
										style.TextColor(p.Faint),
										style.SingleLine(true),
									)
								}
							})
						})
						if txt := strings.TrimSpace(detail); txt != "" {
							fam := components.DefaultTypography.Sans
							if isTool && (pv.Kind == ToolPreviewRead || pv.Kind == ToolPreviewEdit || pv.Kind == ToolPreviewSearch || (pv.Kind == ToolPreviewBash && pv.Description == "")) {
								fam = components.DefaultTypography.Mono
							}
							myui.Text(projectsTruncateRunes(txt, 96)).Style(
								style.Font(fam),
								style.FontSize(11.5),
								style.TextColor(p.Muted),
							)
						}
					})
			}
		})
}
