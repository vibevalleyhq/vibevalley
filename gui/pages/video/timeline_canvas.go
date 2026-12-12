package video

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
)

const (
	tlGutterLeft   float32 = 48.0
	tlMarginRight  float32 = 16.0
	tlRulerBaseY   float32 = 24.5
	tlPictureY     float32 = 30.0
	tlPictureH     float32 = 20.0
	tlScenesY      float32 = 56.0
	tlScenesH      float32 = 24.0
	tlCuesY        float32 = 86.0
	tlCuesH        float32 = 14.0
	tlAudioY       float32 = 106.0
	tlAudioH       float32 = 40.0
	tlSnapThreshPt float64 = 6.0
)

// RulerStep picks the cleanest adaptive ruler interval (0.25s..120s) targeting ~spacingPx between labels.
func RulerStep(duration, spanPx, spacingPx float64) float64 {
	steps := []float64{0.25, 0.5, 1.0, 2.0, 5.0, 10.0, 15.0, 30.0, 60.0, 120.0}
	if duration <= 0 || spanPx <= 1 {
		return 1.0
	}
	for _, step := range steps {
		if spanPx/(duration/step) >= spacingPx {
			return step
		}
	}
	return 120.0
}

// PackSceneRows packs overlapping scene tracks into minimal non-overlapping sub-rows.
func PackSceneRows(scenes []SceneTrack) ([]int, int) {
	rowEnds := make([]float64, 0, 2)
	rows := make([]int, len(scenes))
	for i, sc := range scenes {
		end := sc.StartSecs + math.Max(0.05, sc.DurationSecs)
		placed := -1
		for r, re := range rowEnds {
			if re <= sc.StartSecs+1e-6 {
				rowEnds[r] = end
				placed = r
				break
			}
		}
		if placed < 0 {
			placed = len(rowEnds)
			rowEnds = append(rowEnds, end)
		}
		rows[i] = placed
	}
	return rows, max(1, len(rowEnds))
}

// DBLevel converts a linear amplitude peak into perceptual loudness [0, 1] over -48dB..0dB.
func DBLevel(peak float32) float32 {
	a := math.Abs(float64(peak))
	if a < 1e-6 || math.IsNaN(a) {
		return 0
	}
	v := (20.0*math.Log10(a) + 48.0) / 48.0
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return float32(v)
}

// SnapTimelineSecs snaps rawSecs to the nearest scene boundary or keyframe within thresholdPt pixels.
func SnapTimelineSecs(rawSecs float64, scenes []SceneTrack, keyframes []KeyframeItem, duration, spanPx, thresholdPt float64) (float64, bool) {
	if duration <= 0 || spanPx <= 1 || thresholdPt <= 0 {
		return rawSecs, false
	}
	rawX := (rawSecs / duration) * spanPx
	best := rawSecs
	bestDist := thresholdPt
	snapped := false
	check := func(target float64) {
		if target < 0 || target > duration || math.IsNaN(target) {
			return
		}
		dist := math.Abs((target/duration)*spanPx - rawX)
		if dist <= bestDist {
			bestDist = dist
			best = target
			snapped = true
		}
	}
	check(0)
	check(duration)
	for _, sc := range scenes {
		check(sc.StartSecs)
		check(sc.StartSecs + sc.DurationSecs)
	}
	for _, kf := range keyframes {
		check(kf.TimeSecs)
	}
	return best, snapped
}

func formatRulerLabel(t, step float64) string {
	if step < 1.0 {
		return fmt.Sprintf("%.2fs", t)
	}
	whole := int(math.Round(math.Max(0, t)))
	return fmt.Sprintf("%d:%02d", whole/60, whole%60)
}

func voiceWaveColor(dark bool) style.Color {
	if dark {
		return style.RGB(106, 166, 220)
	}
	return style.RGB(44, 106, 163)
}

