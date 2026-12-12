package video

import (
	"fmt"
	"math"
	"strings"

	"github.com/egoist/mygo/style"
	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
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

// TimelineLiveState holds live reactive values polled by the retained TimelineBar
// and TimelineCanvas without tearing down or remounting the scrub canvas.
type TimelineLiveState struct {
	CurrentTime   float64
	DurationSecs  float64
	FPS           int
	Playing       bool
	Looping       bool
	Muted         bool
	ShowRemaining bool
	PlaybackRate  float64
	TimelineZoom  float64
	ScrollOffset  float32
	ZoomMode      string
	ShowBoxes     bool
	ShowIDs       bool
	ShowSafe      bool
	SelectedKFID  string
	Scenes        []SceneTrack
	AudioTracks   []AudioTrack
	Keyframes     []KeyframeItem
	AspectW       int
	AspectH       int
	Filmstrip     []*myui.Bitmap
	HasWorkRange  bool
	WorkInSecs    float64
	WorkOutSecs   float64
}

// TimelineBarProps configures the 3-cluster Motion transport bar and proportional multi-lane timeline.
type TimelineBarProps struct {
	Track         func()
	ReadState     func() TimelineLiveState
	CurrentTime   float64
	DurationSecs float64
	FPS          int
	Playing      bool
	Looping      bool
	Muted         bool
	ShowRemaining bool
	PlaybackRate  float64
	TimelineZoom float64
	ScrollOffset float32
	ZoomMode     string
	ShowBoxes    bool
	ShowIDs      bool
	ShowSafe     bool
	SelectedKFID string
	Scenes       []SceneTrack
	AudioTracks  []AudioTrack
	Keyframes    []KeyframeItem
	AspectW      int
	AspectH      int
	Filmstrip    []*myui.Bitmap
	HasWorkRange bool
	WorkInSecs   float64
	WorkOutSecs  float64

	TimelineRef       *myui.Element
	TimecodeRef       *myui.Element
	LivePlayhead      func() (currentTime float64, scrollOffset float32, playing bool)
	ScheduleRepaint   func(painter *myui.Painter)
	AutoFollowScroll  func(nextScroll float32)
	HoverPreview      func(tSecs float64, el myui.Element) *myui.Bitmap
	OnSeekDrag        func(secs float64)
	OnSeekEnd         func(secs float64)
	OnScrollTimeline  func(nextScroll float32)
	OnToggleRemaining func()
	OnWheelZoom       func(factor, anchorSecs float64, trackWidthPx float32)
	OnSetIn           func()
	OnSetOut          func()
	OnClearWorkRange  func()
	OnDragWorkIn      func(secs float64)
	OnDragWorkOut     func(secs float64)

	OnTogglePlay      func()
	OnReplay          func()
	OnStepFrame       func(delta int)
	OnSeek            func(secs float64)
	OnZoomOut         func()
	OnZoomFit         func()
	OnZoomIn          func()
	OnCycleRate       func()
	OnToggleLoop      func()
	OnToggleMute      func()
	OnCycleZoomMode   func()
	OnToggleBoxes     func()
	OnToggleIDs       func()
	OnToggleSafe      func()
	OnSelectScene     func(sc SceneTrack)
	OnSelectKeyframe  func(kf KeyframeItem)
	OnAddKeyframe     func()
	OnNudgeSelectedKF func(delta float64)
}

func (props TimelineBarProps) schedulePlaybackFrame(painter *myui.Painter, fps int) {
	if painter == nil {
		return
	}
	if props.ScheduleRepaint != nil {
		props.ScheduleRepaint(painter)
		return
	}
	target := min(60, max(24, fps))
	painter.AnimationFrameRate(float32(target))
}

func (props TimelineBarProps) liveSnapshot() TimelineLiveState {
	if props.ReadState != nil {
		return props.ReadState()
	}
	return TimelineLiveState{
		CurrentTime:   props.CurrentTime,
		DurationSecs:  props.DurationSecs,
		FPS:           props.FPS,
		Playing:       props.Playing,
		Looping:       props.Looping,
		Muted:         props.Muted,
		ShowRemaining: props.ShowRemaining,
		PlaybackRate:  props.PlaybackRate,
		TimelineZoom:  props.TimelineZoom,
		ScrollOffset:  props.ScrollOffset,
		ZoomMode:      props.ZoomMode,
		ShowBoxes:     props.ShowBoxes,
		ShowIDs:       props.ShowIDs,
		ShowSafe:      props.ShowSafe,
		SelectedKFID:  props.SelectedKFID,
		Scenes:        props.Scenes,
		AudioTracks:   props.AudioTracks,
		Keyframes:     props.Keyframes,
		AspectW:       props.AspectW,
		AspectH:       props.AspectH,
		Filmstrip:     props.Filmstrip,
		HasWorkRange:  props.HasWorkRange,
		WorkInSecs:    props.WorkInSecs,
		WorkOutSecs:   props.WorkOutSecs,
	}
}

// TimelineBar renders the 48px 3-cluster transport bar (with dead-center 36x36 circular Play/Pause disc)
// and the full-width native proportional multi-lane canvas timeline.
func TimelineBar(p design.Palette, props TimelineBarProps) {
	renderTransportRow := func() {
		st := props.liveSnapshot()
		dur := math.Max(1.0, st.DurationSecs)
		fps := max(1, st.FPS)
		tlZoom := st.TimelineZoom
		if tlZoom <= 0 {
			tlZoom = 1.0
		}
		rate := st.PlaybackRate
		if rate <= 0 {
			rate = 1.0
		}
		zoomLabel := strings.ToUpper(strings.TrimSpace(st.ZoomMode))
		if zoomLabel == "" {
			zoomLabel = "FIT"
		}

		var selectedKF *KeyframeItem
		for i := range st.Keyframes {
			if st.Keyframes[i].ID == st.SelectedKFID {
				cp := st.Keyframes[i]
				selectedKF = &cp
				break
			}
		}

		// 48px 3-Cluster Transport Bar (Left: Overlays/Scale/Timecode | Center: Circular Play Disc | Right: Cues/Mute/Loop/Zoom)
		myui.Row().
			Style(
				style.Width(style.Percent(100)),
				style.Height(48),
				style.PaddingX(14),
				style.Gap(8),
				style.Align(style.Center),
			).
			Children(func() {
				// Left Cluster
				myui.Row().
					Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Gap(4)).
					Children(func() {
						if props.OnToggleBoxes != nil {
							design.IconToggleButton("wbRect", 14, locales.VideoShowBoxes(), st.ShowBoxes, p).
								Label("video-toggle-boxes").
								OnClick(props.OnToggleBoxes)
						}
						if props.OnToggleIDs != nil {
							design.IconToggleButton("wbText", 14, "Element IDs", st.ShowIDs, p).
								Label("video-toggle-ids").
								OnClick(props.OnToggleIDs)
						}
						if props.OnToggleSafe != nil {
							design.IconToggleButton("wbFrame", 14, locales.VideoSafeArea(), st.ShowSafe, p).
								Label("video-toggle-safe").
								OnClick(props.OnToggleSafe)
						}
						if props.OnCycleZoomMode != nil {
							design.ActionButtonWithIcon("wbFit", zoomLabel, design.ButtonGhost, p).
								Label("video-zoom-cycle").
								Style(style.Height(26), style.PaddingX(7)).
								OnClick(props.OnCycleZoomMode)
						}
						if props.OnToggleBoxes != nil || props.OnCycleZoomMode != nil {
							myui.Box().Style(style.Width(1), style.Height(16), style.Background(p.Line), style.MarginX(3), style.NoShrink(true))
						}

						tcBox := myui.Box().
							Label("video-timecode-readout").
							Style(
								style.Width(220),
								style.Height(24),
								style.Cursor(style.CursorPointer),
								style.NoShrink(true),
							).
							OnClick(func() {
								if props.OnToggleRemaining != nil {
									props.OnToggleRemaining()
								}
							}).
							Draw(func(painter *myui.Painter, r myui.Rect) {
								curSnap := props.liveSnapshot()
								curT := curSnap.CurrentTime
								livePlaying := curSnap.Playing
								if props.LivePlayhead != nil {
									curT, _, livePlaying = props.LivePlayhead()
								}
								curDur := math.Max(1.0, curSnap.DurationSecs)
								curFPS := max(1, curSnap.FPS)
								curTC := FormatTimecode(curT, curFPS)
								rightTC := FormatTimecode(curDur, curFPS)
								if curSnap.ShowRemaining {
									rightTC = "-" + FormatTimecode(math.Max(0, curDur-curT), curFPS)
								}
								frameStr := fmt.Sprintf("f%d", int(math.Round(curT*float64(curFPS))))

								curLay := painter.ShapeText(curTC, canvasMono10Attr, 80)
								slashLay := painter.ShapeText("/", canvasMono10Attr, 16)
								durLay := painter.ShapeText(rightTC, canvasMono10Attr, 88)
								frmLay := painter.ShapeText(frameStr, canvasMono95Attr, 68)

								cy := r.Y + (r.H-curLay.Height)*0.5
								painter.Text(curLay, r.X+2, cy, p.Ink)
								painter.Text(slashLay, r.X+60, cy, p.Faint)
								painter.Text(durLay, r.X+70, cy, p.Muted)
								pillX := r.X + 140
								pillW := max(float32(30), frmLay.Width+12)
								pill := myui.Rect{X: pillX, Y: r.Y + 3, W: pillW, H: r.H - 6}
								painter.Fill(pill, p.Side, 4)
								painter.Text(frmLay, pillX+6, r.Y+(r.H-frmLay.Height)*0.5, p.Muted)
								if livePlaying && !design.MotionDisabled() {
									props.schedulePlaybackFrame(painter, curFPS)
								}
							})
						if props.TimecodeRef != nil {
							tcBox.Ref(props.TimecodeRef)
						}
					})

				// Dead-Center Transport Cluster with 36x36 Circular Play/Pause Disc
				myui.Row().
					Style(style.Align(style.Center), style.Gap(4), style.NoShrink(true)).
					Children(func() {
						design.IconButton("previous", locales.VideoReplay()+" (0)", false, p).
							Label("video-replay-btn").
							OnClick(func() {
								if props.OnReplay != nil {
									props.OnReplay()
								}
							})
						design.IconButton("back", locales.VideoStepBack()+" (←)", false, p).
							Label("video-step-back-btn").
							OnClick(func() {
								if props.OnStepFrame != nil {
									props.OnStepFrame(-1)
								}
							})

						playIcon := "play"
						playColor := p.Ink
						discBG := p.Side
						discBorder := p.LineStrong
						if st.Playing {
							playIcon = "stop"
							playColor = p.Accent
							discBG = p.Accent.Alpha(0.14)
							discBorder = p.Accent.Alpha(0.55)
						}
						myui.ButtonBase().
							Label("video-play-btn").
							Style(
								style.Width(36),
								style.Height(36),
								style.Radius(18),
								style.Align(style.Center),
								style.Justify(style.Center),
								style.Background(discBG),
								style.BorderWidth(1),
								style.BorderColor(discBorder),
								style.Cursor(style.CursorPointer),
								style.Hover(style.Background(p.Hover)),
							).
							OnClick(func() {
								if props.OnTogglePlay != nil {
									props.OnTogglePlay()
								}
							}).
							Children(func() {
								design.Icon(playIcon, 15, playColor)
							})

						design.IconButton("next", locales.VideoStepForward()+" (→)", false, p).
							Label("video-step-fwd-btn").
							OnClick(func() {
								if props.OnStepFrame != nil {
									props.OnStepFrame(1)
								}
							})
						design.ActionButton(fmt.Sprintf("%.1gx", rate), design.ButtonGhost, p).
							Label("video-rate-btn").
							Style(style.Height(26), style.PaddingX(7)).
							OnClick(func() {
								if props.OnCycleRate != nil {
									props.OnCycleRate()
								}
							})
					})

				// Right Cluster: Cues, Mute, Loop, Timeline Zoom
				myui.Row().
					Style(style.Grow(1), style.MinWidth(0), style.Align(style.Center), style.Justify(style.End), style.Gap(4)).
					Children(func() {
						if selectedKF != nil {
							myui.Row().
								Style(
									style.Align(style.Center),
									style.Gap(2),
									style.Padding(2, 6),
									style.Radius(5),
									style.Background(p.Side),
									style.BorderWidth(1),
									style.BorderColor(p.Line),
									style.NoShrink(true),
								).
								Children(func() {
									design.Text(fmt.Sprintf("%.2f", selectedKF.Value), design.RoleCode, p, style.TextColor(p.Muted), style.SingleLine(true))
									design.CompactIconButton("minus", "Nudge -0.1", design.CompactToneDefault, p).
										Label("video-kf-dec").
										OnClick(func() {
											if props.OnNudgeSelectedKF != nil {
												props.OnNudgeSelectedKF(-0.1)
											}
										})
									design.CompactIconButton("add", "Nudge +0.1", design.CompactToneDefault, p).
										Label("video-kf-inc").
										OnClick(func() {
											if props.OnNudgeSelectedKF != nil {
												props.OnNudgeSelectedKF(0.1)
											}
										})
								})
						}
						if st.HasWorkRange {
							myui.Row().
								Style(
									style.Align(style.Center),
									style.Gap(4),
									style.Padding(2, 6),
									style.Radius(5),
									style.Background(p.Accent.Alpha(0.12)),
									style.BorderWidth(1),
									style.BorderColor(p.Accent.Alpha(0.38)),
									style.NoShrink(true),
								).
								Children(func() {
									design.Text(
										fmt.Sprintf("%s–%s", FormatTimecode(st.WorkInSecs, fps), FormatTimecode(st.WorkOutSecs, fps)),
										design.RoleCode, p, style.TextColor(p.Accent), style.SingleLine(true),
									)
									if props.OnClearWorkRange != nil {
										design.CompactIconButton("close", "Clear In/Out Range (X)", design.CompactToneDefault, p).
											Label("video-clear-range-btn").
											OnClick(props.OnClearWorkRange)
									}
								})
						}
						if props.OnSetIn != nil && props.OnSetOut != nil {
							design.ActionButton("[", design.ButtonGhost, p).
								Label("video-set-in-btn").
								Style(style.Height(24), style.PaddingX(5)).
								OnClick(props.OnSetIn)
							design.ActionButton("]", design.ButtonGhost, p).
								Label("video-set-out-btn").
								Style(style.Height(24), style.PaddingX(5)).
								OnClick(props.OnSetOut)
						}
						design.IconButton("pin", locales.VideoKeyframe(), false, p).
							Label("video-add-keyframe").
							OnClick(func() {
								if props.OnAddKeyframe != nil {
									props.OnAddKeyframe()
								}
							})

						myui.Box().Style(style.Width(1), style.Height(16), style.Background(p.Line), style.MarginX(2), style.NoShrink(true))

						if props.OnToggleMute != nil {
							design.IconToggleButton("audio", 14, "Mute (M)", st.Muted, p).
								Label("video-mute-btn").
								OnClick(props.OnToggleMute)
						}
						design.IconToggleButton("retry", 14, locales.VideoLoop()+" (R)", st.Looping, p).
							Label("video-loop-btn").
							OnClick(func() {
								if props.OnToggleLoop != nil {
									props.OnToggleLoop()
								}
							})

						myui.Box().Style(style.Width(1), style.Height(16), style.Background(p.Line), style.MarginX(2), style.NoShrink(true))

						design.CompactIconButton("minus", locales.VideoZoomOut(), design.CompactToneDefault, p).
							Label("video-tl-zoom-out").
							OnClick(func() {
								if props.OnZoomOut != nil {
									props.OnZoomOut()
								}
							})
						design.ActionButton(fmt.Sprintf("%.1fx", tlZoom), design.ButtonGhost, p).
							Label("video-tl-zoom-fit").
							Style(style.Height(24), style.PaddingX(6)).
							OnClick(func() {
								if props.OnZoomFit != nil {
									props.OnZoomFit()
								}
							})
						design.CompactIconButton("add", locales.VideoZoomIn(), design.CompactToneDefault, p).
							Label("video-tl-zoom-in").
							OnClick(func() {
								if props.OnZoomIn != nil {
									props.OnZoomIn()
								}
							})
					})
			})
		_ = dur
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
			if props.Track != nil {
				myui.Dynamic(func() {
					props.Track()
					renderTransportRow()
				})
			} else {
				renderTransportRow()
			}
			renderProportionalTimelineCanvas(p, props)
		})
}
