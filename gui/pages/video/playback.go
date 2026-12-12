package video

import (
	"math"
	"time"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/shell/desktop"
)

// LivePlayhead returns the live playback timestamp, timeline scroll offset, and playing flag
// from the narrow TransportClock lock without touching Page.mu or rebuilding widgets.
func (st *Page) LivePlayhead() (currentTime float64, scrollOffset float32, playing bool) {
	if st == nil {
		return 0, 0, false
	}
	st.transport.mu.Lock()
	currentTime = st.transport.CurrentTime
	scrollOffset = st.transport.TimelineScroll
	playing = st.transport.playingLocked()
	st.transport.mu.Unlock()
	return currentTime, scrollOffset, playing
}

// StudioPlaybackState reports whether the user is currently inside Studio view and whether playback is active.
func (st *Page) StudioPlaybackState() (inStudio, playing bool) {
	if st == nil {
		return false, false
	}
	st.mu.Lock()
	inStudio = st.ActiveProjectID != ""
	st.mu.Unlock()
	st.transport.mu.Lock()
	playing = st.transport.playingLocked()
	st.transport.mu.Unlock()
	return inStudio, playing
}

// IsPlaybackBusy reports whether active playback or interactive scrubbing is running
// (including a 400ms cooldown window) so background thumbnail tasks stay out of the render path.
func (st *Page) IsPlaybackBusy() bool {
	if st == nil {
		return false
	}
	st.transport.mu.Lock()
	busy := st.transport.Phase != TransportPaused ||
		(!st.transport.lastPlayTick.IsZero() && time.Since(st.transport.lastPlayTick) < 400*time.Millisecond)
	st.transport.mu.Unlock()
	return busy
}

// IsScrubbing reports whether the user is actively dragging the timeline playhead.
func (st *Page) IsScrubbing() bool {
	if st == nil {
		return false
	}
	st.transport.mu.Lock()
	sc := st.transport.scrubbingLocked()
	st.transport.mu.Unlock()
	return sc
}

// NextPlaybackLookahead returns the predicted next frame timestamp for background evaluation.
func (st *Page) NextPlaybackLookahead(tNow float64, proj *motionCatalogEntry) float64 {
	if st == nil || proj == nil {
		return tNow
	}
	fps := max(1, proj.FPS)
	st.transport.mu.Lock()
	rate := st.transport.PlaybackRate
	if rate <= 0 {
		rate = 1.0
	}
	looping := st.transport.Looping
	dur := math.Max(0.1, proj.DurationSecs)
	inSecs, outSecs, hasRange := st.transport.workRangeLocked(dur)
	st.transport.mu.Unlock()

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
	st.transport.mu.Lock()
	st.transport.lastStageDrawDur = d
	st.transport.mu.Unlock()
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
		st.transport.mu.Lock()
		lastDur = st.transport.lastStageDrawDur
		st.transport.mu.Unlock()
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
	st.transport.mu.Lock()
	st.transport.TimelineScroll = nextScroll
	st.transport.mu.Unlock()
}

// RepaintPlayhead directly repaints only the Stage, Timeline Canvas, and Timecode readout
// (zero widget rebuilds, <2µs UI cost).
func (st *Page) RepaintPlayhead() {
	if st == nil {
		return
	}
	st.transport.repaintElements()
}

