package chat

import (
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/pkg/sessionmodel"
)

func resolveCrewExpandedSignal(props SubagentCrewCardProps) *myui.Signal[string] {
	if props.ExpandedSig != nil {
		return props.ExpandedSig
	}
	initID := ""
	for _, m := range props.Members {
		if strings.TrimSpace(m.Summary) != "" {
			initID = m.ID
			break
		}
	}
	return myui.NewSignal(initID)
}

func countCrewStatuses(members []CrewMemberItem) (running, done int) {
	for _, m := range members {
		switch m.Status {
		case sessionmodel.CrewStatusRunning:
			running++
		case sessionmodel.CrewStatusDone:
			done++
		}
	}
	return running, done
}

func renderCrewCardHeader(p design.Palette, props SubagentCrewCardProps, id, title string, runningCount, doneCount int) {
	myui.Row().
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10, 14, 10, 14),
			style.Gap(8),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.Icon("agents", 14, p.Accent)
			design.Ellipsis(title, design.RoleHeading, p, style.Grow(1), style.MinWidth(0))
			if runningCount > 0 {
				design.Tag(fmt.Sprintf(design.PickLocale(props.Zh, "%d 运行中", "%d running"), runningCount), design.TagToneInfo, p)
			}
			design.CountPill(fmt.Sprintf("%d/%d", doneCount, len(props.Members)), runningCount > 0, p)
			if props.MaxConcurrent > 0 {
				design.Tag(fmt.Sprintf("max %d", props.MaxConcurrent), design.TagToneNeutral, p)
			}
			if props.OnCollapse != nil {
				design.CompactIconButton("collapse", design.PickLocale(props.Zh, "收起编队面板", "Collapse crew panel"), design.CompactToneDefault, p).
					Label("oar-crew-collapse-" + id).
					OnClick(props.OnCollapse)
			}
		})
}

func renderCrewMemberEntry(
	p design.Palette,
	props SubagentCrewCardProps,
	expandedSig *myui.Signal[string],
	idx int,
	m CrewMemberItem,
	expandedID string,
) {
	memberID := m.ID
	if memberID == "" {
		memberID = fmt.Sprintf("m-%d", idx)
	}
	isExpanded := expandedID == memberID
	isRunning := m.Status == sessionmodel.CrewStatusRunning
	if idx > 0 {
		design.Divider(p)
	}
	myui.Column().Style(style.Width(style.Percent(100))).Children(func() {
		myui.Row().
			Style(
				style.Width(style.Percent(100)),
				style.Padding(9, 14, 9, 14),
				style.Gap(8),
				style.Align(style.Center),
			).
			Children(func() {
				renderCrewMemberIdentityButton(p, props, expandedSig, memberID, m)
				renderCrewMemberStatusAndActions(p, props, memberID, m, isRunning)
			})
		if isExpanded && (strings.TrimSpace(m.Summary) != "" || strings.TrimSpace(m.Model) != "") {
			renderCrewMemberReport(p, memberID, m)
		}
	})
}

func renderCrewMemberIdentityButton(
	p design.Palette,
	props SubagentCrewCardProps,
	expandedSig *myui.Signal[string],
	memberID string,
	m CrewMemberItem,
) {
	tierLbl, tierTone := crewAttributionBadge(m.Attribution)
	displayName := strings.TrimSpace(m.Name)
	if displayName == "" {
		displayName = memberID
	}
	myui.ButtonBase().
		Label("oar-crew-member-"+memberID).
		Style(
			style.Direction(style.Horizontal),
			style.Grow(1),
			style.MinWidth(0),
			style.Gap(8),
			style.Align(style.Center),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			if expandedSig.Peek() == memberID {
				expandedSig.Set("")
			} else {
				expandedSig.Set(memberID)
			}
			if props.OnInspect != nil {
				props.OnInspect(memberID)
			}
		}).
		Children(func() {
			design.EngineLogo(m.Runtime, 16, p)
			design.Ellipsis(displayName, design.RoleBody, p, style.FontWeight(design.FontWeightSemibold), style.MinWidth(0))
			if role := strings.TrimSpace(m.Role); role != "" {
				design.Ellipsis(role, design.RoleCaption, p, style.TextColor(p.Muted), style.MinWidth(0))
			}
			if m.Attribution != "" {
				design.Tag(tierLbl, tierTone, p)
			}
			if m.Depth > 1 {
				design.Tag(fmt.Sprintf("d%d", m.Depth), design.TagToneNeutral, p)
			}
		})
}

