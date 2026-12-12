package video

import (
	"math"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
)

// LivePlayhead returns the live playback timestamp, timeline scroll offset, and playing flag
// without triggering widget-tree rebuilds.
func (st *Page) LivePlayhead() (currentTime float64, scrollOffset float32, playing bool) {
	if st == nil {
		return 0, 0, false
	}
	st.mu.Lock()
	currentTime = st.CurrentTime
	scrollOffset = st.TimelineScroll
	playing = st.Playing
	st.mu.Unlock()
	return currentTime, scrollOffset, playing
}

// StudioPlaybackState reports whether the user is currently inside Studio view and whether playback is active.
func (st *Page) StudioPlaybackState() (inStudio, playing bool) {
	if st == nil {
		return false, false
	}
	st.mu.Lock()
	inStudio = st.ActiveProjectID != ""
	playing = st.Playing
	st.mu.Unlock()
	return inStudio, playing
}

// IsPlaybackBusy reports whether active playback or interactive scrubbing is running
// (including a 400ms cooldown window) so background thumbnail tasks stay out of the render path.
func (st *Page) IsPlaybackBusy() bool {
	if st == nil {
		return false
	}
	st.mu.Lock()
	busy := st.Playing || st.scrubbing || (!st.lastPlayTick.IsZero() && time.Since(st.lastPlayTick) < 400*time.Millisecond)
	st.mu.Unlock()
	return busy
}

// IsScrubbing reports whether the user is actively dragging the timeline playhead.
func (st *Page) IsScrubbing() bool {
	if st == nil {
		return false
	}
	st.mu.Lock()
	sc := st.scrubbing
	st.mu.Unlock()
	return sc
}

// NextPlaybackLookahead returns the predicted next frame timestamp for background evaluation.
func (st *Page) NextPlaybackLookahead(tNow float64, proj *motionCatalogEntry) float64 {
	if st == nil || proj == nil {
		return tNow
	}
	fps := max(1, proj.FPS)
	st.mu.Lock()
	rate := st.PlaybackRate
	if rate <= 0 {
		rate = 1.0
	}
	looping := st.Looping
	dur := math.Max(0.1, proj.DurationSecs)
	inSecs, outSecs, hasRange := st.workRangeLocked(dur)
	st.mu.Unlock()

	next := tNow + rate/float64(fps)
	if hasRange && looping && next >= outSecs {
		return inSecs
	}
	if next >= dur {
		if looping {
			return 0
		}
		return dur
	}
	return next
}

// RecordStageDrawDuration records the main-thread duration of the latest Studio stage Draw pass.
func (st *Page) RecordStageDrawDuration(d time.Duration) {
	if st == nil {
		return
	}
	st.mu.Lock()
	st.lastStageDrawDur = d
	st.mu.Unlock()
}

// SchedulePlaybackRepaint paces playback repaints at the project's authored FPS and inserts
// a short idle runloop window whenever a heavy frame exceeds budget so AppKit mouse/keyboard
// input never starves behind back-to-back display-link ticks.
func (st *Page) SchedulePlaybackRepaint(s *shell.Shell, painter *myui.Painter, proj *motionCatalogEntry) {
	if painter == nil {
		return
	}
	if s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		painter.AnimationFrame()
		return
	}
	targetFPS := 60
	if proj != nil && proj.FPS > 0 {
		targetFPS = min(60, max(24, proj.FPS))
	}
	var lastDur time.Duration
	if st != nil {
		st.mu.Lock()
		lastDur = st.lastStageDrawDur
		st.mu.Unlock()
	}
	frameBudget := time.Second / time.Duration(targetFPS)
	if lastDur <= 12*time.Millisecond {
		painter.AnimationFrameRate(float32(targetFPS))
		return
	}
	delay := max(8*time.Millisecond, frameBudget-lastDur)
	if lastDur >= 40*time.Millisecond {
		delay = 12 * time.Millisecond
	}
	painter.RepaintAfter(delay)
}

// AutoFollowTimelineScroll updates the horizontal timeline scroll offset during zoomed playback
// without triggering a Studio DOM rebuild.
func (st *Page) AutoFollowTimelineScroll(nextScroll float32) {
	if st == nil {
		return
	}
	if nextScroll < 0 {
		nextScroll = 0
	}
	st.mu.Lock()
	st.TimelineScroll = nextScroll
	st.mu.Unlock()
}