// AdvancePlaybackTick advances the active film clock monotonically on each vsync frame using
// wall-clock delta gently phase-locked (PLL) to CoreAudio position to eliminate 20Hz audio buffer judder.
func (st *Page) AdvancePlaybackTick(s *shell.Shell, proj *motionCatalogEntry) (tEval float64, stillPlaying bool) {
	tc := &st.transport
	tc.mu.Lock()
	if !tc.playingLocked() || proj == nil {
		tEval = tc.CurrentTime
		stillPlaying = tc.playingLocked()
		tc.mu.Unlock()
		return tEval, stillPlaying
	}

	now := time.Now()
	dt := 1.0 / 60.0
	if !tc.lastPlayTick.IsZero() {
		if d := now.Sub(tc.lastPlayTick).Seconds(); d > 0 && d < 0.1 {
			dt = d
		}
	}
	tc.lastPlayTick = now

	rate := tc.PlaybackRate
	if rate <= 0 {
		rate = 1.0
	}
	prev := tc.CurrentTime
	wallNext := prev + dt*rate
	next := wallNext

	if tc.audioPlayer != nil {
		_, inAudioRange := tc.audioTargetSecsLocked(wallNext)
		if !tc.audioPlayer.Playing() && inAudioRange {
			tc.CurrentTime = wallNext
			tc.syncAudioLocked(proj)
		} else if tc.audioPlayer.Playing() && !inAudioRange {
			tc.audioPlayer.Pause()
		} else if tc.audioPlayer.Playing() && inAudioRange && now.After(tc.audioGraceUntil) &&
			(tc.lastAudioPLL.IsZero() || now.Sub(tc.lastAudioPLL) >= 60*time.Millisecond) {
			tc.lastAudioPLL = now
			audPos := tc.audioClipStart + tc.audioPlayer.Position().Seconds()
			drift := audPos - wallNext
			if drift > 0.15 {
				next = math.Max(prev, audPos)
			} else if drift < -0.40 {
				next = prev
			} else {
				next = math.Max(prev, wallNext+drift*0.18)
			}
		}
	}

	dur := math.Max(0.1, proj.DurationSecs)
	inSecs, outSecs, hasRange := tc.workRangeLocked(dur)
	ended := false
	if hasRange && tc.Looping && next >= outSecs {
		next = inSecs
		if tc.audioPlayer != nil {
			tc.seekAudioToTimelineLocked(inSecs)
			tc.audioGraceUntil = now.Add(audioGraceWindow)
		}
	} else if next >= dur {
		if tc.Looping {
			next = 0
			tc.TimelineScroll = 0
			if tc.audioPlayer != nil {
				tc.seekAudioToTimelineLocked(0)
				tc.audioGraceUntil = now.Add(audioGraceWindow)
			}
		} else {
			next = dur
			tc.setPlayingLocked(false)
			ended = true
			if tc.audioPlayer != nil {
				tc.audioPlayer.Pause()
			}
		}
	}
	tc.CurrentTime = next
	tEval = next
	stillPlaying = tc.playingLocked()
	tc.mu.Unlock()

	if ended {
		st.wakeDomainsFromBackground(s, VideoDomainTimeline|VideoDomainInspector)
	}
	return tEval, stillPlaying
}

// seekLive transitions TransportClock into TransportScrubbing while dragging (pausing audio cleanly
// and remembering whether playback was active) and restores TransportPlaying or TransportPaused on release.
func (st *Page) seekLive(s *shell.Shell, proj *motionCatalogEntry, nextSecs float64, dragging bool) {
	dur := math.Max(1.0, proj.DurationSecs)
	clamped := math.Max(0, math.Min(dur, nextSecs))
	now := time.Now()

	tc := &st.transport
	tc.mu.Lock()
	tc.CurrentTime = clamped
	if dragging {
		if tc.Phase == TransportPlaying {
			tc.resumeAfterScrub = true
		}
		tc.Phase = TransportScrubbing
		if tc.audioPlayer != nil && tc.audioPlayer.Playing() {
			tc.audioPlayer.Pause()
		}
	} else {
		resume := tc.Phase == TransportPlaying || (tc.Phase == TransportScrubbing && tc.resumeAfterScrub)
		tc.setPlayingLocked(resume)
		if tc.audioPlayer != nil {
			tc.seekAudioToTimelineLocked(clamped)
			tc.lastAudioSeek = now
			tc.audioGraceUntil = now.Add(audioGraceWindow)
			if tc.playingLocked() {
				tc.syncAudioLocked(proj)
			}
		}
	}
	tc.lastPlayTick = now
	tc.mu.Unlock()

	if s == nil || s.Host == nil || s.Host.MainWindow() == nil {
		st.bumpDomains(s, VideoDomainTimeline|VideoDomainInspector)
		st.RepaintPlayhead()
		return
	}
	st.RepaintPlayhead()
	if !dragging {
		st.mu.Lock()
		inspectorNeedsSync := st.layout.InspectorOpen && st.layout.InspectorTab == "inspector"
		st.mu.Unlock()
		if inspectorNeedsSync {
			st.bumpDomains(s, VideoDomainInspector)
		}
	}
}

