package chat

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

// SessionHistoryItem represents one conversation session row in SessionHistory.
type SessionHistoryItem struct {
	ID              string
	Title           string
	Preview         string
	Branch          string
	UpdatedAtMs     int64
	RelativeTime    string // optional preformatted relative time; computed from UpdatedAtMs if empty
	Working         bool
	PendingApproval int
	Active          bool
	Archived        bool
}

// SessionHistoryProps configures the Agentic session history list.
type SessionHistoryProps struct {
	Items     []SessionHistoryItem
	ActiveID  string
	SearchSig *myui.Signal[string]
	NowMs     int64 // optional reference timestamp for Today/Earlier grouping and relative time
	Zh        bool
	OnSelect  func(id string)
	OnRename  func(id string)
	OnArchive func(id string)
	OnNew     func()
}

var (
	sessionHistoryRoot = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Gap(8),
	)
	sessionHistoryHeader = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.Align(style.Center),
		style.Gap(6),
	)
	sessionSearchBox = style.Of(
		style.Direction(style.Horizontal),
		style.Grow(1),
		style.MinWidth(0),
		style.Height(28),
		style.Padding(0, 8, 0, 8),
		style.Gap(6),
		style.Align(style.Center),
		style.Radius(7),
		style.BorderWidth(1),
	)
	sessionSearchInput = style.Of(
		agentLabelAttrs,
		style.Grow(1),
		style.MinWidth(0),
		style.MinHeight(0),
		style.Height(22),
		style.Padding(0),
		style.BorderWidth(0),
		style.Background(style.Transparent),
	)
	sessionGroupHeader = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.Align(style.Center),
		style.Justify(style.SpaceBetween),
		style.Padding(4, 6, 2, 6),
	)
	sessionRowBase = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(7, 8, 7, 8),
		style.Gap(8),
		style.Align(style.Center),
		style.Radius(8),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
	)
	sessionLeadBox = style.Of(
		style.Width(14),
		style.Height(14),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.NoShrink(true),
	)
	sessionPendingBadge = style.Of(
		style.Direction(style.Horizontal),
		style.Height(18),
		style.Padding(0, 5, 0, 5),
		style.Gap(3),
		style.Align(style.Center),
		style.Radius(design.DefaultRadii.Full),
		style.NoShrink(true),
	)
	sessionActionsHidden = style.Of(
		style.Direction(style.Horizontal),
		style.Align(style.Center),
		style.Gap(2),
		style.NoShrink(true),
		style.Opacity(0),
		style.GroupHover(style.Opacity(1)),
		style.FocusWithin(style.Opacity(1)),
	)
	sessionEmptyBox = style.Of(
		style.Width(style.Percent(100)),
		style.Padding(20, 12, 20, 12),
		style.Align(style.Center),
		style.Justify(style.Center),
		style.Gap(4),
	)
)

