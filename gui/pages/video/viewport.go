package video

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"

	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
	"vibevalley.dev/vibevalley/pkg/motion"
)

const (
	viewportFitPaddingPx   float32 = 16.0
	viewportClickDragMaxPx float32 = 4.0
)

// ComputePictureRect computes the fitted, filled, or scaled+panned picture rectangle
// inside container, preserving the film's aspect ratio (1:1 port of Motion viewport.rs).
func ComputePictureRect(container myui.Rect, aspectW, aspectH float32, zoomMode string, panX, panY float32) myui.Rect {
	cw := max(float32(1), container.W)
	ch := max(float32(1), container.H)
	if aspectW <= 0 {
		aspectW = 1920
	}
	if aspectH <= 0 {
		aspectH = 1080
	}
	srcAspect := max(float32(0.01), aspectW/aspectH)

	mode := strings.TrimSpace(strings.ToLower(zoomMode))
	switch mode {
	case "", "fit":
		availW := max(float32(16), cw-viewportFitPaddingPx*2)
		availH := max(float32(16), ch-viewportFitPaddingPx*2)
		var dw, dh float32
		if availW/availH > srcAspect {
			dh = availH
			dw = availH * srcAspect
		} else {
			dw = availW
			dh = availW / srcAspect
		}
		ox := float32(math.Round(float64(container.X + (cw-dw)*0.5)))
		oy := float32(math.Round(float64(container.Y + (ch-dh)*0.5)))
		return myui.Rect{X: ox, Y: oy, W: float32(math.Round(float64(dw))), H: float32(math.Round(float64(dh)))}
	case "fill":
		var dw, dh float32
		if cw/ch > srcAspect {
			dw = cw
			dh = cw / srcAspect
		} else {
			dh = ch
			dw = ch * srcAspect
		}
		ox := float32(math.Round(float64(container.X + (cw-dw)*0.5)))
		oy := float32(math.Round(float64(container.Y + (ch-dh)*0.5)))
		return myui.Rect{X: ox, Y: oy, W: float32(math.Round(float64(dw))), H: float32(math.Round(float64(dh)))}
	default:
		scale := parseViewportScale(mode)
		dw := aspectW * scale
		dh := aspectH * scale
		px, py := clampViewportPan(panX, panY, cw, ch, dw, dh)
		ox := float32(math.Round(float64(container.X + (cw-dw)*0.5 + px)))
		oy := float32(math.Round(float64(container.Y + (ch-dh)*0.5 + py)))
		return myui.Rect{X: ox, Y: oy, W: float32(math.Round(float64(dw))), H: float32(math.Round(float64(dh)))}
	}
}

func parseViewportScale(mode string) float32 {
	trimmed := strings.TrimSuffix(strings.TrimSpace(mode), "%")
	var pct float64
	if _, err := fmt.Sscanf(trimmed, "%f", &pct); err == nil && pct > 0 {
		s := float32(pct / 100.0)
		return max(float32(0.25), min(float32(4.0), s))
	}
	return 1.0
}

func clampViewportPan(panX, panY, cw, ch, pw, ph float32) (float32, float32) {
	maxX := max(float32(40), float32(math.Abs(float64(pw-cw)))*0.5+min(pw, cw)*0.35)
	maxY := max(float32(40), float32(math.Abs(float64(ph-ch)))*0.5+min(ph, ch)*0.35)
	return max(-maxX, min(maxX, panX)), max(-maxY, min(maxY, panY))
}

func isFullPageOutlineNode(n motion.OutlineItem, pageW, pageH float64) bool {
	return math.Abs(n.X) < 0.5 && math.Abs(n.Y) < 0.5 &&
		math.Abs(n.W-pageW) < 0.5 && math.Abs(n.H-pageH) < 0.5
}

