package chat

import (
	"fmt"
	"hash/fnv"
	"strconv"
	"strings"
	"unicode"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/locales"
)

// SearchSourceItem is the canonical alias for one retrieved source in SearchSourceList.
type SearchSourceItem = WebSearchSource

// SearchSourceListProps configures SearchSourceList: clickable web source cards (with domain pill,
// title, and snippet) and/or grouped workspace code-match cards.
type SearchSourceListProps struct {
	Query        string
	Dir          string
	Glob         string
	Sources      []SearchSourceItem
	CodeGroups   []SearchMatchGroup
	HasWorkspace bool
	OnOpenURL    func(url string)
	OnOpenSource func(SearchSourceItem)
	OnOpenFile   func(path string)
	// LabelPrefix overrides the default "search-source" element label prefix.
	LabelPrefix string
}

// WebSearchSource describes one retrieved source in SearchSourceList and InlineCitation.
type WebSearchSource struct {
	Title   string
	Domain  string
	Snippet string
	URL     string
}

var (
	agentFlowSourceCard = style.Of(
		style.Direction(style.Vertical),
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Padding(8, 10),
		style.Gap(2),
		style.Radius(design.DefaultRadii.MD),
		style.BorderWidth(1),
		style.Cursor(style.CursorPointer),
	)
	agentFlowBadgeLetter = style.Of(
		agentCaptionAttrs,
		style.FontWeight(design.FontWeightMedium),
	)
	searchListRootStyle = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Gap(6),
	)
	searchMetaChipRowStyle = style.Of(
		style.Direction(style.Horizontal),
		style.Wrap(true),
		style.Align(style.Center),
		style.Gap(6),
	)
	searchCodeGroupCard = style.Of(
		style.Width(style.Percent(100)),
		style.MinWidth(0),
		style.Radius(6),
		style.BorderWidth(1),
		style.Overflow(style.Clip),
	)
	searchCodeGroupHeader = style.Of(
		style.Direction(style.Horizontal),
		style.Width(style.Percent(100)),
		style.Align(style.Center),
		style.Gap(6),
		style.Padding(5, 8, 5, 8),
		style.Cursor(style.CursorPointer),
	)
	searchCodeMatchBody = style.Of(
		style.Width(style.Percent(100)),
		style.Padding(4, 8, 6, 8),
		style.Gap(3),
		style.BorderWidth(1, 0, 0, 0),
	)
	searchCodeMatchRow = style.Of(
		style.Direction(style.Horizontal),
		style.Gap(8),
		style.Align(style.Start),
		style.Width(style.Percent(100)),
	)
	searchCodeLineNoStyle = style.Of(
		agentMonoAttrs,
		style.Width(36),
		style.NoShrink(true),
		style.FontSize(10.5),
	)
	searchDomainPillStyle = style.Of(
		style.Padding(1, 6, 1, 6),
		style.Radius(4),
		style.BorderWidth(1),
		style.NoShrink(true),
	)
)

// SearchSourceList renders clean domain-pill web source cards and/or grouped workspace code matches.
func SearchSourceList(props SearchSourceListProps, p design.Palette) myui.Element {
	prefix := props.LabelPrefix
	if prefix == "" {
		prefix = "search-source"
	}
	return myui.Column().Label(prefix + "-list").BaseStyle(searchListRootStyle).Children(func() {
		if props.Query != "" || props.Dir != "" || props.Glob != "" {
			myui.Row().BaseStyle(searchMetaChipRowStyle).Children(func() {
				if props.Query != "" {
					renderToolMetaChip(p, locales.ChatPattern()+props.Query, true, p.Ink, p.Side)
				}
				if props.Dir != "" {
					renderToolMetaChip(p, "dir: "+props.Dir, true, p.Muted, p.Side)
				}
				if props.Glob != "" {
					renderToolMetaChip(p, "glob: "+props.Glob, true, p.Muted, p.Side)
				}
			})
		}
		if len(props.Sources) > 0 {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(5)).Children(func() {
				for idx, src := range props.Sources {
					item := src
					renderSearchSourceCard(prefix, idx, item, props.OnOpenSource, props.OnOpenURL, p)
				}
			})
		}
		if len(props.CodeGroups) > 0 {
			myui.Column().Style(style.Width(style.Percent(100)), style.Gap(6)).Children(func() {
				for idx, grp := range props.CodeGroups {
					g := grp
					renderSearchCodeGroup(prefix, idx, g, props.HasWorkspace, props.OnOpenFile, p)
				}
			})
		}
	})
}