func (st *Page) seekTo(s *shell.Shell, proj *motionCatalogEntry, nextSecs float64) {
	st.seekLive(s, proj, nextSecs, false)
}

func (st *Page) seekRelativeFrames(s *shell.Shell, proj *motionCatalogEntry, delta int) {
	fps := max(1, proj.FPS)
	cur, _, _ := st.LivePlayhead()
	st.seekLive(s, proj, cur+float64(delta)/float64(fps), false)
}

// TogglePlay toggles playback state on the active film and synchronizes clock + audio.
func (st *Page) TogglePlay(s *shell.Shell) {
	st.mu.Lock()
	proj := st.activeProjectLocked()
	st.mu.Unlock()
	if proj == nil {
		return
	}
	tc := &st.transport
	tc.mu.Lock()
	nextPlaying := !tc.playingLocked()
	if nextPlaying {
		inSecs, outSecs, hasRange := tc.workRangeLocked(math.Max(0.1, proj.DurationSecs))
		if hasRange && (tc.CurrentTime < inSecs || tc.CurrentTime >= outSecs-0.02) {
			tc.CurrentTime = inSecs
		} else if proj.DurationSecs > 0 && tc.CurrentTime >= proj.DurationSecs-0.02 {
			tc.CurrentTime = 0
			tc.TimelineScroll = 0
		}
		tc.lastPlayTick = time.Now()
	}
	tc.setPlayingLocked(nextPlaying)
	tc.syncAudioLocked(proj)
	tc.mu.Unlock()

	st.bumpDomains(s, VideoDomainTimeline|VideoDomainInspector)
	st.RepaintPlayhead()
}

// ToggleMute toggles audio mute on the active film.
func (st *Page) ToggleMute(s *shell.Shell) {
	tc := &st.transport
	tc.mu.Lock()
	tc.Muted = !tc.Muted
	if tc.audioPlayer != nil {
		if tc.Muted {
			tc.audioPlayer.SetVolume(0)
		} else {
			tc.audioPlayer.SetVolume(1)
		}
	}
	tc.mu.Unlock()
	st.bumpDomains(s, VideoDomainTimeline)
}

// ToggleLoop toggles timeline loop mode on the active film.
func (st *Page) ToggleLoop(s *shell.Shell) {
	st.transport.mu.Lock()
	st.transport.Looping = !st.transport.Looping
	st.transport.mu.Unlock()
	st.bumpDomains(s, VideoDomainTimeline)
}

// ToggleTheaterMode toggles distraction-free full-stage screening, restoring saved panes on exit.
func (st *Page) ToggleTheaterMode(s *shell.Shell) {
	st.mu.Lock()
	st.layout.ToggleTheater()
	st.mu.Unlock()
	st.bumpDomains(s, VideoDomainChrome)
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
	tc := &st.transport
	tc.mu.Lock()
	prevZoom := tc.TimelineZoom
	if prevZoom <= 0 {
		prevZoom = 1.0
	}
	nextZoom := math.Max(0.5, math.Min(16.0, prevZoom*factor))
	tc.TimelineZoom = nextZoom
	if nextZoom <= 1.0 || proj == nil || trackWidthPx <= 1 {
		tc.TimelineScroll = 0
	} else {
		dur := math.Max(1.0, proj.DurationSecs)
		ratio := float32(math.Max(0, math.Min(1, anchorSecs/dur)))
		prevEff := float32(math.Max(1.0, prevZoom))
		prevSpan := trackWidthPx * prevEff
		nextSpan := trackWidthPx * float32(nextZoom)
		relX := ratio*prevSpan - tc.TimelineScroll
		if relX < 0 || relX > trackWidthPx {
			relX = trackWidthPx * 0.5
		}
		maxScroll := max(float32(0), nextSpan-trackWidthPx)
		tc.TimelineScroll = max(float32(0), min(maxScroll, ratio*nextSpan-relX))
	}
	tc.mu.Unlock()
	st.bumpDomains(s, VideoDomainTimeline)
	st.RepaintPlayhead()
}

