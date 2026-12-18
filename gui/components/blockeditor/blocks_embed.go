package blockeditor

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/rich"
	"vibevalley.dev/vibevalley/gui/components/widget"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/locales"
	"vibevalley.dev/vibevalley/pkg/chart"
	"vibevalley.dev/vibevalley/pkg/gfx"
	"vibevalley.dev/vibevalley/pkg/motion"
)

func renderWidgetBlock(p design.Palette, _ *DocContext, blk protocol.DocBlock) {
	if blk.Kind.Widget == nil {
		return
	}
	w := blk.Kind.Widget
	showSource := myui.NewSignal(false)
	title := w.WidgetId
	if w.Title != nil && strings.TrimSpace(*w.Title) != "" {
		title = strings.TrimSpace(*w.Title)
	}
	src := ""
	if w.Source != nil {
		src = *w.Source
	}
	propsJSON := ""
	if w.Props != nil {
		if b, err := json.Marshal(*w.Props); err == nil {
			propsJSON = string(b)
		}
	}
	stateKey := ""
	if w.StateKey != nil {
		stateKey = *w.StateKey
	}
	h := float32(220)
	if w.Height != nil && *w.Height > 0 {
		h = float32(*w.Height)
	}

	myui.Column().
		Label("block-widget-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(8),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.PaddingX(10),
					style.PaddingY(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						design.Tag("Widget", design.TagToneNeutral, p)
						myui.Text(title).Style(
							design.FontSans(),
							style.FontSize(12.5),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(p.Ink),
						)
					})
					if src != "" {
						design.ActionButton("Source", design.ButtonSecondary, p).
							Label("widget-toggle-"+blk.ID).
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(func() { showSource.Set(!showSource.Peek()) })
					}
				})

			myui.Dynamic(func() {
				if showSource.Get() {
					myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8)).Children(func() {
						myui.Text(src).Style(
							design.FontMono(),
							style.FontSize(11),
							style.TextColor(p.CodeInk),
						)
					})
					return
				}
				if strings.TrimSpace(src) == "" {
					myui.Box().Style(style.Width(style.Percent(100)), style.Padding(10)).Children(func() {
						myui.Text("Widget: "+title).Style(
							design.FontSans(),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
					})
					return
				}
				widget.Render(p, widget.Props{
					WidgetID:  w.WidgetId,
					Title:     title,
					Source:    src,
					PropsJSON: propsJSON,
					StateKey:  stateKey,
					Height:    h,
				})
			})
		})
}

func renderPreviewBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	if blk.Kind.Preview == nil {
		return
	}
	pv := blk.Kind.Preview
	title := pv.Entry
	if pv.Title != nil && strings.TrimSpace(*pv.Title) != "" {
		title = strings.TrimSpace(*pv.Title)
	}
	heightLabel := "auto"
	if pv.Height != nil && *pv.Height > 0 {
		heightLabel = fmt.Sprintf("%dpx", *pv.Height)
	}

	myui.Column().
		Label("block-preview-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(6),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Tag("Preview", design.TagToneNeutral, p)
					myui.Text(title).Style(
						design.FontSans(),
						style.FontSize(13),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Ink),
					)
				})
				myui.Text(heightLabel).Style(
					design.FontMono(),
					style.FontSize(11),
					style.TextColor(p.Muted),
				)
			})
			myui.ButtonBase().
				Label("preview-open-" + blk.ID).
				Style(style.Cursor(style.CursorPointer)).
				OnClick(func() {
					if ctx != nil && ctx.OnOpenURL != nil && pv.Entry != "" {
						ctx.OnOpenURL(pv.Entry)
					}
				}).
				Children(func() {
					myui.Text(pv.Entry).Style(
						design.FontMono(),
						style.FontSize(11.5),
						style.TextColor(p.Accent),
					)
				})
		})
}

func renderEmbedBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	if blk.Kind.Embed == nil {
		return
	}
	em := blk.Kind.Embed
	provider := "web"
	title := em.Url
	desc := ""
	author := ""
	stats := ""
	if em.Meta != nil {
		if em.Meta.Provider != "" {
			provider = string(em.Meta.Provider)
		}
		if em.Meta.Title != nil && strings.TrimSpace(*em.Meta.Title) != "" {
			title = strings.TrimSpace(*em.Meta.Title)
		}
		if em.Meta.Description != nil {
			desc = strings.TrimSpace(*em.Meta.Description)
		}
		if em.Meta.AuthorName != nil {
			author = strings.TrimSpace(*em.Meta.AuthorName)
		}
		if em.Meta.StatsLabel != nil {
			stats = strings.TrimSpace(*em.Meta.StatsLabel)
		}
	}
	mode := "card"
	if em.Mode != nil && *em.Mode != "" {
		mode = string(*em.Mode)
	}

	myui.Column().
		Label("block-embed-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(6),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.Tag(provider, design.TagToneNeutral, p)
					design.Tag(mode, design.TagToneNeutral, p)
				})
				if stats != "" {
					myui.Text(stats).Style(
						design.FontSans(),
						style.FontSize(11),
						style.TextColor(p.Muted),
					)
				}
			})

			myui.ButtonBase().
				Label("embed-open-"+blk.ID).
				Style(style.Direction(style.Vertical), style.Gap(3), style.Cursor(style.CursorPointer)).
				OnClick(func() {
					if ctx != nil && ctx.OnOpenURL != nil && em.Url != "" {
						ctx.OnOpenURL(em.Url)
					}
				}).
				Children(func() {
					myui.Text(title).Style(
						design.FontSans(),
						style.FontSize(13.5),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Ink),
					)
					if desc != "" {
						myui.Text(desc).Style(
							design.FontSans(),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
					}
					if author != "" {
						myui.Text(author).Style(
							design.FontSans(),
							style.FontSize(11.5),
							style.TextColor(p.Faint),
						)
					}
					myui.Text(em.Url).Style(
						design.FontMono(),
						style.FontSize(11),
						style.TextColor(p.Accent),
					)
				})

			if em.Caption != nil && strings.TrimSpace(*em.Caption) != "" {
				myui.Text(strings.TrimSpace(*em.Caption)).Style(
					design.FontSans(),
					style.FontSize(11.5),
					style.TextColor(p.Muted),
				)
			}
		})
}

func renderMediaBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	if blk.Kind.Media == nil {
		return
	}
	if ctx != nil && ctx.RenderCustomMedia != nil && ctx.RenderCustomMedia(blk) {
		return
	}
	m := blk.Kind.Media
	caption := ""
	if m.Caption != nil {
		caption = strings.TrimSpace(*m.Caption)
	}
	resolved := ctx.resolveSrc(m.Src)
	pins := ctx.pinsFor(blk.ID, m.Annotations)

	// Empty image media block offers the inline /image AI prompt composer when editable.
	if strings.TrimSpace(resolved) == "" && m.MediaKind == protocol.MediaKindImage && !ctx.ReadOnly {
		myui.Column().Label("block-media-" + blk.ID).Style(style.Width(style.Percent(100))).Children(func() {
			AiImageCard(p, AiImageCardProps{
				BlockID: blk.ID,
				OnGenerate: func(prompt string) {
					if ctx.OnGenerateAIImage != nil {
						ctx.OnGenerateAIImage(blk.ID, prompt)
					}
				},
			})
		})
		return
	}

	myui.Column().
		Label("block-media-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(6),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			if m.MediaKind == protocol.MediaKindImage {
				baseDir := ""
				if ctx != nil {
					baseDir = ctx.BaseDir
				}
				myui.ButtonBase().
					Label("media-preview-"+blk.ID).
					Style(
						style.Direction(style.Vertical),
						style.Width(style.Percent(100)),
						style.Radius(6),
						style.Overflow(style.Clip),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if ctx != nil && ctx.OnOpenLightbox != nil {
							ctx.OnOpenLightbox(blk.ID, resolved, caption)
						}
					}).
					Children(func() {
						if !rich.RenderBlockImagePreview(p, resolved, caption, baseDir, 636) {
							myui.Box().Style(
								style.Width(style.Percent(100)),
								style.Padding(8, 10),
								style.Radius(6),
								style.Background(p.Page),
								style.BorderWidth(1),
								style.BorderColor(p.Line),
							).Children(func() {
								design.Text(resolved, design.RoleCode, p, style.FontSize(11.5))
							})
						}
					})
			} else {
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					label := locales.NotesAudioPreview()
					if m.MediaKind == protocol.MediaKindVideo {
						label = "Video"
					}
					myui.Text(label+": "+resolved).Style(
						design.FontMono(),
						style.FontSize(11.5),
						style.TextColor(p.Ink),
					)
				})
			}

			if len(pins) > 0 {
				MediaAnnotationOverlay(p, blk.ID, pins, func() {
					if ctx != nil && ctx.OnOpenLightbox != nil {
						ctx.OnOpenLightbox(blk.ID, resolved, caption)
					}
				})
			}

			if caption != "" {
				myui.Box().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.PaddingTop(2)).Children(func() {
					design.Text(caption, design.RoleMuted, p)
				})
			}
		})
}