// RepaintPlayhead directly repaints only the Stage, Timeline Canvas, and Timecode readout
// (zero widget rebuilds, <2µs UI cost).
func (st *Page) RepaintPlayhead() {
	if st == nil {
		return
	}
	st.mu.Lock()
	stage := st.stageEl
	tl := st.timelineEl
	tc := st.timecodeEl
	st.mu.Unlock()
	if stage.Valid() {
		stage.Repaint()
	}
	if tl.Valid() {
		tl.Repaint()
	}
	if tc.Valid() {
		tc.Repaint()
	}
}

// AdvancePlaybackTick advances the active film clock monotonically on each vsync frame using
// wall-clock delta gently phase-locked (PLL) to CoreAudio position to eliminate 20Hz audio buffer judder.
func (st *Page) AdvancePlaybackTick(s *shell.Shell, proj *motionCatalogEntry) (tEval float64, stillPlaying bool) {
	st.mu.Lock()
	if !st.Playing || st.scrubbing || proj == nil {
		tEval = st.CurrentTime
		stillPlaying = st.Playing
		st.mu.Unlock()
		return tEval, stillPlaying
	}

	now := time.Now()
	dt := 1.0 / 60.0
	if !st.lastPlayTick.IsZero() {
		if d := now.Sub(st.lastPlayTick).Seconds(); d > 0 && d < 0.1 {
			dt = d
		}
	}
	st.lastPlayTick = now

	rate := st.PlaybackRate
	if rate <= 0 {
		rate = 1.0
	}
	prev := st.CurrentTime
	wallNext := prev + dt*rate
	next := wallNext

	if st.audioPlayer != nil {
		_, inAudioRange := st.audioTargetSecsLocked(wallNext)
		if !st.audioPlayer.Playing() && inAudioRange {
			st.CurrentTime = wallNext
			st.syncAudioLocked(proj)
		} else if st.audioPlayer.Playing() && !inAudioRange {
			st.audioPlayer.Pause()
		} else if st.audioPlayer.Playing() && inAudioRange && now.After(st.audioGraceUntil) &&
			(st.lastAudioPLL.IsZero() || now.Sub(st.lastAudioPLL) >= 60*time.Millisecond) {
			st.lastAudioPLL = now
			audPos := st.audioClipStart + st.audioPlayer.Position().Seconds()
			drift := audPos - wallNext
			if drift > 0.15 {
				next = math.Max(prev, audPos)
			} else if drift < -0.40 {
				// Audio fell significantly behind: hold video gently without stepping backward.
				next = prev
			} else {
				// Gentle monotonic PLL toward hardware audio clock without backward steps.
				next = math.Max(prev, wallNext+drift*0.18)
			}
		}
	}

	dur := math.Max(0.1, proj.DurationSecs)
	inSecs, outSecs, hasRange := st.workRangeLocked(dur)
	ended := false
	if hasRange && st.Looping && next >= outSecs {
		next = inSecs
		if st.audioPlayer != nil {
			st.seekAudioToTimelineLocked(inSecs)
			st.audioGraceUntil = now.Add(audioGraceWindow)
		}
	} else if next >= dur {
		if st.Looping {
			next = 0
			st.TimelineScroll = 0
			if st.audioPlayer != nil {
				st.seekAudioToTimelineLocked(0)
				st.audioGraceUntil = now.Add(audioGraceWindow)
			}
		} else {
			next = dur
			st.Playing = false
			ended = true
			if st.audioPlayer != nil {
				st.audioPlayer.Pause()
			}
		}
	}
	st.CurrentTime = next
	tEval = next
	stillPlaying = st.Playing
	st.mu.Unlock()

	if ended {
		st.wakeFromBackground(s)
	}
	return tEval, stillPlaying
}