// SessionHistory renders a searchable Agentic session history list with Today/Earlier grouping,
// pulsing p.Water working dots, pending-approval badges, relative timestamps, and hover quick actions.
func SessionHistory(p design.Palette, props SessionHistoryProps) myui.Element {
	searchSig := props.SearchSig
	if searchSig == nil {
		searchSig = myui.NewSignal("")
	}
	nowMs := props.NowMs
	if nowMs <= 0 {
		nowMs = time.Now().UnixMilli()
	}

	return myui.Column().
		Label("chat-session-history").
		BaseStyle(sessionHistoryRoot).
		Children(func() {
			// Search bar + optional New Session action
			myui.Row().BaseStyle(sessionHistoryHeader).Children(func() {
				myui.Row().
					BaseStyle(sessionSearchBox, style.Background(p.Page), style.BorderColor(p.Line), style.FocusWithin(style.BorderColor(p.Focus))).
					Children(func() {
						design.Icon("search", 12, p.Faint)
						inp := design.BareInput(searchSig, p)
						inp.Placeholder(design.PickLocale(props.Zh, "搜索会话…", "Search sessions…"))
						inp.Label("chat-session-search").Style(sessionSearchInput, style.TextColor(p.Ink))
						myui.Show(func() bool { return strings.TrimSpace(searchSig.Get()) != "" }, func() {
							design.CompactIconButton("close", design.PickLocale(props.Zh, "清空搜索", "Clear search"), design.CompactToneDefault, p).
								Label("chat-session-search-clear").
								OnClick(func() { searchSig.Set("") })
						})
					})
				if props.OnNew != nil {
					design.CompactIconButton("edit", design.PickLocale(props.Zh, "新建会话", "New session"), design.CompactToneDefault, p).
						Label("chat-session-new").
						OnClick(props.OnNew)
				}
			})

			// Reactive filtered and grouped session list
			myui.Column().
				Label("chat-session-list").
				Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(4)).
				Children(func() {
					myui.Dynamic(func() {
						q := strings.ToLower(strings.TrimSpace(searchSig.Get()))
						today, earlier := partitionSessionHistory(props.Items, q, nowMs)
						if len(today) == 0 && len(earlier) == 0 {
							emptyMsg := design.PickLocale(props.Zh, "暂无会话记录", "No sessions yet")
							if q != "" {
								emptyMsg = design.PickLocale(props.Zh, "未找到匹配的会话", "No matching sessions")
							}
							myui.Column().Label("chat-session-empty").BaseStyle(sessionEmptyBox).Children(func() {
								design.Icon("chat", 16, p.Faint)
								design.Text(emptyMsg, design.RoleMuted, p)
							})
							return
						}
						if len(today) > 0 {
							renderSessionGroup(p, "today", design.PickLocale(props.Zh, "今天", "Today"), today, nowMs, props)
						}
						if len(earlier) > 0 {
							renderSessionGroup(p, "earlier", design.PickLocale(props.Zh, "更早", "Earlier"), earlier, nowMs, props)
						}
					})
				})
		})
}

func renderSessionGroup(p design.Palette, key, heading string, items []SessionHistoryItem, nowMs int64, props SessionHistoryProps) {
	myui.Column().
		Label("chat-session-group-"+key).
		Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(2)).
		Children(func() {
			myui.Row().BaseStyle(sessionGroupHeader).Children(func() {
				agentCaption(heading, p.Faint)
				agentMono(strconv.Itoa(len(items)), p.Faint)
			})
			for _, item := range items {
				renderSessionRow(p, item, nowMs, props)
			}
		})
}

func renderSessionRow(p design.Palette, item SessionHistoryItem, nowMs int64, props SessionHistoryProps) {
	cur := item
	isActive := cur.Active || (props.ActiveID != "" && props.ActiveID == cur.ID)
	bg, borderCol := style.Transparent, style.Transparent
	if isActive {
		bg, borderCol = p.Selected, p.Line
	}
	relTime := strings.TrimSpace(cur.RelativeTime)
	if relTime == "" && cur.UpdatedAtMs > 0 {
		relTime = formatSessionRelativeTime(cur.UpdatedAtMs, nowMs, props.Zh)
	}
	title := strings.TrimSpace(cur.Title)
	if title == "" {
		title = design.PickLocale(props.Zh, "未命名会话", "Untitled session")
	}

	row := myui.Row().
		Group().
		Label("chat-session-item-"+cur.ID).
		BaseStyle(
			sessionRowBase,
			style.Background(bg),
			style.BorderColor(borderCol),
			style.Hover(style.Background(p.Hover), style.BorderColor(p.Line)),
		)
	if props.OnSelect != nil {
		row.OnClick(func() { props.OnSelect(cur.ID) })
	}
	row.Children(func() {
		// Lead status indicator: pulsing p.Water working dot or calm chat icon
		if cur.Working {
			sessionWorkingDot(p)
		} else {
			iconCol := p.Faint
			if isActive {
				iconCol = p.Accent
			}
			myui.Box().BaseStyle(sessionLeadBox).Children(func() {
				design.Icon("chat", 12, iconCol)
			})
		}

		// Title + preview/branch metadata
		myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
				titleCol := p.Ink
				if cur.Archived {
					titleCol = p.Muted
				}
				design.Ellipsis(title, design.RoleMuted, p, style.TextColor(titleCol), style.FontWeight(design.FontWeightMedium), style.Grow(1), style.MinWidth(0))
				if cur.PendingApproval > 0 {
					myui.Row().
						Label("chat-session-pending-"+cur.ID).
						Tooltip(design.PickLocale(props.Zh, "待审批操作", "Pending approvals")).
						BaseStyle(sessionPendingBadge, style.Background(p.WarnSoft)).
						Children(func() {
							design.Icon("lock", 9.5, p.WarnInk)
							myui.Textf("%d", cur.PendingApproval).Style(agentMonoAttrs, style.TextColor(p.WarnInk))
						})
				}
			})
			if cur.Preview != "" || cur.Branch != "" || relTime != "" {
				myui.Row().Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Align(style.Center), style.Gap(6)).Children(func() {
					if cur.Preview != "" {
						design.Ellipsis(cur.Preview, design.RoleCaption, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0))
					} else if cur.Branch != "" {
						myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(3)).Children(func() {
							design.Icon("branch", 10, p.Faint)
							design.Ellipsis(cur.Branch, design.RoleCaption, p, style.TextColor(p.Faint), style.Grow(1), style.MinWidth(0))
						})
					} else {
						agentSpacer()
					}
					if relTime != "" {
						agentMono(relTime, p.Faint)
					}
				})
			}
		})

		// Zero-shift hover quick actions (rename / archive)
		if props.OnRename != nil || props.OnArchive != nil {
			myui.Row().
				Label("chat-session-actions-" + cur.ID).
				BaseStyle(sessionActionsHidden).
				Children(func() {
					if props.OnRename != nil {
						design.CompactIconButton("edit", design.PickLocale(props.Zh, "重命名", "Rename"), design.CompactToneDefault, p).
							Label("chat-session-rename-" + cur.ID).
							OnClick(func() { props.OnRename(cur.ID) })
					}
					if props.OnArchive != nil {
						design.CompactIconButton("archive", design.PickLocale(props.Zh, "归档", "Archive"), design.CompactToneDefault, p).
							Label("chat-session-archive-" + cur.ID).
							OnClick(func() { props.OnArchive(cur.ID) })
					}
				})
		}
	})
}