func renderSearchSourceCard(prefix string, idx int, s SearchSourceItem, onOpenSource func(SearchSourceItem), onOpenURL func(string), p design.Palette) {
	row := myui.ButtonBase().Label(fmt.Sprintf("%s-item-%d", prefix, idx)).BaseStyle(
		agentFlowSourceCard,
		style.Background(p.Side),
		style.BorderColor(p.Line),
		style.Hover(style.BorderColor(p.LineStrong)),
		style.FocusVisible(style.BorderColor(p.Focus)),
	).OnClick(func() {
		if onOpenSource != nil {
			onOpenSource(s)
			return
		}
		if s.URL != "" {
			if onOpenURL != nil {
				onOpenURL(s.URL)
			} else if c := myui.Current(); c != nil {
				c.OpenURL(s.URL)
			}
		}
	})
	row.Children(func() {
		myui.Row().BaseStyle(agentFlowHeaderRow).Style(style.Gap(6)).Children(func() {
			if s.Domain != "" {
				agentFlowSiteBadge(s.Domain, 16, p)
			} else {
				renderToolMetaChip(p, strconv.Itoa(idx+1), true, p.Muted, p.Page)
			}
			myui.Text(s.Title).Style(agentLabelAttrs, style.TextColor(p.Ink), style.Grow(1), style.MinWidth(0))
			if s.Domain != "" {
				myui.Box().BaseStyle(searchDomainPillStyle, style.Background(p.Page), style.BorderColor(p.Line)).Children(func() {
					myui.Text(s.Domain).Style(agentMonoAttrs, style.TextColor(p.Faint))
				})
			}
		})
		if s.Snippet != "" {
			agentBody(s.Snippet, p.Muted, 2)
		}
	})
}

func renderSearchCodeGroup(prefix string, idx int, g SearchMatchGroup, hasWorkspace bool, onOpenFile func(string), p design.Palette) {
	myui.Column().
		Label(fmt.Sprintf("%s-group-%d", prefix, idx)).
		BaseStyle(searchCodeGroupCard, style.Background(p.Side), style.BorderColor(p.Line)).
		Children(func() {
			myui.ButtonBase().
				BaseStyle(searchCodeGroupHeader, style.Hover(style.Background(p.Hover))).
				OnClick(func() {
					if hasWorkspace && onOpenFile != nil {
						onOpenFile(g.FilePath)
					}
				}).
				Children(func() {
					design.FileIcon(g.FilePath, false, false, 12.5, p)
					design.Text(g.FilePath, design.RoleCode, p, style.Grow(1), style.MinWidth(0), style.SingleLine(true))
					if len(g.Matches) > 0 {
						myui.Textf("%d", len(g.Matches)).Style(agentMonoAttrs, style.FontSize(10.5), style.TextColor(p.Faint))
					}
				})
			if len(g.Matches) > 0 {
				myui.Column().
					BaseStyle(searchCodeMatchBody, style.Background(p.Page), style.BorderColor(p.Line)).
					Children(func() {
						for _, m := range g.Matches {
							myui.Row().BaseStyle(searchCodeMatchRow).Children(func() {
								if m.Line > 0 {
									myui.Textf("L%d", m.Line).Style(searchCodeLineNoStyle, style.TextColor(p.Faint))
								}
								design.Text(TruncateRunes(m.Text, 120), design.RoleCode, p, style.TextColor(p.Muted), style.Grow(1), style.MinWidth(0))
							})
						}
					})
			}
		})
}