func renderCrewMemberStatusAndActions(
	p design.Palette,
	props SubagentCrewCardProps,
	memberID string,
	m CrewMemberItem,
	isRunning bool,
) {
	dotCol, statusLbl := crewStatusVisual(p, m.Status, props.Zh)
	if m.Tokens > 0 {
		myui.Text(design.FormatCompactTokens(m.Tokens)).
			Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Muted), style.NoShrink(true), style.SingleLine(true))
	}
	myui.Row().Style(style.Align(style.Center), style.Gap(5), style.NoShrink(true)).Children(func() {
		design.StatusDot(6, dotCol)
		design.Text(statusLbl, design.RoleCaption, p, style.TextColor(p.Muted), style.SingleLine(true))
	})
	canMessage := m.Status != sessionmodel.CrewStatusStopped
	if canMessage && props.OnSteer != nil {
		steerTip := design.PickLocale(props.Zh, "继续追问该队友 (Follow-up)", "Send follow-up to subagent")
		if isRunning {
			steerTip = design.PickLocale(props.Zh, "追加引导 (Steer)", "Steer subagent")
		}
		design.CompactIconButton("send", steerTip, design.CompactToneDefault, p).
			Label("oar-crew-steer-" + memberID).
			OnClick(func() { props.OnSteer(memberID) })
	}
	if isRunning && props.OnStop != nil {
		design.CompactIconButton("stop", design.PickLocale(props.Zh, "终止任务", "Stop subagent"), design.CompactToneDanger, p).
			Label("oar-crew-stop-" + memberID).
			OnClick(func() { props.OnStop(memberID) })
	}
}

func renderCrewMemberReport(p design.Palette, memberID string, m CrewMemberItem) {
	myui.Column().
		Label("oar-crew-report-"+memberID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(0, 14, 10, 38),
			style.Gap(4),
		).
		Children(func() {
			meta := formatCrewMemberMeta(m)
			if meta != "" {
				design.Text(meta, design.RoleCode, p, style.TextColor(p.Muted), style.SingleLine(true))
			}
			if sum := strings.TrimSpace(m.Summary); sum != "" {
				myui.Box().
					Style(
						style.Width(style.Percent(100)),
						style.Padding(7, 10, 7, 10),
						style.Radius(design.DefaultRadii.MD),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						design.Text(TruncateRunes(sum, 320), design.RoleBody, p, style.TextColor(p.Ink), style.Wrap(true))
					})
			}
		})
}

func formatCrewMemberMeta(m CrewMemberItem) string {
	meta := strings.TrimSpace(m.Model)
	dur := FormatDuration(m.DurationMs)
	if dur == "" {
		return meta
	}
	if meta == "" {
		return dur
	}
	return meta + " · " + dur
}

type inventoryTabSpec struct {
	id    string
	icon  string
	label string
	count int
}

func renderInventoryHeaderBar(
	p design.Palette,
	props RuntimeInventoryCardProps,
	rtID string,
	tabs []inventoryTabSpec,
	tabSig *myui.Signal[string],
	activeTab string,
	cat RuntimeInventoryCatalog,
) {
	myui.Row().
		Style(
			style.Width(style.Percent(100)),
			style.Padding(9, 12, 9, 12),
			style.Gap(6),
			style.Align(style.Center),
			style.Wrap(true),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			for _, tb := range tabs {
				renderInventoryTabButton(p, rtID, tb, tabSig, tb.id == activeTab)
			}
			myui.Box().Style(style.Grow(1))
			if v := strings.TrimSpace(cat.View); v != "" {
				tone := design.TagToneNeutral
				if v == "full" || v == "discovered" {
					tone = design.TagToneOk
				}
				design.Tag(v, tone, p)
			}
			if cat.Partial {
				design.Tag(design.PickLocale(props.Zh, "部分读取", "partial"), design.TagToneWarn, p)
			}
			if props.OnRefresh != nil {
				design.CompactIconButton("refresh", design.PickLocale(props.Zh, "重新扫描资产", "Rescan inventory"), design.CompactToneDefault, p).
					Label("oar-inventory-refresh-" + rtID).
					OnClick(props.OnRefresh)
			}
		})
}