// HitTestOutlineNode picks the smallest-area visible non-full-page node containing (pageX, pageY),
// tie-breaking by deepest depth (1:1 port of Motion viewport.rs hit_test_nodes).
func HitTestOutlineNode(rows []motion.OutlineItem, pageW, pageH, pageX, pageY float64) *motion.OutlineItem {
	var best *motion.OutlineItem
	bestArea := math.Inf(1)
	for i := range rows {
		n := rows[i]
		if n.W <= 0 || n.H <= 0 || isFullPageOutlineNode(n, pageW, pageH) {
			continue
		}
		if pageX < n.X || pageX > n.X+n.W || pageY < n.Y || pageY > n.Y+n.H {
			continue
		}
		area := n.W * n.H
		if best == nil || area < bestArea-1e-3 || (math.Abs(area-bestArea) <= 1e-3 && n.Depth > best.Depth) {
			cp := n
			best = &cp
			bestArea = area
		}
	}
	return best
}

func stageWellColor(dark bool) style.Color {
	if dark {
		return style.RGB(17, 16, 15)
	}
	return style.RGB(244, 242, 238)
}

func paintDashedRect(p *myui.Painter, r myui.Rect, strokeW float32, col style.Color, dash, gap float32) {
	var path myui.Path
	path.MoveTo(r.X, r.Y)
	path.LineTo(r.X+r.W, r.Y)
	path.LineTo(r.X+r.W, r.Y+r.H)
	path.LineTo(r.X, r.Y+r.H)
	path.Close()
	dashed := path.Dash(0, dash, gap)
	p.StrokePath(dashed, strokeW, col)
}

var (
	canvasMono10Attr  = style.Of(design.FontMono(), style.FontSize(10), style.FontWeight(design.FontWeightMedium))
	canvasMono95Attr  = style.Of(design.FontMono(), style.FontSize(9.5), style.FontWeight(design.FontWeightMedium))
	canvasSans105Attr = style.Of(design.FontSans(), style.FontSize(10.5), style.FontWeight(design.FontWeightMedium))
)

func paintViewportTag(p *myui.Painter, text string, x, y float32, bg, fg style.Color) {
	if text == "" {
		return
	}
	layout := p.ShapeText(text, canvasMono10Attr, 320)
	tw := layout.Width
	if tw < 12 {
		tw = float32(len(text)) * 6.2
	}
	pill := myui.Rect{X: x, Y: y, W: tw + 10, H: 18}
	p.Fill(pill, bg, 4)
	p.Text(layout, x+5, y+2.5, fg)
}

func activeOutlineItems(proj *motionCatalogEntry, tEval float64) []motion.OutlineItem {
	if proj == nil {
		return nil
	}
	mp := proj.motionProject()
	if mp == nil {
		return nil
	}
	return mp.OutlineAt(tEval)
}