func sessionWorkingDot(p design.Palette) myui.Element {
	return myui.Box().BaseStyle(sessionLeadBox).Draw(func(pt *myui.Painter, r myui.Rect) {
		cx, cy := r.X+r.W*0.5, r.Y+r.H*0.5
		pulse := float32(0.6)
		if ph := agentPhase(pt, 1200*time.Millisecond); ph > 0 {
			pulse = float32(0.5 + 0.5*math.Sin(ph*2*math.Pi))
		}
		var halo myui.Path
		halo.Circle(cx, cy, 5.8)
		pt.FillPath(&halo, p.Water.Alpha(0.14+0.20*pulse))
		var core myui.Path
		core.Circle(cx, cy, 3.0)
		pt.FillPath(&core, p.Water)
	})
}

func partitionSessionHistory(items []SessionHistoryItem, query string, nowMs int64) (today, earlier []SessionHistoryItem) {
	now := time.UnixMilli(nowMs)
	startOfToday := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).UnixMilli()
	for _, it := range items {
		if query != "" {
			hay := strings.ToLower(it.Title + " " + it.Preview + " " + it.Branch)
			if !strings.Contains(hay, query) {
				continue
			}
		}
		if it.UpdatedAtMs >= startOfToday || (it.UpdatedAtMs == 0 && it.Working) {
			today = append(today, it)
		} else {
			earlier = append(earlier, it)
		}
	}
	return today, earlier
}

func formatSessionRelativeTime(updatedMs, nowMs int64, zh bool) string {
	diffMs := nowMs - updatedMs
	if diffMs < 60_000 {
		return design.PickLocale(zh, "刚刚", "now")
	}
	mins := diffMs / 60_000
	if mins < 60 {
		return design.PickLocale(zh, fmt.Sprintf("%d分钟前", mins), fmt.Sprintf("%dm", mins))
	}
	hours := mins / 60
	if hours < 24 {
		return design.PickLocale(zh, fmt.Sprintf("%d小时前", hours), fmt.Sprintf("%dh", hours))
	}
	days := hours / 24
	if days < 7 {
		return design.PickLocale(zh, fmt.Sprintf("%d天前", days), fmt.Sprintf("%dd", days))
	}
	t := time.UnixMilli(updatedMs)
	if zh {
		return fmt.Sprintf("%d/%d", int(t.Month()), t.Day())
	}
	return t.Format("Jan 2")
}