func renderInventoryTabButton(
	p design.Palette,
	rtID string,
	tb inventoryTabSpec,
	tabSig *myui.Signal[string],
	isActive bool,
) {
	bg, border, fg := style.Transparent, style.Transparent, p.Muted
	if isActive {
		bg, border, fg = p.Elevated, p.Line, p.Ink
	}
	myui.ButtonBase().
		Label(fmt.Sprintf("oar-inventory-tab-%s-%s", rtID, tb.id)).
		AccessSelected(isActive).
		Style(
			style.Direction(style.Horizontal),
			style.Height(26),
			style.PaddingX(9),
			style.Gap(5),
			style.Align(style.Center),
			style.Radius(design.DefaultRadii.MD),
			style.Background(bg),
			style.BorderWidth(1),
			style.BorderColor(border),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() { tabSig.Set(tb.id) }).
		Children(func() {
			design.Icon(tb.icon, 11.5, fg)
			design.Text(tb.label, design.RoleCaption, p, style.TextColor(fg), style.SingleLine(true))
			myui.Textf("%d", tb.count).Style(design.FontMono(), style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
		})
}

func renderInventoryTabBody(
	p design.Palette,
	props RuntimeInventoryCardProps,
	rtID, activeTab string,
	cat RuntimeInventoryCatalog,
) {
	switch cat.Status {
	case "loading":
		myui.Box().Style(style.Padding(16)).Children(func() {
			design.Text(design.PickLocale(props.Zh, "正在扫描本地资产目录...", "Scanning native runtime inventory..."), design.RoleMuted, p)
		})
		return
	case "unsupported", "unavailable":
		msg := strings.TrimSpace(cat.Reason)
		if msg == "" {
			msg = design.PickLocale(props.Zh, "该引擎暂不暴露独立静态目录扫描", "This runtime does not expose static zero-turn discovery for this category")
		}
		myui.Row().Style(style.Width(style.Percent(100)), style.Padding(14, 16, 14, 16), style.Gap(8), style.Align(style.Center)).Children(func() {
			design.Icon("info", 13, p.Faint)
			design.Text(TruncateRunes(msg, 220), design.RoleMuted, p, style.Grow(1), style.MinWidth(0), style.Wrap(true))
		})
		return
	}
	if len(cat.Items) == 0 {
		myui.Box().Style(style.Padding(14, 16, 14, 16)).Children(func() {
			design.Text(design.PickLocale(props.Zh, "未在项目或用户目录发现条目", "No entries discovered in project or user scope"), design.RoleMuted, p)
		})
		return
	}
	limit := min(len(cat.Items), 12)
	for idx := range limit {
		renderInventoryItemRow(p, props, rtID, activeTab, idx, cat.Items[idx])
	}
	if len(cat.Items) > limit {
		design.Divider(p)
		myui.Box().Style(style.Padding(8, 14, 8, 14)).Children(func() {
			myui.Textf(design.PickLocale(props.Zh, "其余 %d 项已折叠", "+%d more entries"), len(cat.Items)-limit).
				Style(design.FontMono(), style.FontSize(11), style.TextColor(p.Muted))
		})
	}
}

func renderInventoryItemRow(
	p design.Palette,
	props RuntimeInventoryCardProps,
	rtID, activeTab string,
	idx int,
	it RuntimeInventoryItem,
) {
	if idx > 0 {
		design.Divider(p)
	}
	row := myui.Row().
		Label(fmt.Sprintf("oar-inventory-item-%s-%s-%d", rtID, activeTab, idx)).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(9, 14, 9, 14),
			style.Gap(8),
			style.Align(style.Center),
		)
	if props.OnSelectItem != nil {
		row.Style(style.Cursor(style.CursorPointer), style.Hover(style.Background(p.Hover))).
			OnClick(func() { props.OnSelectItem(activeTab, it) })
	}
	row.Children(func() {
		if it.Enabled != nil {
			dotCol := p.Leaf
			if !*it.Enabled {
				dotCol = p.Faint
			}
			design.StatusDot(6, dotCol)
		}
		renderInventoryItemDetails(p, activeTab, it)
	})
}

func renderInventoryItemDetails(p design.Palette, activeTab string, it RuntimeInventoryItem) {
	myui.Column().Style(style.Grow(1), style.MinWidth(0), style.Gap(2)).Children(func() {
		myui.Row().Style(style.Align(style.Center), style.Gap(6), style.Width(style.Percent(100))).Children(func() {
			name := it.Name
			if activeTab == "commands" && !strings.HasPrefix(name, "/") {
				name = "/" + name
			}
			design.Ellipsis(name, design.RoleCode, p, style.FontWeight(design.FontWeightSemibold), style.MinWidth(0))
			if b := strings.TrimSpace(it.Badge); b != "" {
				design.Tag(TruncateRunes(b, 20), design.TagToneNeutral, p)
			}
			if sc := strings.TrimSpace(it.Scope); sc != "" {
				scTone := design.TagToneNeutral
				if sc == "project" {
					scTone = design.TagToneInfo
				}
				design.Tag(sc, scTone, p)
			}
		})
		sub := strings.TrimSpace(it.Description)
		if sub == "" {
			sub = strings.TrimSpace(it.Path)
		}
		if sub != "" {
			design.Ellipsis(sub, design.RoleCaption, p, style.TextColor(p.Muted), style.Width(style.Percent(100)))
		}
	})
}