func renderStudioViewport(
	p design.Palette,
	s *shell.Shell,
	st *Page,
	proj *motionCatalogEntry,
) {
	var (
		lastContainer myui.Rect
		lastPic       myui.Rect
		dragging      bool
		dragStartX    float32
		dragStartY    float32
		startPanX     float32
		startPanY     float32
		movedPan      bool
		lastClickAt   time.Time
	)

	stageBG := stageWellColor(p.Dark)
	readViewState := func() (playing bool, zoomMode string, showBoxes, showIDs, showSafe bool, selectedNodeID string, panX, panY float32, frameW, frameH, outlineW, outlineH float32) {
		tc := &st.transport
		tc.mu.Lock()
		playing = tc.playingLocked()
		zoomMode = tc.ZoomMode
		showBoxes = tc.ShowBoxes
		showIDs = tc.ShowIDs
		showSafe = tc.ShowSafe
		panX, panY = tc.PanX, tc.PanY
		tc.mu.Unlock()
		selectedNodeID = st.selectedNodeFast()
		frameW = float32(max(1, proj.Width))
		frameH = float32(max(1, proj.Height))
		outlineW, outlineH = bundleStageDims(proj)
		return
	}

	myui.Box().
		Label("video-motion-stage-frame").
		Style(
			style.Grow(1),
			style.MinHeight(0),
			style.Width(style.Percent(100)),
			style.Radius(10),
			style.Background(stageBG),
			style.BorderWidth(1),
			style.BorderColor(p.Line),
			style.Overflow(style.Clip),
		).
		OnScroll(func(ev myui.ScrollEvent) bool {
			_, zoomMode, _, _, _, _, _, _, frameW, frameH, _, _ := readViewState()
			if ev.Mods&(myui.Cmd|myui.Ctrl) != 0 && ev.DY != 0 {
				steps := []string{"50%", "fit", "100%", "200%"}
				curIdx := 1
				for i, m := range steps {
					if strings.EqualFold(zoomMode, m) {
						curIdx = i
						break
					}
				}
				nextIdx := curIdx
				if ev.DY < 0 && curIdx < len(steps)-1 {
					nextIdx = curIdx + 1
				} else if ev.DY > 0 && curIdx > 0 {
					nextIdx = curIdx - 1
				}
				if nextIdx != curIdx {
					st.transport.mu.Lock()
					st.transport.ZoomMode = steps[nextIdx]
					if steps[nextIdx] == "fit" {
						st.transport.PanX, st.transport.PanY = 0, 0
					}
					st.transport.mu.Unlock()
					st.bumpDomains(s, VideoDomainTimeline)
					st.RepaintPlayhead()
				}
				return true
			}
			if zoomMode == "" || zoomMode == "fit" || zoomMode == "fill" {
				return false
			}
			scale := parseViewportScale(zoomMode)
			st.transport.mu.Lock()
			nx, ny := clampViewportPan(st.transport.PanX+ev.DX, st.transport.PanY+ev.DY, lastContainer.W, lastContainer.H, frameW*scale, frameH*scale)
			st.transport.PanX, st.transport.PanY = nx, ny
			st.transport.mu.Unlock()
			st.RepaintPlayhead()
			return true
		}).
		OnPointer(func(ev myui.PointerEvent) {
			_, zoomMode, showBoxes, showIDs, _, _, _, _, frameW, frameH, outlineW, outlineH := readViewState()
			switch ev.Kind {
			case myui.PointerPress:
				if ev.Button != 0 {
					return
				}
				dragging = true
				movedPan = false
				dragStartX = ev.X
				dragStartY = ev.Y
				st.transport.mu.Lock()
				startPanX = st.transport.PanX
				startPanY = st.transport.PanY
				st.transport.mu.Unlock()
			case myui.PointerMove:
				if !dragging || ev.Button != 0 {
					return
				}
				dx := ev.X - dragStartX
				dy := ev.Y - dragStartY
				if float32(math.Hypot(float64(dx), float64(dy))) < viewportClickDragMaxPx {
					return
				}
				if zoomMode == "" || zoomMode == "fit" || zoomMode == "fill" {
					return
				}
				movedPan = true
				scale := parseViewportScale(zoomMode)
				nx, ny := clampViewportPan(startPanX+dx, startPanY+dy, lastContainer.W, lastContainer.H, frameW*scale, frameH*scale)
				st.transport.mu.Lock()
				st.transport.PanX = nx
				st.transport.PanY = ny
				st.transport.mu.Unlock()
				st.RepaintPlayhead()
			case myui.PointerRelease:
				if !dragging {
					return
				}
				dragging = false
				if movedPan {
					return
				}
				if lastPic.W <= 1 || lastPic.H <= 1 {
					return
				}
				picLocalX := lastPic.X - lastContainer.X
				picLocalY := lastPic.Y - lastContainer.Y
				if ev.X < picLocalX || ev.X > picLocalX+lastPic.W || ev.Y < picLocalY || ev.Y > picLocalY+lastPic.H {
					return
				}
				now := time.Now()
				if !lastClickAt.IsZero() && now.Sub(lastClickAt) < 280*time.Millisecond {
					lastClickAt = time.Time{}
					st.transport.mu.Lock()
					if strings.EqualFold(st.transport.ZoomMode, "fit") || st.transport.ZoomMode == "" {
						st.transport.ZoomMode = "100%"
					} else {
						st.transport.ZoomMode = "fit"
						st.transport.PanX, st.transport.PanY = 0, 0
					}
					st.transport.mu.Unlock()
					st.bumpDomains(s, VideoDomainTimeline)
					st.RepaintPlayhead()
					return
				}
				lastClickAt = now

				if !showBoxes && !showIDs && ev.Mods&(myui.Alt|myui.Cmd) == 0 {
					st.TogglePlay(s)
					return
				}

				pageX := float64((ev.X-picLocalX)/lastPic.W) * float64(outlineW)
				pageY := float64((ev.Y-picLocalY)/lastPic.H) * float64(outlineH)
				tNow, _, _ := st.LivePlayhead()
				items := activeOutlineItems(proj, tNow)
				hit := HitTestOutlineNode(items, float64(outlineW), float64(outlineH), pageX, pageY)
				st.mu.Lock()
				if hit != nil {
					st.setSelectedNodeLocked(hit.ID)
					st.layout.OpenTab("inspector")
					if st.PropFillInput != nil {
						st.PropFillInput.Set(hit.FillHex)
					}
					if st.PropTextInput != nil {
						st.PropTextInput.Set(hit.Summary)
					}
				} else {
					st.setSelectedNodeLocked("")
				}
				st.mu.Unlock()
				st.bumpDomains(s, VideoDomainInspector|VideoDomainChrome)
				st.RepaintPlayhead()
			}
		}).
		Children(func() {
			myui.Box().
				Label("motion-host").
				Ref(&st.transport.stageEl).
				Style(
					style.Grow(1),
					style.Width(style.Percent(100)),
					style.Height(style.Percent(100)),
					style.Overflow(style.Clip),
				).
				Draw(func(painter *myui.Painter, viewport myui.Rect) {
				drawStart := time.Now()
				lastContainer = viewport
				livePlaying, zoomMode, showBoxes, showIDs, showSafe, selectedNodeID, panX, panY, frameW, frameH, outlineW, outlineH := readViewState()
				liveScrubbing := st.IsScrubbing()
				var tEval float64
				if livePlaying {
					tEval, livePlaying = st.AdvancePlaybackTick(s, proj)
				} else {
					tEval, _, _ = st.LivePlayhead()
				}

				painter.Fill(viewport, stageBG, 0)
				pic := ComputePictureRect(viewport, frameW, frameH, zoomMode, panX, panY)
				lastPic = pic

				radius := float32(8)
				if strings.EqualFold(zoomMode, "fill") {
					radius = 0
				}
				if radius > 0 {
					shadowCol := p.Ink.Alpha(0.08)
					if p.Dark {
						shadowCol = style.RGB(0, 0, 0).Alpha(0.38)
					}
					painter.Fill(myui.Rect{X: pic.X, Y: pic.Y + 4, W: pic.W, H: pic.H}, shadowCol, radius+2)
				}

				mp := proj.motionProject()

				hasWindow := s != nil && s.Host != nil && s.Host.MainWindow() != nil
				painter.Clip(pic, radius, func() {
					if mp != nil {
						if (livePlaying || liveScrubbing) && hasWindow {
							lookahead := tEval
							if livePlaying {
								lookahead = st.NextPlaybackLookahead(tEval, proj)
							}
							var notify func()
							if liveScrubbing && !livePlaying {
								notify = func() {
									if s != nil && s.Host != nil && s.Host.MainWindow() != nil {
										s.Host.Update(st.RepaintPlayhead)
									}
								}
							}
							mp.PaintPlayback(painter, pic, tEval, lookahead, notify)
						} else {
							mp.Paint(painter, pic, tEval)
						}
					}
				})
				painter.Border(pic, p.LineStrong, 1, radius)

				st.RecordStageDrawDuration(time.Since(drawStart))
				if livePlaying && !design.MotionDisabled() {
					st.SchedulePlaybackRepaint(s, painter, proj)
				}

				if showSafe {
					ax, ay := pic.W*0.05, pic.H*0.05
					paintDashedRect(painter, myui.Rect{X: pic.X + ax, Y: pic.Y + ay, W: pic.W - 2*ax, H: pic.H - 2*ay}, 1, p.WarnInk.Alpha(0.70), 6, 4)
					tx, ty := pic.W*0.10, pic.H*0.10
					paintDashedRect(painter, myui.Rect{X: pic.X + tx, Y: pic.Y + ty, W: pic.W - 2*tx, H: pic.H - 2*ty}, 1, p.Water.Alpha(0.65), 4, 4)
				}

				if showBoxes || showIDs || selectedNodeID != "" {
					items := activeOutlineItems(proj, tEval)
					sx := pic.W / outlineW
					sy := pic.H / outlineH
					var selItem *motion.OutlineItem
					for i := range items {
						n := items[i]
						if n.W <= 0 || n.H <= 0 || isFullPageOutlineNode(n, float64(outlineW), float64(outlineH)) {
							continue
						}
						nr := myui.Rect{
							X: pic.X + float32(n.X)*sx,
							Y: pic.Y + float32(n.Y)*sy,
							W: float32(n.W) * sx,
							H: float32(n.H) * sy,
						}
						if n.ID == selectedNodeID {
							cp := n
							selItem = &cp
							continue
						}
						if showBoxes {
							painter.Border(nr, p.Accent.Alpha(0.45), 1, 2)
						}
						if showIDs && nr.W >= 24 && nr.H >= 16 {
							paintViewportTag(painter, n.ID, nr.X+2, nr.Y+2, p.Elevated.Alpha(0.88), p.Ink)
						}
					}
					if selItem != nil {
						sr := myui.Rect{
							X: pic.X + float32(selItem.X)*sx,
							Y: pic.Y + float32(selItem.Y)*sy,
							W: float32(selItem.W) * sx,
							H: float32(selItem.H) * sy,
						}
						painter.Border(sr, p.Accent, 1.5, 2)
						corners := [4][2]float32{
							{sr.X, sr.Y},
							{sr.X + sr.W, sr.Y},
							{sr.X, sr.Y + sr.H},
							{sr.X + sr.W, sr.Y + sr.H},
						}
						for _, c := range corners {
							hr := myui.Rect{X: c[0] - 3, Y: c[1] - 3, W: 6, H: 6}
							painter.Fill(hr, p.Elevated, 1.5)
							painter.Border(hr, p.Accent, 1.2, 1.5)
						}
						tagY := sr.Y - 22
						if tagY < viewport.Y+6 {
							tagY = sr.Y + 4
						}
						tagLabel := fmt.Sprintf("%s · %s  %.0f×%.0f", selItem.Kind, selItem.ID, selItem.W, selItem.H)
						paintViewportTag(painter, tagLabel, max(viewport.X+6, sr.X), tagY, p.Accent, p.OnAccent)
					}
				}
			})

			myui.Dynamic(func() {
				st.trackDomains(s, VideoDomainTimeline)
				_, zoomMode, _, _, _, _, _, _, _, _, _, _ := readViewState()
				if zoomMode != "" && zoomMode != "fit" {
					myui.Box().
						Style(
							style.Position(style.Absolute),
							style.Right(12),
							style.Bottom(12),
						).
						Children(func() {
							design.ActionButtonWithIcon("wbFit", strings.ToUpper(zoomMode)+" · Fit", design.ButtonSecondary, p).
								Label("video-viewport-reset-fit").
								Style(style.Height(24), style.PaddingX(8)).
								OnClick(func() {
									st.transport.mu.Lock()
									st.transport.ZoomMode = "fit"
									st.transport.PanX = 0
									st.transport.PanY = 0
									st.transport.mu.Unlock()
									st.bumpDomains(s, VideoDomainTimeline)
									st.RepaintPlayhead()
								})
						})
				}
			})
		})
}
