package ide

import (
	"fmt"
	"path/filepath"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// TerminalTabItem represents one open terminal session in TerminalTabStrip.
type TerminalTabItem struct {
	TermID string
	Title  string
}

// TerminalTabStripProps configures the open terminal tabs header bar.
type TerminalTabStripProps struct {
	Tabs         []TerminalTabItem
	ActiveTermID string
	OnSelectTab  func(termID string)
	OnCloseTab   func(termID string)
	OnNewTab     func()
}

// TerminalTabStrip renders a compact strip of open terminal tabs with close and new-tab actions.
func TerminalTabStrip(p design.Palette, props TerminalTabStripProps) {
	myui.Row().
		Label("projects-terminal-tabstrip").
		Style(
			style.Height(30),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.PaddingX(8),
			style.Gap(4),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			for _, tab := range props.Tabs {
				cur := tab
				isAct := cur.TermID == props.ActiveTermID
				bg := style.Transparent
				fg := p.Muted
				if isAct {
					bg = p.Page
					fg = p.Ink
				}
				slug := sanitizeSlug(cur.TermID)
				myui.Row().
					Style(
						style.Height(22),
						style.Padding(0, 4, 0, 7),
						style.Gap(4),
						style.Align(style.Center),
						style.Radius(5),
						style.Background(bg),
						style.NoShrink(true),
					).
					Children(func() {
						myui.ButtonBase().
							Label("open-terminal-tab-"+slug).
							Style(style.Direction(style.Horizontal), style.Align(style.Center), style.Gap(5), style.Cursor(style.CursorPointer)).
							OnClick(func() {
								if props.OnSelectTab != nil {
									props.OnSelectTab(cur.TermID)
								}
							}).
							Children(func() {
								design.Icon("terminal", 11.5, fg)
								design.Text(cur.Title, design.RoleMuted, p, style.TextColor(fg), style.SingleLine(true))
							})
						if props.OnCloseTab != nil {
							myui.ButtonBase().
								Label("close-terminal-tab-"+slug).
								Style(
									style.Width(14),
									style.Height(14),
									style.Align(style.Center),
									style.Justify(style.Center),
									style.Radius(3),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									props.OnCloseTab(cur.TermID)
								}).
								Children(func() {
									design.Icon("close", 9, p.Faint)
								})
						}
					})
			}
			if props.OnNewTab != nil {
				design.CompactIconButton("add", locales.CommonTerminal(), design.CompactToneDefault, p).
					Label("projects-terminal-new-tab").
					OnClick(props.OnNewTab)
			}
		})
}

// TerminalSearchBarProps configures the floating terminal search bar chrome.
type TerminalSearchBarProps struct {
	Query           *myui.Signal[string]
	ReadMatchStatus func(query string) (selected, total int)
	OnSubmit        func(query string)
	OnPrev          func()
	OnNext          func()
	OnClose         func()
}

// TerminalSearchBar renders the terminal find bar with live match counters and navigation controls.
func TerminalSearchBar(p design.Palette, props TerminalSearchBarProps) {
	if props.Query == nil {
		return
	}
	myui.Row().
		Label("projects-term-search-bar").
		Style(
			style.Width(style.Percent(100)),
			style.Align(style.Center),
			style.Gap(6),
			style.Padding(4, 6, 4, 6),
			style.Radius(6),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			inp := design.BareInput(props.Query, p)
			inp.Placeholder(locales.ProjectsSearchTerminal())
			inp.Label("projects-term-search-input")
			inp.Style(style.Grow(1), style.MinWidth(0), style.Height(22), style.FontSize(11.5))
			inp.OnSubmit(func() {
				if props.OnSubmit != nil {
					props.OnSubmit(props.Query.Peek())
				}
			})
			if props.ReadMatchStatus != nil {
				myui.Dynamic(func() {
					q := props.Query.Get()
					selected, total := props.ReadMatchStatus(q)
					if total > 0 {
						myui.Textf("%d/%d", selected, total).Style(
							design.FontMono(),
							style.FontSize(11),
							style.TextColor(p.Muted),
							style.SingleLine(true),
						)
					}
				})
			}
			design.CompactIconButton("moveUp", "Previous match", design.CompactToneDefault, p).
				Label("projects-term-search-prev").
				OnClick(func() {
					if props.OnPrev != nil {
						props.OnPrev()
					}
				})
			design.CompactIconButton("moveDown", "Next match", design.CompactToneDefault, p).
				Label("projects-term-search-next").
				OnClick(func() {
					if props.OnNext != nil {
						props.OnNext()
					}
				})
			design.IconButton("close", locales.CommonClose(), false, p).
				Label("projects-term-search-close").
				OnClick(func() {
					if props.OnClose != nil {
						props.OnClose()
					}
				})
		})
}

// TerminalImageChip describes one image file link discovered in terminal output.
type TerminalImageChip struct {
	AbsPath string
	Name    string
}

// TerminalImageBarProps configures the clickable image-link strip beneath a live terminal view.
type TerminalImageBarProps struct {
	Images      []TerminalImageChip
	OnOpenImage func(absPath string)
}

// TerminalImageBar renders clickable chips for image paths recently emitted by a terminal.
func TerminalImageBar(p design.Palette, props TerminalImageBarProps) {
	if len(props.Images) == 0 {
		return
	}
	myui.Row().
		Label("projects-term-image-bar").
		Style(
			style.Width(style.Percent(100)),
			style.Wrap(true),
			style.Align(style.Center),
			style.Gap(5),
			style.Padding(4, 6, 4, 6),
			style.Radius(6),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			design.Icon("media", 12, p.Muted)
			for idx, img := range props.Images {
				it := img
				name := it.Name
				if name == "" {
					name = filepath.Base(it.AbsPath)
				}
				myui.ButtonBase().
					Label(fmt.Sprintf("projects-term-image-chip-%d", idx)).
					Tooltip(it.AbsPath).
					Style(
						style.Direction(style.Horizontal),
						style.Height(22),
						style.PaddingX(7),
						style.Gap(4),
						style.Align(style.Center),
						style.Radius(5),
						style.Background(p.Page),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						if props.OnOpenImage != nil {
							props.OnOpenImage(it.AbsPath)
						}
					}).
					Children(func() {
						design.FileIcon(it.AbsPath, false, false, 11.5, p)
						myui.Text(name).Style(
							design.FontMono(),
							style.FontSize(10.5),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
					})
			}
		})
}

// TerminalEmptyStateProps configures the starting/error fallback pane when no PTY view is active.
type TerminalEmptyStateProps struct {
	StatusMessage string
}

// TerminalEmptyState renders the terminal canvas placeholder while a PTY boots or fails to start.
func TerminalEmptyState(p design.Palette, props TerminalEmptyStateProps) {
	statusMsg := props.StatusMessage
	if statusMsg == "" {
		statusMsg = locales.ProjectsStartingTerminal()
	}
	myui.Box().
		Label("Terminal").
		Style(
			style.Grow(1),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
			style.Padding(12),
			style.Background(p.Terminal.Background),
		).
		Children(func() {
			design.Text(statusMsg, design.RoleCode, p, style.TextColor(p.Muted))
		})
}