// HandleStudioKey handles NLE / QuickTime keyboard shortcuts when a film is open and focus is not in text input.
func (st *Page) HandleStudioKey(s *shell.Shell, winCtx *myui.Context, k myui.KeyEvent) bool {
	if winCtx != nil && winCtx.FocusTakesText() {
		return false
	}
	st.ensureSignals()
	st.mu.Lock()
	proj := st.activeProjectLocked()
	theater := st.layout.TheaterMode
	selNode := st.SelectedNodeID
	st.mu.Unlock()
	if proj == nil {
		return false
	}
	if k.Mods&(myui.Cmd|myui.Ctrl|myui.Alt) != 0 {
		return false
	}
	cur, _, playing := st.LivePlayhead()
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
			st.layout.ToggleInspector()
			st.mu.Unlock()
			st.bumpDomains(s, VideoDomainChrome)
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
			st.layout.ToggleInspector()
			st.mu.Unlock()
			st.bumpDomains(s, VideoDomainChrome)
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
			st.setSelectedNodeLocked("")
			st.mu.Unlock()
			st.bumpDomains(s, VideoDomainInspector)
			st.RepaintPlayhead()
			return true
		}
		st.transport.mu.Lock()
		st.transport.closeAudioLocked()
		st.transport.setPlayingLocked(false)
		st.transport.mu.Unlock()
		st.mu.Lock()
		st.ActiveProjectID = ""
		st.mu.Unlock()
		if st.ExportMenuOpen.Peek() {
			st.ExportMenuOpen.Set(false)
		}
		st.bump(s)
		return true
	}
	return false
}

// WorkRange returns the normalized [In, Out] work area if active.
func (st *Page) WorkRange(dur float64) (float64, float64, bool) {
	if st == nil {
		return 0, dur, false
	}
	st.transport.mu.Lock()
	defer st.transport.mu.Unlock()
	return st.transport.workRangeLocked(dur)
}

// SetInPoint sets the Work-Area In marker at tSecs.
func (st *Page) SetInPoint(s *shell.Shell, tSecs float64) {
	st.mu.Lock()
	proj := st.activeProjectLocked()
	st.mu.Unlock()
	dur := 1.0
	if proj != nil {
		dur = math.Max(0.1, proj.DurationSecs)
	}
	clamped := math.Max(0, math.Min(dur, tSecs))
	tc := &st.transport
	tc.mu.Lock()
	tc.HasInPoint = true
	tc.InPointSecs = clamped
	if tc.HasOutPoint && tc.OutPointSecs < clamped+0.05 {
		tc.OutPointSecs = math.Min(dur, clamped+0.05)
	}
	tc.mu.Unlock()
	st.bumpDomains(s, VideoDomainTimeline)
	st.RepaintPlayhead()
}

// SetOutPoint sets the Work-Area Out marker at tSecs.
func (st *Page) SetOutPoint(s *shell.Shell, tSecs float64) {
	st.mu.Lock()
	proj := st.activeProjectLocked()
	st.mu.Unlock()
	dur := 1.0
	if proj != nil {
		dur = math.Max(0.1, proj.DurationSecs)
	}
	clamped := math.Max(0, math.Min(dur, tSecs))
	tc := &st.transport
	tc.mu.Lock()
	tc.HasOutPoint = true
	tc.OutPointSecs = clamped
	if tc.HasInPoint && tc.InPointSecs > clamped-0.05 {
		tc.InPointSecs = math.Max(0, clamped-0.05)
	}
	tc.mu.Unlock()
	st.bumpDomains(s, VideoDomainTimeline)
	st.RepaintPlayhead()
}

// ClearWorkRange removes active In/Out markers.
func (st *Page) ClearWorkRange(s *shell.Shell) {
	tc := &st.transport
	tc.mu.Lock()
	if !tc.HasInPoint && !tc.HasOutPoint {
		tc.mu.Unlock()
		return
	}
	tc.HasInPoint = false
	tc.InPointSecs = 0
	tc.HasOutPoint = false
	tc.OutPointSecs = 0
	tc.mu.Unlock()
	st.bumpDomains(s, VideoDomainTimeline)
	st.RepaintPlayhead()
}