// seekLive updates CurrentTime and directly repaints the Stage, Timeline, and Timecode
// without rebuilding the Studio widget tree during interactive scrubbing.
func (st *Page) seekLive(s *shell.Shell, proj *motionCatalogEntry, nextSecs float64, dragging bool) {
	dur := math.Max(1.0, proj.DurationSecs)
	clamped := math.Max(0, math.Min(dur, nextSecs))
	now := time.Now()

	st.mu.Lock()
	st.CurrentTime = clamped
	st.scrubbing = dragging
	if st.audioPlayer != nil {
		if dragging {
			// Silence audio during active scrub drags so scrubbing never emits garbled bursts.
			if st.audioPlayer.Playing() {
				st.audioPlayer.Pause()
			}
		} else {
			st.seekAudioToTimelineLocked(clamped)
			st.lastAudioSeek = now
			st.audioGraceUntil = now.Add(audioGraceWindow)
			if st.Playing {
				st.syncAudioLocked(proj)
			}
		}
	}
	st.lastPlayTick = now
	inspectorNeedsSync := !dragging && st.InspectorOpen && st.InspectorTab == "inspector"
	st.mu.Unlock()

	// Headless unit tests (no real window) rely on st.bump(s); live desktop repaints in-place.
	if s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		st.bump(s)
		return
	}
	st.RepaintPlayhead()
	if inspectorNeedsSync {
		st.bump(s)
	}
}

func (st *Page) seekTo(s *shell.Shell, proj *motionCatalogEntry, nextSecs float64) {
	st.seekLive(s, proj, nextSecs, false)
}

func (st *Page) seekRelativeFrames(s *shell.Shell, proj *motionCatalogEntry, delta int) {
	fps := max(1, proj.FPS)
	st.mu.Lock()
	cur := st.CurrentTime
	st.mu.Unlock()
	st.seekLive(s, proj, cur+float64(delta)/float64(fps), false)
}

// TogglePlay toggles playback state on the active film and synchronizes clock + audio.
func (st *Page) TogglePlay(s *shell.Shell) {
	st.mu.Lock()
	proj := st.activeProjectLocked()
	if proj == nil {
		st.mu.Unlock()
		return
	}
	if !st.Playing {
		inSecs, outSecs, hasRange := st.workRangeLocked(math.Max(0.1, proj.DurationSecs))
		if hasRange && (st.CurrentTime < inSecs || st.CurrentTime >= outSecs-0.02) {
			st.CurrentTime = inSecs
		} else if proj.DurationSecs > 0 && st.CurrentTime >= proj.DurationSecs-0.02 {
			st.CurrentTime = 0
			st.TimelineScroll = 0
		}
	}
	st.Playing = !st.Playing
	if st.Playing {
		st.lastPlayTick = time.Now()
	}
	st.syncAudioLocked(proj)
	st.mu.Unlock()
	st.bump(s)
	st.RepaintPlayhead()
}

// ToggleMute toggles audio mute on the active film.
func (st *Page) ToggleMute(s *shell.Shell) {
	st.mu.Lock()
	st.Muted = !st.Muted
	if st.audioPlayer != nil {
		if st.Muted {
			st.audioPlayer.SetVolume(0)
		} else {
			st.audioPlayer.SetVolume(1)
		}
	}
	st.mu.Unlock()
	st.bump(s)
}

// ToggleLoop toggles timeline loop mode on the active film.
func (st *Page) ToggleLoop(s *shell.Shell) {
	st.mu.Lock()
	st.Looping = !st.Looping
	st.mu.Unlock()
	st.bump(s)
}

// ToggleTheaterMode toggles distraction-free full-stage screening, restoring Inspector on exit.
func (st *Page) ToggleTheaterMode(s *shell.Shell) {
	st.mu.Lock()
	if !st.TheaterMode {
		st.prevInspectorOpen = st.InspectorOpen
		st.TheaterMode = true
		st.LeftPaneOpen = false
		st.InspectorOpen = false
	} else {
		st.TheaterMode = false
		st.InspectorOpen = st.prevInspectorOpen
	}
	st.mu.Unlock()
	st.bump(s)
}

// ActiveCatalogPosition returns the 1-based index of the active project in st.Catalog and total count.
func (st *Page) ActiveCatalogPosition() (int, int) {
	st.mu.Lock()
	defer st.mu.Unlock()
	total := len(st.Catalog)
	for i, c := range st.Catalog {
		if c.ID == st.ActiveProjectID {
			return i + 1, total
		}
	}
	return 0, total
}

// OpenAdjacentProject switches to the previous (-1) or next (+1) film in-place without leaving Studio.
func (st *Page) OpenAdjacentProject(s *shell.Shell, delta int) {
	st.mu.Lock()
	n := len(st.Catalog)
	if n <= 1 {
		st.mu.Unlock()
		return
	}
	curIdx := -1
	for i, c := range st.Catalog {
		if c.ID == st.ActiveProjectID {
			curIdx = i
			break
		}
	}
	if curIdx < 0 {
		st.mu.Unlock()
		return
	}
	next := st.Catalog[(curIdx+delta+n)%n]
	st.mu.Unlock()
	st.openProject(s, next)
}

