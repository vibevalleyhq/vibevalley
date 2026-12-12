package blockeditor

import (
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
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Align(style.Center),
					style.Justify(style.SpaceBetween),
					style.Opacity(0),
					style.GroupHover(style.Opacity(1)),
				).
				Children(func() {
					kindLabel := string(m.MediaKind)
					if kindLabel == "" {
						kindLabel = "media"
					}
					design.Tag(kindLabel, design.TagToneNeutral, p)
					if m.MediaKind == protocol.MediaKindImage && ctx != nil && ctx.OnOpenLightbox != nil {
						design.ActionButton("Review", design.ButtonSecondary, p).
							Label("media-lightbox-"+blk.ID).
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(func() { ctx.OnOpenLightbox(blk.ID, resolved, caption) })
					}
				})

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