// agentFlowSiteBadge draws a rounded colored square with the first letter of domain; the color is a stable hash.
func agentFlowSiteBadge(domain string, size float32, p design.Palette) myui.Element {
	host := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(domain)), "www.")
	letter := "?"
	for _, r := range host {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			letter = strings.ToUpper(string(r))
			break
		}
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(host))
	palette := [...]style.Color{p.Accent, p.Leaf, p.Water, p.Berry, p.VioletInk, p.InfoInk, p.Bark, p.WarnInk}
	bg := palette[h.Sum32()%uint32(len(palette))]
	return myui.Box().Label("site-badge").Style(style.Width(size), style.Height(size), style.NoShrink(true)).Draw(func(pt *myui.Painter, r myui.Rect) {
		pt.Fill(r, bg, min(r.W, r.H)*0.28)
		lay := pt.ShapeText(letter, agentFlowBadgeLetter, 0)
		pt.Text(lay, r.X+(r.W-lay.Width)*0.5, r.Y+(r.H-lay.Height)*0.5, p.OnAccent)
	})
}

// ---------------------------------------------------------------------------
// InlineCitation
// ---------------------------------------------------------------------------

// InlineCitationProps configures the R2 InlineCitation numbered source chip.
type InlineCitationProps struct {
	// Index is the 1-based citation number shown in the chip.
	Index  int
	Source WebSearchSource
	OnOpen func(WebSearchSource)
	// Open is an optional caller-owned popover state; nil keeps a private signal.
	Open *myui.Signal[bool]
}

var agentFlowCiteChip = style.Of(
	style.MinWidth(18),
	style.Height(18),
	style.PaddingX(5),
	style.NoShrink(true),
	style.Align(style.Center),
	style.Justify(style.Center),
	style.Radius(design.DefaultRadii.Full),
	style.Cursor(style.CursorPointer),
)

// InlineCitation renders a "[1]" chip that opens a source card (domain, title, snippet, open action) on click.
func InlineCitation(props InlineCitationProps, p design.Palette) myui.Element {
	open := props.Open
	if open == nil {
		open = myui.NewSignal(false)
	}
	src := props.Source
	num := strconv.Itoa(props.Index)
	tip := src.Domain
	if tip == "" {
		tip = src.Title
	}
	chip := myui.ButtonBase().Label("inline-citation-"+num).Tooltip(tip).AccessSelected(open).BaseStyle(
		agentFlowCiteChip,
		style.Background(p.Accent.Alpha(0.14)),
		style.Hover(style.Background(p.Accent.Alpha(0.26))),
		style.FocusVisible(style.BorderColor(p.Focus)),
		style.BorderWidth(1),
		style.BorderColor(style.Transparent),
	).OnClick(func() { open.Set(!open.Peek()) }).Children(func() {
		myui.Text("["+num+"]").Style(agentCaptionAttrs, style.FontWeight(design.FontWeightMedium), style.TextColor(p.Accent))
	})
	design.Popover(chip, open, design.PopoverOptions{Width: 280}, func() {
		myui.Column().Label("inline-citation-card-"+num).Style(style.Width(style.Percent(100)), style.MinWidth(0), style.Gap(6), style.Padding(4)).Children(func() {
			myui.Row().BaseStyle(agentFlowHeaderRow).Style(style.Gap(6)).Children(func() {
				agentFlowSiteBadge(src.Domain, 16, p)
				myui.Text(src.Domain).Style(agentMonoAttrs, style.TextColor(p.Faint), style.Grow(1), style.MinWidth(0))
				myui.Text("["+num+"]").Style(agentCaptionAttrs, style.TextColor(p.Accent), style.NoShrink(true))
			})
			myui.Text(src.Title).Style(agentTitleAttrs, style.TextColor(p.Ink), style.SingleLine(false), style.MaxLines(2), style.MinWidth(0))
			if src.Snippet != "" {
				agentBody(src.Snippet, p.Muted, 4)
			}
			btn := design.Button("Open source", design.ButtonOptions{Tone: design.ButtonSecondary, Size: design.ControlSizeSM, TrailingIcon: "open"}, p).Label("inline-citation-open-" + num)
			btn.OnClick(func() {
				if props.OnOpen != nil {
					props.OnOpen(src)
				}
				open.Set(false)
			})
		})
	}, p)
	return chip
}