// ZoomTimelineAnchored zooms the timeline by factor while pinning anchorSecs at its current screen X.
func (st *Page) ZoomTimelineAnchored(s *shell.Shell, proj *motionCatalogEntry, factor, anchorSecs float64, trackWidthPx float32) {
	st.mu.Lock()
	prevZoom := st.TimelineZoom
	if prevZoom <= 0 {
		prevZoom = 1.0
	}
	nextZoom := math.Max(0.5, math.Min(16.0, prevZoom*factor))
	st.TimelineZoom = nextZoom
	if nextZoom <= 1.0 || proj == nil || trackWidthPx <= 1 {
		st.TimelineScroll = 0
	} else {
		dur := math.Max(1.0, proj.DurationSecs)
		ratio := float32(math.Max(0, math.Min(1, anchorSecs/dur)))
		prevEff := float32(math.Max(1.0, prevZoom))
		prevSpan := trackWidthPx * prevEff
		nextSpan := trackWidthPx * float32(nextZoom)
		relX := ratio*prevSpan - st.TimelineScroll
		if relX < 0 || relX > trackWidthPx {
			relX = trackWidthPx * 0.5
		}
		maxScroll := max(float32(0), nextSpan-trackWidthPx)
		st.TimelineScroll = max(float32(0), min(maxScroll, ratio*nextSpan-relX))
	}
	st.mu.Unlock()
	st.bump(s)
}

// HandleStudioKey handles NLE / QuickTime keyboard shortcuts when a film is open and focus is not in text input.
func (st *Page) HandleStudioKey(s *shell.Shell, winCtx *myui.Context, k myui.KeyEvent) bool {
	if winCtx != nil && winCtx.FocusTakesText() {
		return false
	}
	st.mu.Lock()
	proj := st.activeProjectLocked()
	cur := st.CurrentTime
	playing := st.Playing
	theater := st.TheaterMode
	selNode := st.SelectedNodeID
	st.mu.Unlock()
	if proj == nil {
		return false
	}
	if k.Mods&(myui.Cmd|myui.Ctrl|myui.Alt) != 0 {
		return false
	}
	switch k.Key {
	case myui.KeySpace, myui.KeyK:
		if k.Mods == 0 {
			st.TogglePlay(s)
			return true
		}
	case myui.KeyLeft:
		if k.Mods == myui.Shift {
			st.seekLive(s, proj, cur-1.0, false)
			return true
		}
		if k.Mods == 0 {
			if playing {
				st.TogglePlay(s)
			}
			st.seekRelativeFrames(s, proj, -1)
			return true
		}
	case myui.KeyRight:
		if k.Mods == myui.Shift {
			st.seekLive(s, proj, cur+1.0, false)
			return true
		}
		if k.Mods == 0 {
			if playing {
				st.TogglePlay(s)
			}
			st.seekRelativeFrames(s, proj, 1)
			return true
		}
	case myui.KeyJ:
		if k.Mods == 0 {
			st.seekLive(s, proj, cur-5.0, false)
			return true
		}
	case myui.KeyL:
		if k.Mods == 0 {
			st.seekLive(s, proj, cur+5.0, false)
			return true
		}
	case myui.Key0, myui.KeyHome:
		if k.Mods == 0 {
			st.seekLive(s, proj, 0, false)
			return true
		}
	case myui.KeyEnd:
		if k.Mods == 0 {
			st.seekLive(s, proj, proj.DurationSecs, false)
			return true
		}
	case myui.KeyM:
		if k.Mods == 0 {
			st.ToggleMute(s)
			return true
		}
	case myui.KeyR:
		if k.Mods == 0 {
			st.ToggleLoop(s)
			return true
		}
	case myui.KeyF:
		if k.Mods == 0 {
			st.ToggleTheaterMode(s)
			return true
		}
	case myui.KeyI:
		if k.Mods == myui.Shift {
			st.mu.Lock()
			st.InspectorOpen = !st.InspectorOpen
			if st.InspectorOpen {
				st.TheaterMode = false
			}
			st.mu.Unlock()
			st.bump(s)
			return true
		}
		if k.Mods == 0 {
			st.SetInPoint(s, cur)
			return true
		}
	case myui.KeyO:
		if k.Mods == 0 {
			st.SetOutPoint(s, cur)
			return true
		}
	case myui.KeyX:
		if k.Mods == 0 {
			st.ClearWorkRange(s)
			return true
		}
	case myui.KeyBackslash:
		if k.Mods == 0 {
			st.mu.Lock()
			st.InspectorOpen = !st.InspectorOpen
			if st.InspectorOpen {
				st.TheaterMode = false
			}
			st.mu.Unlock()
			st.bump(s)
			return true
		}
	case myui.KeyBracketLeft:
		if k.Mods == 0 {
			st.OpenAdjacentProject(s, -1)
			return true
		}
	case myui.KeyBracketRight:
		if k.Mods == 0 {
			st.OpenAdjacentProject(s, 1)
			return true
		}
	case myui.KeyEqual:
		st.ZoomTimelineAnchored(s, proj, 1.5, cur, 900)
		return true
	case myui.KeyMinus:
		if k.Mods == 0 {
			st.ZoomTimelineAnchored(s, proj, 1.0/1.5, cur, 900)
			return true
		}
	case myui.KeyEscape:
		if theater {
			st.ToggleTheaterMode(s)
			return true
		}
		if selNode != "" {
			st.mu.Lock()
			st.SelectedNodeID = ""
			st.mu.Unlock()
			st.bump(s)
			return true
		}
		st.mu.Lock()
		st.closeAudioLocked()
		st.ActiveProjectID = ""
		st.Playing = false
		st.ExportMenuOpen = false
		st.mu.Unlock()
		st.bump(s)
		return true
	}
	return false
}