// MediaAnnotationOverlay renders numbered visual review pin badges attached to a media block.
func MediaAnnotationOverlay(p design.Palette, blockID string, pins []MediaPin, onOpen func()) {
	myui.Row().
		Label("media-pins-"+blockID).
		Style(style.Gap(6), style.Wrap(true), style.Align(style.Center)).
		Children(func() {
			for i, pin := range pins {
				num := pin.Number
				if num == 0 {
					num = uint32(i + 1)
				}
				bg := p.Accent
				if pin.Resolved {
					bg = p.Leaf
				}
				myui.ButtonBase().
					Label(fmt.Sprintf("media-pin-%s-%d", blockID, num)).
					Tooltip(fmt.Sprintf("#%d (%.0f%%, %.0f%%) %s", num, pin.X*100, pin.Y*100, pin.Comment)).
					Style(
						style.PaddingX(6),
						style.PaddingY(2),
						style.Radius(999),
						style.Background(bg),
						style.Cursor(style.CursorPointer),
					).
					OnClick(func() {
						if onOpen != nil {
							onOpen()
						}
					}).
					Children(func() {
						label := fmt.Sprintf("#%d", num)
						if pin.Title != "" {
							label = label + " " + pin.Title
						}
						myui.Text(label).Style(
							design.FontSans(),
							style.FontSize(11),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(p.OnAccent),
						)
					})
			}
		})
}

func renderBaseEmbedBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	noteID := ""
	if blk.Kind.BaseEmbed != nil {
		noteID = string(blk.Kind.BaseEmbed.NoteId)
	}
	myui.Column().
		Label("block-baseEmbed-" + blk.ID).
		Style(style.Width(style.Percent(100))).
		Children(func() {
			if ctx != nil && ctx.RenderBaseEmbed != nil && ctx.RenderBaseEmbed(noteID, blk.ID) {
				return
			}
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Padding(10),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Radius(8),
					style.Background(p.Side),
					style.BorderWidth(1),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
						design.Tag(locales.NotesEmbeddedBase(), design.TagToneInfo, p)
						lbl := noteID
						if lbl == "" {
							lbl = locales.NotesBaseDocumentHasNo()
						}
						myui.Text(lbl).Style(
							design.FontSans(),
							style.FontSize(12.5),
							style.TextColor(p.Ink),
						)
					})
					if noteID != "" && ctx != nil && ctx.OnNavigateNote != nil {
						nid := noteID
						design.ActionButton("Open", design.ButtonSecondary, p).
							Label("base-open-"+blk.ID).
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(func() { ctx.OnNavigateNote(nid) })
					}
				})
		})
}

func renderIssueCardBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	if blk.Kind.IssueCard == nil {
		return
	}
	issueID := blk.Kind.IssueCard.IssueId
	iss, found := ctx.findIssueByID(issueID)

	myui.ButtonBase().
		Label("block-issueCard-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Direction(style.Vertical),
			style.Padding(10),
			style.Gap(6),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Cursor(style.CursorPointer),
			style.Hover(style.Background(p.Hover)),
		).
		OnClick(func() {
			if found && ctx != nil && ctx.OnNavigateIssue != nil {
				ctx.OnNavigateIssue(uint32(iss.Number))
			}
		}).
		Children(func() {
			if !found {
				myui.Text("Issue "+string(issueID)).Style(
					design.FontSans(),
					style.FontSize(13),
					style.TextColor(p.Muted),
				)
				return
			}
			tone := rich.IssueStatusToneOf(iss.Status)
			dotCol := rich.IssueStatusColor(tone, p)
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
					design.StatusDot(8, dotCol)
					myui.Text(fmt.Sprintf("#%d %s", iss.Number, iss.Title)).Style(
						design.FontSans(),
						style.FontSize(13.5),
						style.FontWeight(design.FontWeightMedium),
						style.TextColor(p.Ink),
					)
				})
				design.Tag(string(iss.Status), design.TagToneInfo, p)
			})
			if len(iss.Tags) > 0 {
				myui.Row().Style(style.Gap(4), style.Wrap(true)).Children(func() {
					for _, tag := range iss.Tags {
						design.Tag(tag, design.TagToneInfo, p)
					}
				})
			}
		})
}

func renderIssueListBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	il := protocol.BlockIssueList{}
	if blk.Kind.IssueList != nil {
		il = *blk.Kind.IssueList
	}
	var filtered []protocol.Issue
	if ctx != nil {
		for _, iss := range ctx.Issues {
			if il.Repo != nil && *il.Repo != "" {
				if iss.Repo == nil || *iss.Repo != *il.Repo {
					continue
				}
			}
			if il.Status != nil && *il.Status != "" && iss.Status != *il.Status {
				continue
			}
			if il.Tag != nil && *il.Tag != "" && !slices.Contains(iss.Tags, *il.Tag) {
				continue
			}
			filtered = append(filtered, iss)
			if il.Limit != nil && *il.Limit > 0 && uint32(len(filtered)) >= *il.Limit {
				break
			}
		}
	}

	myui.Column().
		Label("block-issueList-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(6),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(fmt.Sprintf("Issues (%d)", len(filtered))).Style(
					design.FontSans(),
					style.FontSize(12.5),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Ink),
				)
				if il.Status != nil && *il.Status != "" {
					design.Tag(string(*il.Status), design.TagToneInfo, p)
				}
			})
			if len(filtered) == 0 {
				myui.Text("No matching issues").Style(
					design.FontSans(),
					style.FontSize(12),
					style.TextColor(p.Faint),
				)
				return
			}
			for _, iss := range filtered {
				cur := iss
				dotCol := rich.IssueStatusColor(rich.IssueStatusToneOf(cur.Status), p)
				myui.ButtonBase().
					Label(fmt.Sprintf("issuelist-item-%s-%d", blk.ID, cur.Number)).
					Style(
						style.Width(style.Percent(100)),
						style.Direction(style.Horizontal),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
						style.PaddingX(8),
						style.PaddingY(5),
						style.Radius(6),
						style.Background(p.Page),
						style.Cursor(style.CursorPointer),
						style.Hover(style.Background(p.Hover)),
					).
					OnClick(func() {
						if ctx != nil && ctx.OnNavigateIssue != nil {
							ctx.OnNavigateIssue(uint32(cur.Number))
						}
					}).
					Children(func() {
						myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
							design.StatusDot(7, dotCol)
							myui.Text(fmt.Sprintf("#%d %s", cur.Number, cur.Title)).Style(
								design.FontSans(),
								style.FontSize(12.5),
								style.TextColor(p.Ink),
							)
						})
						myui.Text(string(cur.Status)).Style(
							design.FontSans(),
							style.FontSize(11),
							style.TextColor(p.Muted),
						)
					})
			}
		})
}

func buildChartSpecJSON(c *protocol.BlockChart) string {
	type seriesDTO struct {
		Name   string    `json:"name"`
		Values []float64 `json:"values"`
	}
	series := make([]seriesDTO, 0, len(c.Series))
	for _, s := range c.Series {
		vals := make([]float64, len(s.Data))
		for i, n := range s.Data {
			vals[i] = float64(n)
		}
		series = append(series, seriesDTO{Name: s.Name, Values: vals})
	}
	kind := string(c.Kind)
	if kind == "" {
		kind = "bar"
	}
	type chartSpecDTO struct {
		Type       string      `json:"type"`
		Title      string      `json:"title,omitempty"`
		Categories []string    `json:"categories"`
		Series     []seriesDTO `json:"series"`
	}
	title := ""
	if c.Title != nil {
		title = strings.TrimSpace(*c.Title)
	}
	payload := chartSpecDTO{
		Type:       kind,
		Title:      title,
		Categories: c.Labels,
		Series:     series,
	}
	b, _ := json.MarshalIndent(payload, "", "  ")
	return string(b)
}

func renderChartBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	if blk.Kind.Chart == nil {
		return
	}
	ch := blk.Kind.Chart
	showSpec := myui.NewSignal(false)
	specDraft := myui.NewSignal(buildChartSpecJSON(ch))
	cur := blk

	title := locales.NotesChart()
	if ch.Title != nil && strings.TrimSpace(*ch.Title) != "" {
		title = strings.TrimSpace(*ch.Title)
	}

	myui.Column().
		Label("block-chart-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(8),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.PaddingX(10),
					style.PaddingY(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						design.Tag(string(ch.Kind), design.TagToneNeutral, p)
						design.Text(title, design.RoleHeading, p, style.FontSize(12.5))
					})
					ctx.actions = func(closeMenu func()) {
						if !ctx.ReadOnly && ctx.OnUpdateBlock != nil {
							for _, k := range protocol.AllChartKinds {
								ck := k
								bk := design.ButtonGhost
								if ch.Kind == ck {
									bk = design.ButtonSecondary
								}
								design.ActionButton(string(ck), bk, p).
									Label("chart-kind-"+blk.ID+"-"+string(ck)).
									Style(style.Height(24), style.PaddingX(6)).
									OnClick(func() {
										next := cur
										cp := *ch
										closeMenu()
										cp.Kind = ck
										next.Kind.Chart = &cp
										ctx.OnUpdateBlock(next)
									})
							}
						}
						design.ActionButton("Spec", design.ButtonSecondary, p).
							Label("chart-toggle-spec-"+blk.ID).
							Style(style.Height(24), style.PaddingX(8)).
							OnClick(func() { closeMenu(); showSpec.Set(!showSpec.Peek()) })
					}
				})

			myui.Show(showSpec, func() {
				myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8)).Children(func() {
					inp := design.HeadlessTextArea(specDraft)
					inp.Label("chart-spec-editor-" + blk.ID)
					inp.Lines(4, 12)
					inp.Style(
						style.Width(style.Percent(100)),
						design.FontMono(),
						style.FontSize(11.5),
						style.TextColor(p.CodeInk),
					)
				})
			}, func() {
				opts := chart.LightRenderOptions()
				if p.Dark {
					opts = chart.DarkRenderOptions()
				}
				rendered, err := chart.RenderJSON(specDraft.Peek(), &opts)
				if err == nil && rendered != nil && rendered.SVG != "" {
					if parsed, perr := myui.ParseSVG([]byte(rendered.SVG)); perr == nil && parsed != nil {
						w := float32(rendered.Width)
						h := float32(rendered.Height)
						if w <= 0 {
							w = 560
						}
						if h <= 0 {
							h = 220
						}
						myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8)).Children(func() {
							myui.Image(parsed).Style(style.Width(w), style.Height(h))
						})
						return
					}
				}
				myui.Box().Style(style.Width(style.Percent(100)), style.Padding(10)).Children(func() {
					myui.Text(fmt.Sprintf("%s (%d series)", title, len(ch.Series))).Style(
						design.FontSans(),
						style.FontSize(12),
						style.TextColor(p.Muted),
					)
				})
			})
		})
}

func renderDiagramBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	if blk.Kind.Diagram == nil {
		return
	}
	dg := blk.Kind.Diagram
	editing := myui.NewSignal(false)
	draft := myui.NewSignal(dg.Source)
	cur := blk

	myui.Column().
		Label("block-diagram-"+blk.ID).
		Style(style.Width(style.Percent(100)), style.Gap(4)).
		Children(func() {
			hasTitle := dg.Title != nil && strings.TrimSpace(*dg.Title) != ""
			if hasTitle || !ctx.ReadOnly {
				myui.Row().
					Style(
						style.Width(style.Percent(100)),
						style.Align(style.Center),
						style.Justify(style.SpaceBetween),
					).
					Children(func() {
						if hasTitle {
							design.Text(strings.TrimSpace(*dg.Title), design.RoleHeading, p)
						} else {
							design.Tag("Mermaid", design.TagToneNeutral, p)
						}
						if !ctx.ReadOnly {
							design.ActionButton(locales.CommonEdit(), design.ButtonGhost, p).
								Label("diagram-edit-"+blk.ID).
								Style(style.Height(24), style.PaddingX(6)).
								OnClick(func() {
									was := editing.Peek()
									editing.Set(!was)
									if was && ctx.OnUpdateBlock != nil {
										next := cur
										cp := *dg
										cp.Source = draft.Peek()
										next.Kind.Diagram = &cp
										ctx.OnUpdateBlock(next)
									}
								})
						}
					})
			}

			myui.Show(editing, func() {
				inp := design.HeadlessTextArea(draft)
				inp.Label("diagram-source-input-" + blk.ID)
				inp.Lines(3, 12)
				inp.Style(
					style.Width(style.Percent(100)),
					design.FontMono(),
					style.FontSize(12),
					style.TextColor(p.CodeInk),
					style.Background(p.Side),
					style.Padding(8),
					style.Radius(6),
					style.BorderWidth(1),
					style.BorderColor(p.Accent),
				)
			}, func() {
				Preview(p, PreviewProps{
					Source:   dg.Source,
					MaxWidth: 620,
					OnCopy: func(src string) {
						if ctx != nil && ctx.OnCopyText != nil {
							ctx.OnCopyText(src)
						}
					},
				})
			})
		})
}

func renderMathBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	expr := ""
	display := true
	if blk.Kind.Math != nil {
		expr = blk.Kind.Math.Expression
		if blk.Kind.Math.Display != nil {
			display = *blk.Kind.Math.Display
		}
	}
	editing := myui.NewSignal(false)
	draft := myui.NewSignal(expr)
	cur := blk

	myui.Column().
		Label("block-math-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(6),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().
				Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).
				Children(func() {
					badge := "Math"
					if !display {
						badge = "Inline Math"
					}
					design.Tag(badge, design.TagToneNeutral, p)
					if !ctx.ReadOnly {
						design.ActionButton(locales.CommonEdit(), design.ButtonGhost, p).
							Label("math-edit-"+blk.ID).
							Style(style.Height(24), style.PaddingX(6)).
							OnClick(func() {
								was := editing.Peek()
								editing.Set(!was)
								if was && ctx.OnUpdateBlock != nil {
									next := cur
									d := display
									next.Kind.Math = &protocol.BlockMath{Expression: draft.Peek(), Display: &d}
									ctx.OnUpdateBlock(next)
								}
							})
					}
				})

			myui.Show(editing, func() {
				inp := design.HeadlessTextArea(draft)
				inp.Label("math-input-" + blk.ID)
				inp.Lines(2, 6)
				inp.Style(
					style.Width(style.Percent(100)),
					design.FontMono(),
					style.FontSize(13),
					style.TextColor(p.CodeInk),
				)
			}, func() {
				fontSize := float32(16)
				if !display {
					fontSize = 14
				}
				myui.Box().
					Style(style.Width(style.Percent(100)), style.PaddingY(6), style.Align(style.Center)).
					Children(func() {
						myui.Text(formatMathDisplay(expr)).Style(
							design.FontMono(),
							style.FontSize(fontSize),
							style.FontWeight(design.FontWeightRegular),
							style.TextColor(p.Ink),
						)
					})
			})
		})
}

func formatMathDisplay(expr string) string {
	s := strings.TrimSpace(expr)
	if s == "" {
		return "f(x) = ..."
	}
	replacer := strings.NewReplacer(
		`\alpha`, "α", `\beta`, "β", `\gamma`, "γ", `\delta`, "δ",
		`\pi`, "π", `\sigma`, "σ", `\sum`, "∑", `\int`, "∫",
		`\infty`, "∞", `\pm`, "±", `\times`, "×", `\leq`, "≤", `\geq`, "≥", `\neq`, "≠", `\to`, "→",
	)
	return replacer.Replace(s)
}

func renderKpiBlock(p design.Palette, _ *DocContext, blk protocol.DocBlock) {
	var items []protocol.DocKpiItem
	if blk.Kind.Kpi != nil {
		items = blk.Kind.Kpi.Items
	}
	if len(items) == 0 {
		// Demonstrate rich.ParseKpiBlock fallback for empty/placeholder KPI cards.
		if parsed, ok := rich.ParseKpiBlock(`[{"label":"KPI","value":"—"}]`); ok {
			for _, pi := range parsed {
				items = append(items, protocol.DocKpiItem{Label: pi.Label, Value: pi.Value})
			}
		}
	}
	myui.Row().
		Label("block-kpi-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Gap(8),
			style.Wrap(true),
		).
		Children(func() {
			for idx, it := range items {
				toneColor := p.InfoInk
				toneBg := p.InfoSoft
				if it.Tone != nil {
					switch *it.Tone {
					case protocol.KpiToneOk:
						toneColor, toneBg = p.OkInk, p.OkSoft
					case protocol.KpiToneWarn:
						toneColor, toneBg = p.WarnInk, p.WarnSoft
					case protocol.KpiToneBad:
						toneColor, toneBg = p.Berry, p.BadSoft
					}
				}
				myui.Column().
					Label(fmt.Sprintf("kpi-card-%s-%d", blk.ID, idx)).
					Style(
						style.Grow(1),
						style.MinWidth(130),
						style.Padding(10),
						style.Gap(4),
						style.Radius(8),
						style.Background(p.Side),
						style.BorderWidth(1),
						style.BorderColor(p.Line),
					).
					Children(func() {
						myui.Text(it.Label).Style(
							design.FontSans(),
							style.FontSize(11.5),
							style.FontWeight(design.FontWeightRegular),
							style.TextColor(p.Muted),
						)
						myui.Text(it.Value).Style(
							design.FontSans(),
							style.FontSize(22),
							style.FontWeight(design.FontWeightSemibold),
							style.TextColor(p.Ink),
						)
						if it.Delta != nil && strings.TrimSpace(*it.Delta) != "" {
							myui.Box().Style(
								style.PaddingX(6),
								style.PaddingY(2),
								style.Radius(999),
								style.Background(toneBg),
							).Children(func() {
								myui.Text(strings.TrimSpace(*it.Delta)).Style(
									design.FontSans(),
									style.FontSize(11),
									style.FontWeight(design.FontWeightMedium),
									style.TextColor(toneColor),
								)
							})
						}
					})
			}
		})
}

func renderCompareBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	if blk.Kind.Compare == nil {
		return
	}
	cmp := blk.Kind.Compare
	pins := ctx.pinsFor(blk.ID, cmp.Annotations)
	title := "Compare"
	if cmp.Title != nil && strings.TrimSpace(*cmp.Title) != "" {
		title = strings.TrimSpace(*cmp.Title)
	}
	myui.Column().
		Label("block-compare-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Padding(10),
			style.Gap(8),
			style.Radius(8),
			style.Background(p.Side),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
		).
		Children(func() {
			myui.Row().Style(style.Width(style.Percent(100)), style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
				myui.Text(title).Style(
					design.FontSans(),
					style.FontSize(13),
					style.FontWeight(design.FontWeightMedium),
					style.TextColor(p.Ink),
				)
				if len(pins) > 0 {
					design.Tag(fmt.Sprintf("%d pins", len(pins)), design.TagToneInfo, p)
				}
			})
			myui.Row().Style(style.Width(style.Percent(100)), style.Gap(10)).Children(func() {
				renderCompareSide(p, ctx, blk.ID, "before", cmp.BeforeLabel, cmp.BeforeAsset)
				renderCompareSide(p, ctx, blk.ID, "after", cmp.AfterLabel, cmp.AfterAsset)
			})
		})
}

func renderCompareSide(p design.Palette, ctx *DocContext, blockID, side, label, asset string) {
	if strings.TrimSpace(label) == "" {
		label = side
	}
	resolved := ctx.resolveSrc(asset)
	myui.ButtonBase().
		Label("compare-"+side+"-"+blockID).
		Style(
			style.Grow(1),
			style.MinWidth(0),
			style.Direction(style.Vertical),
			style.Padding(8),
			style.Gap(4),
			style.Radius(6),
			style.Background(p.Page),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Cursor(style.CursorPointer),
		).
		OnClick(func() {
			if ctx != nil && ctx.OnOpenLightbox != nil && resolved != "" {
				ctx.OnOpenLightbox(blockID, resolved, label)
			}
		}).
		Children(func() {
			design.Tag(label, design.TagToneInfo, p)
			val := resolved
			if val == "" {
				val = "No asset"
			}
			myui.Text(val).Style(
				design.FontMono(),
				style.FontSize(11),
				style.TextColor(p.Muted),
			)
		})
}

func renderSvgArtifactBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	if blk.Kind.SvgArtifact == nil {
		return
	}
	art := blk.Kind.SvgArtifact
	showSource := myui.NewSignal(false)
	title := "SVG Artifact"
	if art.Title != nil && strings.TrimSpace(*art.Title) != "" {
		title = strings.TrimSpace(*art.Title)
	}

	myui.Column().
		Label("block-svgArtifact-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(8),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.PaddingX(10),
					style.PaddingY(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						design.Tag("SVG", design.TagToneInfo, p)
						myui.Text(title).Style(
							design.FontSans(),
							style.FontSize(12.5),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(p.Ink),
						)
					})
					design.ActionButton("Source", design.ButtonSecondary, p).
						Label("svg-toggle-"+blk.ID).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() { showSource.Set(!showSource.Peek()) })
				})

			myui.Dynamic(func() {
				if showSource.Get() {
					myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8)).Children(func() {
						myui.Text(art.SvgMarkup).Style(
							design.FontMono(),
							style.FontSize(11),
							style.TextColor(p.CodeInk),
						)
					})
					return
				}
				myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8)).Children(func() {
					if parsed, err := myui.ParseSVG([]byte(art.SvgMarkup)); err == nil && parsed != nil {
						myui.Image(parsed).Style(style.Width(320), style.Height(160))
						return
					}
					if rgba, err := gfx.RenderSVGToRGBA(art.SvgMarkup, 320, 160); err == nil && rgba != nil {
						myui.Text("SVG rasterized (320×160)").Style(
							design.FontSans(),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
						return
					}
					myui.Text("SVG preview unavailable").Style(
						design.FontSans(),
						style.FontSize(12),
						style.TextColor(p.Muted),
					)
				})
			})

			if art.Steps != nil && len(*art.Steps) > 0 {
				myui.Row().Style(style.Padding(8), style.Gap(6), style.Wrap(true)).Children(func() {
					for _, st := range *art.Steps {
						design.Tag(fmt.Sprintf("%d. %s", st.Step, st.Title), design.TagToneInfo, p)
					}
				})
			}
		})
}

func renderMotionSceneBlock(p design.Palette, ctx *DocContext, blk protocol.DocBlock) {
	if blk.Kind.MotionScene == nil {
		return
	}
	ms := blk.Kind.MotionScene
	showScript := myui.NewSignal(false)
	title := locales.NotesMotionBlock()
	if ms.Title != nil && strings.TrimSpace(*ms.Title) != "" {
		title = strings.TrimSpace(*ms.Title)
	}
	posterTime := 0.0
	if ms.PosterTimeSecs != nil {
		posterTime = float64(*ms.PosterTimeSecs)
	}
	var posterBM *myui.Bitmap
	var compileErr error
	if strings.TrimSpace(ms.Source) != "" {
		var proj *motion.Project
		proj, compileErr = motion.CompileProjectSource(context.Background(), "", "block.tsx", ms.Source)
		if compileErr == nil && proj != nil {
			if rgba, rerr := proj.RenderThumb(posterTime, 360, 200); rerr == nil && rgba != nil {
				posterBM = myui.NewBitmap(rgba)
			}
			proj.Close()
		}
	}

	myui.Column().
		Label("block-motionScene-"+blk.ID).
		Style(
			style.Width(style.Percent(100)),
			style.Radius(8),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Background(p.Page),
			style.Overflow(style.Clip),
		).
		Children(func() {
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.PaddingX(10),
					style.PaddingY(6),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Background(p.Side),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(6)).Children(func() {
						design.Tag("Motion", design.TagToneInfo, p)
						myui.Text(title).Style(
							design.FontSans(),
							style.FontSize(12.5),
							style.FontWeight(design.FontWeightMedium),
							style.TextColor(p.Ink),
						)
						if ms.DurationSecs != nil {
							myui.Text(fmt.Sprintf("%.1fs", float64(*ms.DurationSecs))).Style(
								design.FontMono(),
								style.FontSize(11),
								style.TextColor(p.Muted),
							)
						}
					})
					design.ActionButton("Script", design.ButtonSecondary, p).
						Label("motion-toggle-"+blk.ID).
						Style(style.Height(24), style.PaddingX(8)).
						OnClick(func() { showScript.Set(!showScript.Peek()) })
				})

			myui.Dynamic(func() {
				if showScript.Get() {
					myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8)).Children(func() {
						myui.Text(ms.Source).Style(
							design.FontMono(),
							style.FontSize(11),
							style.TextColor(p.CodeInk),
						)
					})
					return
				}
				myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8)).Children(func() {
					if posterBM != nil {
						bm := posterBM
						myui.Box().
							Style(style.Width(360), style.Height(200), style.Radius(6), style.Overflow(style.Clip)).
							Draw(func(painter *myui.Painter, r myui.Rect) {
								painter.Image(bm, r, myui.Contain)
							})
						return
					}
					msg := locales.NotesMotionStage()
					if compileErr != nil {
						msg = compileErr.Error()
					}
					myui.Text(msg).Style(
						design.FontSans(),
						style.FontSize(12),
						style.TextColor(p.Muted),
					)
				})
			})
		})
}
