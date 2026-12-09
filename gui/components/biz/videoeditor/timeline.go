package videoeditor

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/ui/components"
	"vibevalley.dev/vibevalley/locales"
)

// FormatTimecode formats secs at fps as MM:SS.FF.
func FormatTimecode(secs float64, fps int) string {
	if secs < 0 || math.IsNaN(secs) {
		secs = 0
	}
	if fps <= 0 {
		fps = 60
	}
	totalFrames := int(math.Round(secs * float64(fps)))
	frame := totalFrames % fps
	whole := totalFrames / fps
	return fmt.Sprintf("%02d:%02d.%02d", whole/60, whole%60, frame)
}

// TimelineBarProps configures the pure Dolly multi-track timeline bar component.
type TimelineBarProps struct {
	CurrentTime  float64
	DurationSecs float64
	FPS          int
	Playing      bool
	Looping      bool
	PlaybackRate float64
	TimelineZoom float64
	SelectedKFID string
	Scenes       []SceneTrack
	AudioTracks  []AudioTrack
	Keyframes    []KeyframeItem

	OnTogglePlay      func()
	OnReplay          func()
	OnStepFrame       func(delta int)
	OnSeek            func(secs float64)
	OnZoomOut         func()
	OnZoomFit         func()
	OnZoomIn          func()
	OnCycleRate       func()
	OnToggleLoop      func()
	OnSelectScene     func(sc SceneTrack)
	OnSelectKeyframe  func(kf KeyframeItem)
	OnAddKeyframe     func()
	OnNudgeSelectedKF func(delta float64)
}