func (st *Page) workRangeLocked(dur float64) (inSecs, outSecs float64, active bool) {
	if !st.HasInPoint && !st.HasOutPoint {
		return 0, dur, false
	}
	in := 0.0
	if st.HasInPoint {
		in = math.Max(0, math.Min(dur, st.InPointSecs))
	}
	out := dur
	if st.HasOutPoint {
		out = math.Max(0, math.Min(dur, st.OutPointSecs))
	}
	if out < in+0.05 {
		if in+0.05 <= dur {
			out = in + 0.05
		} else {
			in = math.Max(0, out-0.05)
		}
	}
	return in, out, true
}

// WorkRange returns the normalized [In, Out] work area if active.
func (st *Page) WorkRange(dur float64) (float64, float64, bool) {
	if st == nil {
		return 0, dur, false
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	return st.workRangeLocked(dur)
}

// SetInPoint sets the Work-Area In marker at tSecs.
func (st *Page) SetInPoint(s *shell.Shell, tSecs float64) {
	st.mu.Lock()
	proj := st.activeProjectLocked()
	dur := 1.0
	if proj != nil {
		dur = math.Max(0.1, proj.DurationSecs)
	}
	clamped := math.Max(0, math.Min(dur, tSecs))
	st.HasInPoint = true
	st.InPointSecs = clamped
	if st.HasOutPoint && st.OutPointSecs < clamped+0.05 {
		st.OutPointSecs = math.Min(dur, clamped+0.05)
	}
	st.mu.Unlock()
	st.bump(s)
}

// SetOutPoint sets the Work-Area Out marker at tSecs.
func (st *Page) SetOutPoint(s *shell.Shell, tSecs float64) {
	st.mu.Lock()
	proj := st.activeProjectLocked()
	dur := 1.0
	if proj != nil {
		dur = math.Max(0.1, proj.DurationSecs)
	}
	clamped := math.Max(0, math.Min(dur, tSecs))
	st.HasOutPoint = true
	st.OutPointSecs = clamped
	if st.HasInPoint && st.InPointSecs > clamped-0.05 {
		st.InPointSecs = math.Max(0, clamped-0.05)
	}
	st.mu.Unlock()
	st.bump(s)
}

// ClearWorkRange removes active In/Out markers.
func (st *Page) ClearWorkRange(s *shell.Shell) {
	st.mu.Lock()
	if !st.HasInPoint && !st.HasOutPoint {
		st.mu.Unlock()
		return
	}
	st.HasInPoint = false
	st.InPointSecs = 0
	st.HasOutPoint = false
	st.OutPointSecs = 0
	st.mu.Unlock()
	st.bump(s)
}