func renderProportionalTimelineCanvas(p design.Palette, props TimelineBarProps) {
	initSnap := props.liveSnapshot()
	hasAudio := len(initSnap.AudioTracks) > 0
	canvasH := float32(108)
	if hasAudio {
		canvasH = 152
	}

	var (
		lastRect    myui.Rect
		hoverX      float32 = -1
		hovering    bool
		scrubbing   bool
		draggingIn  bool
		draggingOut bool
		scrubTime   float64
		tlBoxEl     myui.Element
	)

	liveState := func() (float64, float32, bool) {
		if props.LivePlayhead != nil {
			return props.LivePlayhead()
		}
		sn := props.liveSnapshot()
		return sn.CurrentTime, sn.ScrollOffset, sn.Playing
	}

	trackMetrics := func(r myui.Rect, scrollIn float32, tlZoom float64) (shown, span, maxScroll, scroll float32) {
		if tlZoom < 1.0 {
			tlZoom = 1.0
		}
		shown = max(float32(1), r.W-tlGutterLeft-tlMarginRight)
		span = shown * float32(tlZoom)
		maxScroll = max(float32(0), span-shown)
		scroll = max(float32(0), min(maxScroll, scrollIn))
		return shown, span, maxScroll, scroll
	}

	seekAt := func(localX float32, snap, dragging bool) {
		cb := props.OnSeek
		if dragging && props.OnSeekDrag != nil {
			cb = props.OnSeekDrag
		}
		if cb == nil {
			return
		}
		sn := props.liveSnapshot()
		dur := math.Max(1.0, sn.DurationSecs)
		r := lastRect
		if r.W <= tlGutterLeft+tlMarginRight {
			r = myui.Rect{W: 900, H: canvasH}
		}
		_, scrollIn, _ := liveState()
		_, span, _, scroll := trackMetrics(r, scrollIn, sn.TimelineZoom)
		ratio := math.Max(0, math.Min(1, float64(localX-tlGutterLeft+scroll)/float64(max(float32(1), span))))
		t := ratio * dur
		if snap {
			if st, ok := SnapTimelineSecs(t, sn.Scenes, sn.Keyframes, dur, float64(span), tlSnapThreshPt); ok {
				t = st
			}
		}
		scrubTime = t
		cb(t)
	}

	box := myui.Box().
		Ref(&tlBoxEl).
		Label("video-scrub-bar").
		Style(
			style.Width(style.Percent(100)),
			style.Height(canvasH),
			style.Background(p.Page),
			style.Overflow(style.Clip),
			style.Cursor(style.CursorPointer),
		).
		OnScroll(func(ev myui.ScrollEvent) bool {
			if lastRect.W <= tlGutterLeft+tlMarginRight {
				return false
			}
			sn := props.liveSnapshot()
			dur := math.Max(1.0, sn.DurationSecs)
			tlZoom := max(1.0, sn.TimelineZoom)
			_, scrollIn, _ := liveState()
			shown, span, maxScroll, scroll := trackMetrics(lastRect, scrollIn, tlZoom)
			if ev.Mods&(myui.Cmd|myui.Ctrl) != 0 && props.OnWheelZoom != nil && ev.DY != 0 {
				cursorX := ev.X
				if cursorX < tlGutterLeft {
					cursorX = tlGutterLeft + shown*0.5
				}
				anchorRatio := math.Max(0, math.Min(1, float64(cursorX-tlGutterLeft+scroll)/float64(max(float32(1), span))))
				factor := math.Max(0.75, math.Min(1.35, math.Pow(1.008, -float64(ev.DY))))
				props.OnWheelZoom(factor, anchorRatio*dur, shown)
				return true
			}
			if tlZoom <= 1.0 {
				return false
			}
			delta := ev.DX
			if delta == 0 && ev.Mods&myui.Shift != 0 {
				delta = ev.DY
			}
			if delta == 0 {
				return false
			}
			nextScroll := max(float32(0), min(maxScroll, scroll-delta))
			if props.OnScrollTimeline != nil {
				props.OnScrollTimeline(nextScroll)
			} else if props.AutoFollowScroll != nil {
				props.AutoFollowScroll(nextScroll)
			}
			if tlBoxEl.Valid() {
				tlBoxEl.Repaint()
			}
			return true
		}).
		OnPointer(func(ev myui.PointerEvent) {
			sn := props.liveSnapshot()
			dur := math.Max(1.0, sn.DurationSecs)
			switch ev.Kind {
			case myui.PointerMove:
				hovering = true
				hoverX = ev.X
				if (draggingIn || draggingOut) && ev.Button == 0 {
					_, scrollIn, _ := liveState()
					_, span, _, scroll := trackMetrics(lastRect, scrollIn, sn.TimelineZoom)
					ratio := math.Max(0, math.Min(1, float64(ev.X-tlGutterLeft+scroll)/float64(max(float32(1), span))))
					t := ratio * dur
					if draggingIn && props.OnDragWorkIn != nil {
						props.OnDragWorkIn(t)
					} else if draggingOut && props.OnDragWorkOut != nil {
						props.OnDragWorkOut(t)
					}
					return
				}
				if scrubbing && ev.Button == 0 {
					seekAt(ev.X, ev.Mods&myui.Shift != 0, true)
				} else if tlBoxEl.Valid() {
					tlBoxEl.Repaint()
				}
			case myui.PointerPress:
				if ev.Button != 0 {
					return
				}
				if ev.X < tlGutterLeft {
					return
				}
				// Drag In/Out work-area bracket handles on the ruler.
				if sn.HasWorkRange && ev.Y <= tlRulerBaseY+4 {
					_, scrollIn, _ := liveState()
					_, span, _, scroll := trackMetrics(lastRect, scrollIn, sn.TimelineZoom)
					inX := tlGutterLeft - scroll + float32(math.Max(0, math.Min(1, sn.WorkInSecs/dur)))*span
					outX := tlGutterLeft - scroll + float32(math.Max(0, math.Min(1, sn.WorkOutSecs/dur)))*span
					if math.Abs(float64(ev.X-inX)) <= 8 && props.OnDragWorkIn != nil {
						draggingIn = true
						return
					}
					if math.Abs(float64(ev.X-outX)) <= 8 && props.OnDragWorkOut != nil {
						draggingOut = true
						return
					}
				}
				// Click in cues lane near a keyframe selects it.
				if ev.Y >= tlCuesY-4 && ev.Y <= tlCuesY+tlCuesH+4 && len(sn.Keyframes) > 0 && props.OnSelectKeyframe != nil {
					_, scrollIn, _ := liveState()
					_, span, _, scroll := trackMetrics(lastRect, scrollIn, sn.TimelineZoom)
					for _, kf := range sn.Keyframes {
						kx := tlGutterLeft - scroll + float32(kf.TimeSecs/dur)*span
						if math.Abs(float64(ev.X-kx)) <= 8 {
							props.OnSelectKeyframe(kf)
							if props.OnSeek != nil {
								props.OnSeek(kf.TimeSecs)
							}
							return
						}
					}
				}
				scrubbing = true
				seekAt(ev.X, ev.Mods&myui.Shift != 0, true)
			case myui.PointerRelease:
				draggingIn = false
				draggingOut = false
				if scrubbing {
					scrubbing = false
					if props.OnSeekEnd != nil {
						props.OnSeekEnd(scrubTime)
					}
				}
			}
		}).
		OnHover(func(h bool) {
			if !h {
				hovering = false
				hoverX = -1
				if tlBoxEl.Valid() {
					tlBoxEl.Repaint()
				}
			}
		}).
		Draw(func(painter *myui.Painter, r myui.Rect) {
			lastRect = r
			sn := props.liveSnapshot()
			dur := math.Max(1.0, sn.DurationSecs)
			tlZoom := max(1.0, sn.TimelineZoom)
			curTime, scrollIn, livePlaying := liveState()
			shown, span, maxScroll, scroll := trackMetrics(r, scrollIn, tlZoom)
			visLeft := r.X + tlGutterLeft
			visRight := r.X + r.W
			trackX0 := visLeft - scroll
			xOf := func(t float64) float32 {
				return trackX0 + float32(math.Max(0, math.Min(1, t/dur)))*span
			}
			playX := xOf(curTime)
			if tlZoom > 1.0 && livePlaying && !scrubbing && (playX > visRight-28 || playX < visLeft) {
				scroll = max(float32(0), min(maxScroll, float32(math.Max(0, math.Min(1, curTime/dur)))*span-shown*0.15))
				if props.AutoFollowScroll != nil {
					props.AutoFollowScroll(scroll)
				}
				trackX0 = visLeft - scroll
				playX = xOf(curTime)
			}
			rows, nRows := PackSceneRows(sn.Scenes)

			painter.Fill(r, p.Page, 0)

			// Sticky 48px left gutter + vector lane icons.
			gutterRect := myui.Rect{X: r.X, Y: r.Y, W: tlGutterLeft, H: r.H}
			painter.Fill(gutterRect, p.Side, 0)
			painter.Line(visLeft, r.Y, visLeft, r.Y+r.H, 1, p.Line)
			drawGutterIcon := func(icon string, cy float32, col style.Color) {
				ir := myui.Rect{X: r.X + (tlGutterLeft-13)*0.5, Y: r.Y + cy - 6.5, W: 13, H: 13}
				design.DrawIcon(painter, icon, ir, col)
			}
			drawGutterIcon("video", tlPictureY+tlPictureH*0.5, p.Faint)
			drawGutterIcon("catalog", tlScenesY+tlScenesH*0.5, p.Faint)
			drawGutterIcon("pin", tlCuesY+tlCuesH*0.5, p.Faint)
			if hasAudio {
				drawGutterIcon("audio", tlAudioY+tlAudioH*0.5, voiceWaveColor(p.Dark))
			}

			// Clipped proportional track area.
			trackClip := myui.Rect{X: visLeft, Y: r.Y, W: max(float32(1), r.W-tlGutterLeft), H: r.H}
			painter.Clip(trackClip, 0, func() {
				// 1. Adaptive Time Ruler
				rulerY := r.Y + tlRulerBaseY
				painter.Line(trackX0, rulerY, trackX0+span, rulerY, 1, p.Line)
				step := RulerStep(dur, float64(span), 100.0)
				for t := 0.0; t <= dur+1e-9; t += step {
					tx := xOf(t)
					if tx >= visLeft-80 && tx <= visRight+80 {
						lbl := formatRulerLabel(t, step)
						lay := painter.ShapeText(lbl, canvasMono10Attr, 80)
						lx := tx - lay.Width*0.5
						if t <= 1e-9 {
							lx = tx + 2
						} else if tx > trackX0+span-24 {
							lx = tx - lay.Width - 2
						}
						painter.Text(lay, lx, r.Y+5, p.Faint)
					}
					for k := range 5 {
						at := t + step*float64(k)/5.0
						if at > dur+1e-9 {
							break
						}
						ax := xOf(at)
						if ax < visLeft-4 || ax > visRight+4 {
							continue
						}
						th := float32(3.5)
						col := p.Ink.Alpha(0.14)
						if k == 0 {
							th = 6.5
							col = p.Ink.Alpha(0.34)
						}
						painter.Line(ax, rulerY-th, ax, rulerY, 1, col)
					}
				}

				// 2. Picture / Filmstrip Lane (Real rendered filmstrip tiles when available)
				picLane := myui.Rect{X: trackX0, Y: r.Y + tlPictureY, W: span, H: tlPictureH}
				painter.Fill(picLane, p.Side, 5)
				if len(sn.Filmstrip) > 0 {
					painter.Clip(picLane, 5, func() {
						nTiles := len(sn.Filmstrip)
						tw := span / float32(nTiles)
						for i, bm := range sn.Filmstrip {
							if bm == nil {
								continue
							}
							tx := trackX0 + float32(i)*tw
							if tx+tw < visLeft-2 || tx > visRight+2 {
								continue
							}
							painter.Image(bm, myui.Rect{X: tx, Y: r.Y + tlPictureY, W: tw + 0.5, H: tlPictureH}, myui.Cover)
							if i > 0 {
								painter.Line(tx, r.Y+tlPictureY, tx, r.Y+tlPictureY+tlPictureH, 1, p.Page.Alpha(0.35))
							}
						}
					})
				} else {
					tileCount := max(4, min(40, int(shown/44)))
					for i := 1; i < tileCount; i++ {
						tx := trackX0 + span*float32(i)/float32(tileCount)
						if tx >= visLeft && tx <= visRight {
							painter.Line(tx, r.Y+tlPictureY+3, tx, r.Y+tlPictureY+tlPictureH-3, 1, p.Line.Alpha(0.6))
						}
					}
				}
				playedW := max(float32(0), min(span, playX-trackX0))
				if playedW > 1 {
					painter.Fill(myui.Rect{X: trackX0, Y: r.Y + tlPictureY, W: playedW, H: tlPictureH}, p.Accent.Alpha(0.12), 5)
					painter.Line(trackX0, r.Y+tlPictureY+1, trackX0+playedW, r.Y+tlPictureY+1, 1.5, p.Accent.Alpha(0.75))
				}
				painter.Border(picLane, p.Line, 1, 5)

				// 2b. In/Out Work-Area Range Brackets & Dimmed Outside Curtains
				if sn.HasWorkRange {
					inX := xOf(sn.WorkInSecs)
					outX := xOf(sn.WorkOutSecs)
					if inX > trackX0 {
						painter.Fill(myui.Rect{X: trackX0, Y: r.Y + tlPictureY, W: max(float32(0), inX-trackX0), H: tlPictureH}, p.Page.Alpha(0.55), 0)
					}
					if outX < trackX0+span {
						painter.Fill(myui.Rect{X: outX, Y: r.Y + tlPictureY, W: max(float32(0), trackX0+span-outX), H: tlPictureH}, p.Page.Alpha(0.55), 0)
					}
					painter.Fill(myui.Rect{X: inX, Y: rulerY - 3, W: max(float32(2), outX-inX), H: 3}, p.Accent.Alpha(0.85), 1.5)
					// [ In-handle
					painter.Fill(myui.Rect{X: inX - 2, Y: r.Y + 4, W: 3, H: tlRulerBaseY - 2}, p.Accent, 1)
					painter.Fill(myui.Rect{X: inX - 2, Y: r.Y + 4, W: 7, H: 2.5}, p.Accent, 1)
					// ] Out-handle
					painter.Fill(myui.Rect{X: outX - 1, Y: r.Y + 4, W: 3, H: tlRulerBaseY - 2}, p.Accent, 1)
					painter.Fill(myui.Rect{X: outX - 5, Y: r.Y + 4, W: 7, H: 2.5}, p.Accent, 1)
				}

				// 3. Proportional Packed Scenes Lane
				for k, sc := range sn.Scenes {
					a := xOf(sc.StartSecs)
					b := xOf(sc.StartSecs + sc.DurationSecs)
					if b < visLeft-4 || a > visRight+4 {
						continue
					}
					rowH := tlScenesH / float32(nRows)
					bx := a + 1
					bw := max(float32(2), b-a-2)
					by := r.Y + tlScenesY + float32(rows[k])*rowH
					bh := max(float32(6), rowH-1)
					if nRows == 1 {
						bh = tlScenesH
					}
					active := curTime >= sc.StartSecs-0.02 && (curTime < sc.StartSecs+sc.DurationSecs || k == len(sn.Scenes)-1)
					fillCol := p.Ink.Alpha(0.045)
					borderCol := p.Line
					barCol := p.Ink.Alpha(0.22)
					txtCol := p.Muted
					if active {
						fillCol = p.Accent.Alpha(0.14)
						borderCol = p.Accent.Alpha(0.48)
						barCol = p.Accent
						txtCol = p.Ink
					}
					blk := myui.Rect{X: bx, Y: by, W: bw, H: bh}
					painter.Fill(blk, fillCol, 4)
					painter.Border(blk, borderCol, 1, 4)
					if bw >= 6 {
						painter.Fill(myui.Rect{X: bx, Y: by, W: 2.5, H: bh}, barCol, 2)
					}
					if bw >= 30 && sc.Label != "" {
						labelClip := myui.Rect{X: bx + 6, Y: by, W: max(float32(0), bw-10), H: bh}
						painter.Clip(labelClip, 0, func() {
							lay := painter.ShapeText(sc.Label, canvasSans105Attr, bw-10)
							painter.Text(lay, bx+6, by+(bh-13)*0.5, txtCol)
						})
					}
				}

				// 4. Cues / Keyframes Lane
				cueLane := myui.Rect{X: trackX0, Y: r.Y + tlCuesY + 5, W: span, H: 4}
				painter.Fill(cueLane, p.Ink.Alpha(0.04), 2)
				for _, kf := range sn.Keyframes {
					kx := xOf(kf.TimeSecs)
					if kx < visLeft-8 || kx > visRight+8 {
						continue
					}
					ky := r.Y + tlCuesY + tlCuesH*0.5
					col := p.WarnInk
					if kf.ID == sn.SelectedKFID {
						col = p.Accent
					}
					var dia myui.Path
					dia.MoveTo(kx, ky-4.5)
					dia.LineTo(kx+4.5, ky)
					dia.LineTo(kx, ky+4.5)
					dia.LineTo(kx-4.5, ky)
					dia.Close()
					painter.FillPath(&dia, col)
				}

				// 5. Mirrored -48dB..0dB Audio Waveform Lane
				if hasAudio && len(sn.AudioTracks) > 0 {
					aud := sn.AudioTracks[0]
					audRect := myui.Rect{X: trackX0, Y: r.Y + tlAudioY, W: span, H: tlAudioH}
					painter.Fill(audRect, p.Side, 6)
					painter.Border(audRect, p.Line, 1, 6)
					waveCol := voiceWaveColor(p.Dark)
					midY := r.Y + tlAudioY + tlAudioH*0.5
					painter.Line(trackX0+2, midY, trackX0+span-2, midY, 1, waveCol.Alpha(0.18))

					if len(aud.Peaks) > 0 {
						n := len(aud.Peaks)
						cols := max(24, min(320, int(span/3)))
						colW := span / float32(cols)
						halfH := tlAudioH*0.5 - 3
						for c := range cols {
							cx := trackX0 + float32(c)*colW
							if cx+colW < visLeft || cx > visRight {
								continue
							}
							a := int(float64(c) / float64(cols) * float64(n))
							b := max(a+1, int(float64(c+1)/float64(cols)*float64(n)))
							b = min(b, n)
							var maxP float32
							for j := a; j < b; j++ {
								if v := float32(math.Abs(float64(aud.Peaks[j]))); v > maxP {
									maxP = v
								}
							}
							bh := max(float32(1.5), DBLevel(maxP)*halfH)
							barCol := waveCol.Alpha(0.40)
							if cx <= playX {
								barCol = waveCol.Alpha(0.88)
							}
							painter.Fill(myui.Rect{X: cx, Y: midY - bh, W: max(float32(1.5), colW-1), H: bh * 2}, barCol, 1)
						}
					}
					if aud.Label != "" {
						lay := painter.ShapeText(aud.Label, canvasMono95Attr, 220)
						painter.Fill(myui.Rect{X: max(visLeft+6, trackX0+6), Y: r.Y + tlAudioY + 4, W: lay.Width + 8, H: 15}, p.Elevated.Alpha(0.82), 3)
						painter.Text(lay, max(visLeft+6, trackX0+6)+4, r.Y+tlAudioY+5.5, p.Muted)
					}
				}

				// 6. Hover Ghost Hairline + Live Hover Thumbnail Preview Card + Timecode Pill
				hoverDrawX := r.X + hoverX
				if hovering && hoverX >= 0 && hoverDrawX >= visLeft && hoverDrawX <= visRight {
					painter.Line(hoverDrawX, r.Y+tlRulerBaseY, hoverDrawX, r.Y+r.H-2, 1, p.Ink.Alpha(0.26))
					ht := math.Max(0, math.Min(1, float64(hoverDrawX-trackX0)/float64(max(float32(1), span)))) * dur
					tcText := FormatTimecode(ht, max(1, sn.FPS))
					var sceneName string
					for _, sc := range sn.Scenes {
						if ht >= sc.StartSecs && ht <= sc.StartSecs+sc.DurationSecs {
							sceneName = sc.Label
							break
						}
					}
					var hbm *myui.Bitmap
					if !scrubbing && props.HoverPreview != nil {
						hbm = props.HoverPreview(ht, tlBoxEl)
					}
					if hbm != nil {
						cardW, cardH := float32(116), float32(66)
						if sn.AspectH > sn.AspectW && sn.AspectW > 0 {
							cardW, cardH = 54, 82
						}
						cx := max(visLeft+4, min(visRight-cardW-4, hoverDrawX-cardW*0.5))
						cy := r.Y + 4
						cardRect := myui.Rect{X: cx, Y: cy, W: cardW, H: cardH}
						painter.Fill(myui.Rect{X: cx, Y: cy + 2, W: cardW, H: cardH}, p.Ink.Alpha(0.18), 6)
						painter.Clip(cardRect, 5, func() {
							painter.Fill(cardRect, style.RGB(14, 16, 21), 0)
							painter.Image(hbm, cardRect, myui.Cover)
							capBar := myui.Rect{X: cx, Y: cy + cardH - 16, W: cardW, H: 16}
							painter.Fill(capBar, style.RGBA(10, 12, 16, 0.78), 0)
							lbl := tcText
							if sceneName != "" {
								lbl = tcText + " · " + design.TruncateRunes(sceneName, 10)
							}
							lay := painter.ShapeText(lbl, canvasMono95Attr, cardW-8)
							painter.Text(lay, cx+4, cy+cardH-14, style.RGB(245, 245, 245))
						})
						painter.Border(cardRect, p.LineStrong, 1, 5)
					} else {
						lbl := tcText
						if sceneName != "" {
							lbl = tcText + " · " + design.TruncateRunes(sceneName, 14)
						}
						paintViewportTag(painter, lbl, min(visRight-96, hoverDrawX+6), r.Y+4, p.Elevated, p.Ink)
					}
				}

				// 7. Tapered Full-Height Playhead
				if playX >= visLeft-8 && playX <= visRight+8 {
					var capPath myui.Path
					capPath.MoveTo(playX-4.5, r.Y+2)
					capPath.LineTo(playX+4.5, r.Y+2)
					capPath.LineTo(playX+4.5, r.Y+8)
					capPath.LineTo(playX, r.Y+13)
					capPath.LineTo(playX-4.5, r.Y+8)
					capPath.Close()
					painter.FillPath(&capPath, p.Accent)
					painter.Line(playX, r.Y+12, playX, r.Y+r.H-2, 1.5, p.Accent)
				}

				// 8. Zoomed Overview Scrollbar Pill
				if tlZoom > 1.01 && maxScroll > 0 && span > shown {
					trackY := r.Y + r.H - 4
					painter.Fill(myui.Rect{X: visLeft, Y: trackY, W: shown, H: 3}, p.Ink.Alpha(0.06), 1.5)
					thumbW := max(float32(22), shown*(shown/span))
					thumbX := visLeft + (scroll/maxScroll)*(shown-thumbW)
					painter.Fill(myui.Rect{X: thumbX, Y: trackY, W: thumbW, H: 3}, p.Ink.Alpha(0.28), 1.5)
				}
			})
			if livePlaying && !design.MotionDisabled() {
				props.schedulePlaybackFrame(painter, max(1, sn.FPS))
			}
		}).
		Children(func() {
			renderSceneAnchors := func() {
				sn := props.liveSnapshot()
				dur := math.Max(1.0, sn.DurationSecs)
				tlZoom := max(1.0, sn.TimelineZoom)
				if len(sn.Scenes) == 0 || tlZoom > 1.01 {
					return
				}
				myui.Row().
					Style(
						style.Position(style.Absolute),
						style.Left(tlGutterLeft),
						style.Right(tlMarginRight),
						style.Top(tlScenesY),
						style.Height(tlScenesH),
					).
					Children(func() {
						for _, sc := range sn.Scenes {
							cur := sc
							weight := float32(math.Max(0.01, cur.DurationSecs/dur))
							myui.Row().
								Style(
									style.Grow(weight),
									style.MinWidth(4),
									style.Height(tlScenesH),
								).
								Children(func() {
									myui.ButtonBase().
										Label("video-scene-" + cur.ID).
										Style(
											style.Width(8),
											style.Height(tlScenesH),
											style.Background(style.Transparent),
											style.Cursor(style.CursorPointer),
										).
										OnClick(func() {
											if props.OnSelectScene != nil {
												props.OnSelectScene(cur)
											}
										})
								})
						}
					})
			}
			if props.Track != nil {
				myui.Dynamic(func() {
					props.Track()
					renderSceneAnchors()
				})
			} else {
				renderSceneAnchors()
			}
		})
	if props.TimelineRef != nil {
		box.Ref(props.TimelineRef)
	}
}