// TimelineBar renders the transport bar, interactive frame scrubber, and
// Scenes / Keyframes / Audio tracks with zero Workbench/Shell/disk coupling.
func TimelineBar(p design.Palette, props TimelineBarProps) {
	dur := math.Max(1.0, props.DurationSecs)
	fps := max(1, props.FPS)
	curFrame := int(math.Round(props.CurrentTime * float64(fps)))
	totalFrames := max(1, int(math.Round(dur*float64(fps))))
	progress := math.Max(0, math.Min(1, props.CurrentTime/dur))
	tlZoom := props.TimelineZoom
	if tlZoom <= 0 {
		tlZoom = 1.0
	}
	rate := props.PlaybackRate
	if rate <= 0 {
		rate = 1.0
	}

	var selectedKF *KeyframeItem
	for i := range props.Keyframes {
		if props.Keyframes[i].ID == props.SelectedKFID {
			cp := props.Keyframes[i]
			selectedKF = &cp
			break
		}
	}

	myui.Column().
		Label("video-timeline").
		Style(
			style.NoShrink(true),
			style.Width(style.Percent(100)),
			style.Background(p.Elevated),
			style.BorderWidth(1, 0, 0, 0),
			style.BorderColor(p.Line),
		).
		Children(func() {
			// Transport + Frame Scrubber + Zoom Row
			myui.Row().
				Style(
					style.Width(style.Percent(100)),
					style.Padding(7, 12, 7, 12),
					style.Gap(8),
					style.Align(style.Center),
					style.BorderWidth(0, 0, 1, 0),
					style.BorderColor(p.Line),
				).
				Children(func() {
					myui.Row().Style(style.Align(style.Center), style.Gap(2), style.NoShrink(true)).Children(func() {
						playIcon := "play"
						playLabel := locales.CommonPlay()
						if props.Playing {
							playIcon = "stop"
							playLabel = locales.CommonPause()
						}
						components.IconButton(playIcon, playLabel, props.Playing, p).
							Label("video-play-btn").
							OnClick(func() {
								if props.OnTogglePlay != nil {
									props.OnTogglePlay()
								}
							})
						components.IconButton("refresh", locales.VideoReplay(), false, p).
							Label("video-replay-btn").
							OnClick(func() {
								if props.OnReplay != nil {
									props.OnReplay()
								}
							})
						components.IconButton("previous", locales.VideoStepBack(), false, p).
							Label("video-step-back-btn").
							OnClick(func() {
								if props.OnStepFrame != nil {
									props.OnStepFrame(-1)
								}
							})
						components.IconButton("next", locales.VideoStepForward(), false, p).
							Label("video-step-fwd-btn").
							OnClick(func() {
								if props.OnStepFrame != nil {
									props.OnStepFrame(1)
								}
							})
					})

					var scrubWidth float32 = 300
					myui.Box().
						Label("video-scrub-bar").
						Style(
							style.Grow(1),
							style.MinWidth(80),
							style.Height(26),
							style.Cursor(style.CursorPointer),
						).
						OnPointer(func(ev myui.PointerEvent) {
							if ev.Kind == myui.PointerPress || (ev.Kind == myui.PointerMove && ev.Button == 1) {
								if props.OnSeek == nil {
									return
								}
								w := scrubWidth
								if w <= 1 {
									w = 360
								}
								frac := math.Max(0, math.Min(1, float64(ev.X)/float64(w)))
								props.OnSeek(frac * dur)
							}
						}).
						Draw(func(painter *myui.Painter, r myui.Rect) {
							scrubWidth = r.W
							ticks := max(6, int(10*tlZoom))
							for i := range ticks + 1 {
								tx := r.X + r.W*float32(i)/float32(ticks)
								th := float32(4)
								if i%2 == 0 {
									th = 7
								}
								painter.Line(tx, r.Y+1, tx, r.Y+1+th, 1, p.LineStrong)
							}
							trackY := r.Y + r.H*0.64
							painter.Fill(myui.Rect{X: r.X, Y: trackY, W: r.W, H: 5}, p.Hover, 2.5)
							fillW := r.W * float32(progress)
							if fillW > 0 {
								painter.Fill(myui.Rect{X: r.X, Y: trackY, W: fillW, H: 5}, p.Accent, 2.5)
							}
							for _, kf := range props.Keyframes {
								kfFrac := float32(math.Max(0, math.Min(1, kf.TimeSecs/dur)))
								kx := r.X + r.W*kfFrac
								ky := trackY + 2.5
								col := p.WarnInk
								if kf.ID == props.SelectedKFID {
									col = p.Accent
								}
								var dia myui.Path
								dia.MoveTo(kx, ky-4)
								dia.LineTo(kx+4, ky)
								dia.LineTo(kx, ky+4)
								dia.LineTo(kx-4, ky)
								dia.Close()
								painter.FillPath(&dia, col)
							}
							knobX := r.X + fillW
							knobY := trackY + 2.5
							var knob myui.Path
							knob.Circle(knobX, knobY, 5.5)
							painter.FillPath(&knob, p.Elevated)
							painter.StrokePath(&knob, 2, p.Accent)
						})

					myui.Row().Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).Children(func() {
						components.CompactIconButton("minus", locales.VideoZoomOut(), components.CompactToneDefault, p).
							Label("video-tl-zoom-out").
							OnClick(func() {
								if props.OnZoomOut != nil {
									props.OnZoomOut()
								}
							})
						components.ActionButton(fmt.Sprintf("%.1f×", tlZoom), components.ButtonGhost, p).
							Label("video-tl-zoom-fit").
							Style(style.Height(22), style.PaddingX(5)).
							OnClick(func() {
								if props.OnZoomFit != nil {
									props.OnZoomFit()
								}
							})
						components.CompactIconButton("add", locales.VideoZoomIn(), components.CompactToneDefault, p).
							Label("video-tl-zoom-in").
							OnClick(func() {
								if props.OnZoomIn != nil {
									props.OnZoomIn()
								}
							})
						components.ActionButton(fmt.Sprintf("%.1gx", rate), components.ButtonSecondary, p).
							Label("video-rate-btn").
							Style(style.Height(24), style.PaddingX(7)).
							OnClick(func() {
								if props.OnCycleRate != nil {
									props.OnCycleRate()
								}
							})
						components.IconToggleButton("retry", 13, locales.VideoLoop(), props.Looping, p).
							Label("video-loop-btn").
							OnClick(func() {
								if props.OnToggleLoop != nil {
									props.OnToggleLoop()
								}
							})
						myui.Textf("%s / %s", FormatTimecode(props.CurrentTime, fps), FormatTimecode(dur, fps)).Style(
							style.Font(design.DefaultTypography.Mono),
							style.FontSize(11),
							style.FontWeight(500),
							style.TextColor(p.Ink),
							style.SingleLine(true),
						)
						myui.Textf("F %04d/%d · %dfps", curFrame, totalFrames, fps).Style(
							style.Font(design.DefaultTypography.Mono),
							style.FontSize(10.5),
							style.TextColor(p.Faint),
							style.SingleLine(true),
						)
					})
				})

			// Multi-Track Rows: Scene Track + Keyframes Track + Audio Track
			myui.Column().Style(style.Padding(7, 12, 9, 12), style.Gap(5)).Children(func() {
				// 1. Scene Track
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					myui.Text(locales.VideoScenes2()).Style(
						style.Width(58),
						style.NoShrink(true),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
					)
					myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
						for _, sc := range props.Scenes {
							cur := sc
							isActive := props.CurrentTime >= cur.StartSecs-0.01 && props.CurrentTime < cur.StartSecs+math.Max(0.1, cur.DurationSecs)
							bg := p.Page
							border := p.Line
							iconCol := p.Muted
							if isActive {
								bg = p.OkSoft
								border = p.Accent
								iconCol = p.Accent
							}
							myui.ButtonBase().
								Label("video-scene-"+cur.ID).
								Style(
									style.Direction(style.Horizontal),
									style.Padding(3, 9, 3, 7),
									style.Gap(5),
									style.Align(style.Center),
									style.Radius(6),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									if props.OnSelectScene != nil {
										props.OnSelectScene(cur)
									}
								}).
								Children(func() {
									design.Icon("play", 10.5, iconCol)
									myui.Text(cur.Label).Style(
										style.Font(design.DefaultTypography.Sans),
										style.FontSize(11.5),
										style.FontWeight(500),
										style.TextColor(p.Ink),
										style.SingleLine(true),
									)
									myui.Textf("%.1fs", cur.DurationSecs).Style(
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.TextColor(p.Muted),
										style.SingleLine(true),
									)
								})
						}
					})
				})

				// 2. Camera / Keyframe Track
				myui.Row().Style(style.Align(style.Center), style.Gap(8), style.Width(style.Percent(100))).Children(func() {
					myui.Text(locales.VideoKeyframes()).Style(
						style.Width(58),
						style.NoShrink(true),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
					)
					myui.Row().Style(style.Grow(1), style.MinWidth(0), style.Gap(5), style.Align(style.Center), style.Wrap(true)).Children(func() {
						for _, kf := range props.Keyframes {
							cur := kf
							isSel := cur.ID == props.SelectedKFID
							bg := p.Page
							border := p.Line
							if isSel {
								bg = p.WarnSoft
								border = p.WarnInk
							}
							shortTrack := strings.TrimPrefix(cur.Track, "camera.")
							myui.ButtonBase().
								Label("video-kf-"+cur.ID).
								Style(
									style.Direction(style.Horizontal),
									style.Padding(2, 6, 2, 6),
									style.Gap(4),
									style.Align(style.Center),
									style.Radius(5),
									style.Background(bg),
									style.BorderWidth(1),
									style.BorderColor(border),
									style.Cursor(style.CursorPointer),
									style.Hover(style.Background(p.Hover)),
								).
								OnClick(func() {
									if props.OnSelectKeyframe != nil {
										props.OnSelectKeyframe(cur)
									}
								}).
								Children(func() {
									design.Icon("spark", 10, p.WarnInk)
									myui.Textf("%s %.2f @%.1fs", shortTrack, cur.Value, cur.TimeSecs).Style(
										style.Font(design.DefaultTypography.Mono),
										style.FontSize(10.5),
										style.TextColor(p.Ink),
										style.SingleLine(true),
									)
								})
						}

						components.ActionButtonWithIcon("add", locales.VideoKeyframe(), components.ButtonSecondary, p).
							Label("video-add-keyframe").
							Style(style.Height(22), style.PaddingX(7)).
							OnClick(func() {
								if props.OnAddKeyframe != nil {
									props.OnAddKeyframe()
								}
							})

						if selectedKF != nil {
							components.ActionButton("+0.1", components.ButtonGhost, p).
								Label("video-kf-inc").
								Style(style.Height(22), style.PaddingX(6)).
								OnClick(func() {
									if props.OnNudgeSelectedKF != nil {
										props.OnNudgeSelectedKF(0.1)
									}
								})
							components.ActionButton("-0.1", components.ButtonGhost, p).
								Label("video-kf-dec").
								Style(style.Height(22), style.PaddingX(6)).
								OnClick(func() {
									if props.OnNudgeSelectedKF != nil {
										props.OnNudgeSelectedKF(-0.1)
									}
								})
						}
					})
				})

				// 3. Audio Track
				myui.Row().Style(style.Align(style.Center), style.Gap(8)).Children(func() {
					myui.Text(locales.VideoAudio()).Style(
						style.Width(58),
						style.NoShrink(true),
						style.Font(design.DefaultTypography.Sans),
						style.FontSize(11),
						style.FontWeight(500),
						style.TextColor(p.Faint),
					)
					if len(props.AudioTracks) == 0 {
						myui.Text(locales.VideoNoAudioTracks()).Style(
							style.Font(design.DefaultTypography.Sans),
							style.FontSize(11),
							style.TextColor(p.Faint),
						)
					} else {
						myui.Row().Style(style.Gap(6), style.Align(style.Center)).Children(func() {
							for _, tr := range props.AudioTracks {
								myui.Row().
									Style(
										style.Padding(3, 9, 3, 8),
										style.Gap(5),
										style.Align(style.Center),
										style.Radius(6),
										style.Background(p.Side),
										style.BorderWidth(1),
										style.BorderColor(p.Line),
									).
									Children(func() {
										design.Icon("audio", 11, p.Muted)
										myui.Text(tr.Label).Style(
											style.Font(design.DefaultTypography.Sans),
											style.FontSize(11.5),
											style.TextColor(p.Ink),
											style.SingleLine(true),
										)
										myui.Textf("%d%%", int(math.Round(tr.Gain*100))).Style(
											style.Font(design.DefaultTypography.Mono),
											style.FontSize(10.5),
											style.TextColor(p.Faint),
											style.SingleLine(true),
										)
									})
							}
						})
					}
				})
			})
		})
}
