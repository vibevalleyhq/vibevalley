package ide

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// ChangeSectionHeaderProps configures a collapsible Git change group header (Staged / Unstaged / Untracked).
type ChangeSectionHeaderProps struct {
	GroupKey string
	Title    string
	Count    int
	Expanded bool
	OnToggle func(nextExpanded bool)
}

// ChangeSectionHeader renders a collapsible section header for Staged, Unstaged, or Untracked file lists.
func ChangeSectionHeader(p design.Palette, props ChangeSectionHeaderProps) {
	chev := "next"
	if props.Expanded {
		chev = "moveDown"
	}
	myui.ButtonBase().
		Label("changes-group-"+props.GroupKey).
		Style(
			style.Direction(style.Horizontal),
			style.Width(style.Percent(100)),
			style.Height(24),
			style.Align(style.Center),
			style.Gap(5),
			style.Padding(0, 6, 0, 4),
			style.Radius(5),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			if props.OnToggle != nil {
				props.OnToggle(!props.Expanded)
			}
		}).
		Children(func() {
			design.Icon(chev, 10, p.Faint)
			design.Text(props.Title, design.RoleCaption, p, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Muted), style.SingleLine(true))
			design.Text(fmt.Sprintf("%d", props.Count), design.RoleCode, p, style.FontSize(10.5), style.TextColor(p.Faint), style.SingleLine(true))
		})
}

// DiffHeaderProps configures the diff file header bar with +/- counters and Unified/Split toggle.
type DiffHeaderProps struct {
	FilePath      string
	Added         int
	Removed       int
	DiffMode      design.DiffMode
	OnSetDiffMode func(mode design.DiffMode)
}

// DiffHeader renders the file path, diff stats, and Unified / Split segmented toggle header.
func DiffHeader(p design.Palette, props DiffHeaderProps) {
	myui.Row().
		Label("projects-changes-diff-header").
		Style(
			style.MinHeight(32),
			style.Wrap(true),
			style.Width(style.Percent(100)),
			style.NoShrink(true),
			style.Padding(0, 6, 0, 6),
			style.Gap(5),
			style.Align(style.Center),
			style.Justify(style.SpaceBetween),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			design.FileIcon(props.FilePath, false, false, 12, p)
			design.Text(props.FilePath, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true), style.Overflow(style.Clip))
			if props.Added > 0 {
				myui.Textf("+%d", props.Added).Style(
					design.FontMono(),
					style.FontSize(11),
					style.TextColor(p.OkInk),
					style.NoWrap(true),
				)
			}
			if props.Removed > 0 {
				myui.Textf("−%d", props.Removed).Style(
					design.FontMono(),
					style.FontSize(11),
					style.TextColor(p.Berry),
					style.NoWrap(true),
				)
			}
			modeID := "unified"
			if props.DiffMode == design.DiffSplit {
				modeID = "split"
			}
			design.SegmentedControl([]design.SegmentedOption{
				{ID: "unified", Label: locales.ProjectsUnified(), TestLabel: "Unified Diff"},
				{ID: "split", Label: locales.ProjectsSplit(), TestLabel: "Split Diff"},
			}, modeID, func(next string) {
				if props.OnSetDiffMode == nil {
					return
				}
				if next == "split" {
					props.OnSetDiffMode(design.DiffSplit)
				} else {
					props.OnSetDiffMode(design.DiffUnified)
				}
			}, p)
		})
}

// SourcePaneProps configures the pure IDE source file viewer pane.
type SourcePaneProps struct {
	FilePath       string
	Content        string
	Lang           string
	ErrMsg         string
	FocusLine      int
	OnCopy         func(code string)
	RenderMarkdown func(content string)
}

// SourcePane renders the empty state, error header, or syntax-highlighted read-only source/markdown viewer.
func SourcePane(p design.Palette, props SourcePaneProps) {
	if props.FilePath == "" {
		myui.Column().
			Label("projects-source-pane").
			Style(style.Grow(1), style.Align(style.Center), style.Justify(style.Center), style.Gap(8), style.Padding(24)).
			Children(func() {
				design.Icon("file", 22, p.Faint)
				design.Text(locales.ProjectsSelectAFileFrom(), design.RoleBody, p, style.TextColor(p.Muted))
			})
		return
	}
	lang := props.Lang
	if lang == "" {
		lang = design.DetectCodeLanguage(props.FilePath)
	}
	myui.Column().
		Label("projects-source-pane").
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
			style.Height(style.Percent(100)),
			style.Background(p.Page),
		).
		Children(func() {
			if props.ErrMsg != "" {
				SourceFileErrorHeader(p, props.FilePath)
				design.Text(props.ErrMsg, design.RoleCode, p, style.TextColor(p.Berry), style.Padding(10, 12, 10, 12))
				return
			}
			markdown := (strings.EqualFold(filepath.Ext(props.FilePath), ".md") || strings.EqualFold(filepath.Ext(props.FilePath), ".markdown")) && props.RenderMarkdown != nil
			preview := myui.NewSignal(false)
			SourceFileToolbar(p, markdown, preview)
			myui.Show(preview.Get, func() {
				myui.ScrollView().Label("projects-markdown-reader").Style(style.Width(style.Fill), style.Grow(1), style.MinHeight(0), style.Padding(14)).Children(func() {
					if props.RenderMarkdown != nil {
						props.RenderMarkdown(props.Content)
					}
				})
			}, func() {
				design.CodeBlock(p, design.CodeBlockOptions{
					Title:           props.FilePath,
					FilePath:        props.FilePath,
					Language:        lang,
					Code:            props.Content,
					StateKey:        "projects:source:" + props.FilePath,
					Highlight:       design.ShikiHighlight,
					ShowLineNumbers: true,
					FocusLine:       props.FocusLine,
					Flush:           true,
					CopyTooltip:     locales.ProjectsCopySource(),
					OnCopy:          props.OnCopy,
				})
			})
		})
}

// SourceFileErrorHeader renders the compact file icon + path header shown above source read errors.
func SourceFileErrorHeader(p design.Palette, filePath string) {
	myui.Row().
		Style(
			style.Height(28),
			style.Width(style.Percent(100)),
			style.Padding(0, 6, 0, 8),
			style.Gap(6),
			style.Align(style.Center),
			style.Background(p.Side),
			style.BorderWidth(0, 0, 1, 0),
			style.BorderColor(p.Line),
			style.NoShrink(true),
		).
		Children(func() {
			design.FileIcon(filePath, false, false, 12, p)
			design.Text(filePath, design.RoleCode, p, style.SingleLine(true))
		})
}

// SourceFileToolbar renders the read-only caption and optional Markdown preview/source toggle bar.
func SourceFileToolbar(p design.Palette, allowMarkdownPreview bool, preview *myui.Signal[bool]) {
	myui.Row().Style(style.Width(style.Fill), style.Align(style.Center), style.Justify(style.SpaceBetween), style.Padding(4, 8), style.NoShrink(true)).Children(func() {
		design.Text(locales.ProjectsReadOnly(), design.RoleCaption, p)
		if allowMarkdownPreview && preview != nil {
			myui.Dynamic(func() {
				label := locales.ProjectsMarkdownPreview()
				if preview.Get() {
					label = locales.ProjectsSourceText()
				}
				design.ActionButton(label, design.ButtonGhost, p).Label("projects-toggle-markdown").OnClick(func() { preview.Set(!preview.Peek()) })
			})
		}
	})
}
