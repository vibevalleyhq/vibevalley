package blockeditor

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/diagram"
	"vibevalley.dev/vibevalley/gui/components/biz/rich"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/internal/protocol"
	"vibevalley.dev/vibevalley/kit/chart"
	"vibevalley.dev/vibevalley/kit/dolly"
	"vibevalley.dev/vibevalley/kit/gfx"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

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
	payload := map[string]any{
		"type":       kind,
		"categories": c.Labels,
		"series":     series,
	}
	if c.Title != nil && strings.TrimSpace(*c.Title) != "" {
		payload["title"] = *c.Title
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
		Label("block-chart-" + blk.ID).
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
						components.Tag(string(ch.Kind), components.TagToneInfo, p)
						myui.Text(title).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
					})
					myui.Row().Style(style.Gap(4)).Children(func() {
						if !ctx.ReadOnly && ctx.OnUpdateBlock != nil {
							for _, k := range protocol.AllChartKinds {
								ck := k
								bk := components.ButtonGhost
								if ch.Kind == ck {
									bk = components.ButtonSecondary
								}
								components.ActionButton(string(ck), bk, p).
									Label("chart-kind-" + blk.ID + "-" + string(ck)).
									Style(style.Height(20), style.PaddingX(6)).
									OnClick(func() {
										next := cur
										cp := *ch
										cp.Kind = ck
										next.Kind.Chart = &cp
										ctx.OnUpdateBlock(next)
									})
							}
						}
						components.ActionButton("Spec", components.ButtonSecondary, p).
							Label("chart-toggle-spec-" + blk.ID).
							Style(style.Height(22), style.PaddingX(8)).
							OnClick(func() { showSpec.Set(!showSpec.Peek()) })
					})
				})

			myui.Dynamic(func() {
				if showSpec.Get() {
					myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8)).Children(func() {
						inp := myui.TextAreaBase(specDraft)
						inp.Label("chart-spec-editor-" + blk.ID)
						inp.Lines(4, 12)
						inp.Style(
							style.Width(style.Percent(100)),
							style.Font(design.DefaultTypography.Mono),
							style.FontSize(11.5),
							style.TextColor(p.CodeInk),
						)
					})
					return
				}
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
						style.Font(design.DefaultTypography.Sans),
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
		Label("block-diagram-" + blk.ID).
		Style(style.Width(style.Percent(100)), style.Gap(4)).
		Children(func() {
			if dg.Title != nil && strings.TrimSpace(*dg.Title) != "" {
				myui.Row().Style(style.Align(style.Center), style.Justify(style.SpaceBetween)).Children(func() {
					myui.Text(strings.TrimSpace(*dg.Title)).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(13),
						style.FontWeight(600),
						style.TextColor(p.Ink),
					)
					if !ctx.ReadOnly {
						components.ActionButton(locales.CommonEdit(), components.ButtonGhost, p).
							Label("diagram-edit-" + blk.ID).
							Style(style.Height(22), style.PaddingX(6)).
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

			myui.Dynamic(func() {
				if editing.Get() {
					inp := myui.TextAreaBase(draft)
					inp.Label("diagram-source-input-" + blk.ID)
					inp.Lines(3, 12)
					inp.Style(
						style.Width(style.Percent(100)),
						style.Font(design.DefaultTypography.Mono),
						style.FontSize(12),
						style.TextColor(p.CodeInk),
						style.Background(p.Side),
						style.Padding(8),
						style.Radius(6),
						style.BorderWidth(1),
						style.BorderColor(p.Accent),
					)
					return
				}
				diagram.Preview(p, diagram.PreviewProps{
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
		Label("block-math-" + blk.ID).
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
					badge := "LaTeX"
					if !display {
						badge = "Inline Math"
					}
					components.Tag(badge, components.TagToneInfo, p)
					if !ctx.ReadOnly {
						components.ActionButton(locales.CommonEdit(), components.ButtonGhost, p).
							Label("math-edit-" + blk.ID).
							Style(style.Height(22), style.PaddingX(6)).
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

			myui.Dynamic(func() {
				if editing.Get() {
					inp := myui.TextAreaBase(draft)
					inp.Label("math-input-" + blk.ID)
					inp.Lines(2, 6)
					inp.Style(
						style.Width(style.Percent(100)),
						style.Font(design.DefaultTypography.Mono),
						style.FontSize(13),
						style.TextColor(p.CodeInk),
					)
					return
				}
				fontSize := float32(16)
				if !display {
					fontSize = 14
				}
				myui.Box().
					Style(style.Width(style.Percent(100)), style.PaddingY(6), style.Align(style.Center)).
					Children(func() {
						myui.Text(formatMathDisplay(expr)).Style(
							style.Font(design.DefaultTypography.Mono),
							style.FontSize(fontSize),
							style.FontWeight(500),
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
		Label("block-kpi-" + blk.ID).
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
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(11.5),
							style.FontWeight(500),
							style.TextColor(p.Muted),
						)
						myui.Text(it.Value).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(22),
							style.FontWeight(600),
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
									style.Font(design.DefaultTypography.Sans),
									style.FontSize(11),
									style.FontWeight(600),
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
		Label("block-compare-" + blk.ID).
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
					style.Font(design.DefaultTypography.Sans),
					style.FontSize(13),
					style.FontWeight(600),
					style.TextColor(p.Ink),
				)
				if len(pins) > 0 {
					components.Tag(fmt.Sprintf("%d pins", len(pins)), components.TagToneInfo, p)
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
		Label("compare-" + side + "-" + blockID).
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
			components.Tag(label, components.TagToneInfo, p)
			val := resolved
			if val == "" {
				val = "No asset"
			}
			myui.Text(val).Style(
				style.Font(design.DefaultTypography.Mono),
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
		Label("block-svgArtifact-" + blk.ID).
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
						components.Tag("SVG", components.TagToneInfo, p)
						myui.Text(title).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
					})
					components.ActionButton("Source", components.ButtonSecondary, p).
						Label("svg-toggle-" + blk.ID).
						Style(style.Height(22), style.PaddingX(8)).
						OnClick(func() { showSource.Set(!showSource.Peek()) })
				})

			myui.Dynamic(func() {
				if showSource.Get() {
					myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8)).Children(func() {
						myui.Text(art.SvgMarkup).Style(
							style.Font(design.DefaultTypography.Mono),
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
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12),
							style.TextColor(p.Muted),
						)
						return
					}
					myui.Text("SVG preview unavailable").Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Muted),
					)
				})
			})

			if art.Steps != nil && len(*art.Steps) > 0 {
				myui.Row().Style(style.Padding(8), style.Gap(6), style.Wrap(true)).Children(func() {
					for _, st := range *art.Steps {
						components.Tag(fmt.Sprintf("%d. %s", st.Step, st.Title), components.TagToneInfo, p)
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
	title := locales.NotesDollyMotionBlock()
	if ms.Title != nil && strings.TrimSpace(*ms.Title) != "" {
		title = strings.TrimSpace(*ms.Title)
	}
	spec, _, specErr := dolly.ValidateSource(ms.Source)
	posterTime := 0.0
	if ms.PosterTimeSecs != nil {
		posterTime = float64(*ms.PosterTimeSecs)
	}
	var posterSVG string
	if specErr == nil && spec != nil {
		if svg, err := dolly.EvaluateFrame(spec, posterTime, p.Dark); err == nil {
			posterSVG = svg
		}
	}

	myui.Column().
		Label("block-motionScene-" + blk.ID).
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
						components.Tag("Dolly", components.TagToneInfo, p)
						myui.Text(title).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(12.5),
							style.FontWeight(600),
							style.TextColor(p.Ink),
						)
						if ms.DurationSecs != nil {
							myui.Text(fmt.Sprintf("%.1fs", float64(*ms.DurationSecs))).Style(
								style.Font(design.DefaultTypography.Mono),
								style.FontSize(11),
								style.TextColor(p.Muted),
							)
						}
					})
					components.ActionButton("Script", components.ButtonSecondary, p).
						Label("dolly-toggle-" + blk.ID).
						Style(style.Height(22), style.PaddingX(8)).
						OnClick(func() { showScript.Set(!showScript.Peek()) })
				})

			myui.Dynamic(func() {
				if showScript.Get() {
					myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8)).Children(func() {
						myui.Text(ms.Source).Style(
							style.Font(design.DefaultTypography.Mono),
							style.FontSize(11),
							style.TextColor(p.CodeInk),
						)
					})
					return
				}
				myui.Box().Style(style.Width(style.Percent(100)), style.Padding(8)).Children(func() {
					if posterSVG != "" {
						if parsed, err := myui.ParseSVG([]byte(posterSVG)); err == nil && parsed != nil {
							myui.Image(parsed).Style(style.Width(360), style.Height(200))
							return
						}
					}
					msg := locales.NotesDolly2dStage()
					if specErr != nil {
						msg = specErr.Error()
					}
					myui.Text(msg).Style(
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(12),
						style.TextColor(p.Muted),
					)
				})
			})
		})
}
