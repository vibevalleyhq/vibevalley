package video

import (
	"image"
	"testing"
	"time"

	"github.com/egoist/mygo/audio"
	myui "github.com/egoist/mygo/ui"
)

func TestLivePlayheadAdvanceAndAutoFollow(t *testing.T) {
	st := New()
	proj := &motionCatalogEntry{
		ID:           "demo",
		Name:         "Demo",
		FPS:          60,
		DurationSecs: 10.0,
	}
	st.mu.Lock()
	st.Catalog = []*motionCatalogEntry{proj}
	st.ActiveProjectID = proj.ID
	st.mu.Unlock()

	st.transport.mu.Lock()
	st.transport.setPlayingLocked(true)
	st.transport.PlaybackRate = 1.0
	st.transport.CurrentTime = 1.0
	st.transport.lastPlayTick = time.Now().Add(-50 * time.Millisecond)
	st.transport.mu.Unlock()

	t1, still := st.AdvancePlaybackTick(nil, proj)
	if !still {
		t.Fatalf("expected stillPlaying=true mid-clip")
	}
	if t1 <= 1.0 {
		t.Fatalf("expected CurrentTime to advance past 1.0, got %f", t1)
	}
	liveT, _, livePlaying := st.LivePlayhead()
	if liveT != t1 || !livePlaying {
		t.Fatalf("LivePlayhead() = (%f, %v), want (%f, true)", liveT, livePlaying, t1)
	}

	st.AutoFollowTimelineScroll(240.0)
	_, scroll, _ := st.LivePlayhead()
	if scroll != 240.0 {
		t.Fatalf("AutoFollowTimelineScroll scroll = %f, want 240", scroll)
	}
}

func TestStudioKeyboardShortcutsTheaterModeAndAnchoredZoom(t *testing.T) {
	st := New()
	p1 := &motionCatalogEntry{ID: "film-1", Name: "Film 1", FPS: 60, DurationSecs: 60.0}
	p2 := &motionCatalogEntry{ID: "film-2", Name: "Film 2", FPS: 60, DurationSecs: 30.0}
	st.mu.Lock()
	st.Catalog = []*motionCatalogEntry{p1, p2}
	st.ActiveProjectID = p1.ID
	st.layout.InspectorOpen = true
	st.layout.LeftPaneOpen = true
	st.mu.Unlock()

	st.transport.mu.Lock()
	st.transport.CurrentTime = 30.0
	st.transport.mu.Unlock()

	if !st.HandleStudioKey(nil, nil, myui.KeyEvent{Key: myui.KeySpace}) || !st.Snapshot().Playing {
		t.Fatalf("Space should start playback")
	}
	if !st.HandleStudioKey(nil, nil, myui.KeyEvent{Key: myui.KeyRight}) || st.Snapshot().Playing {
		t.Fatalf("Right arrow should pause and step +1 frame")
	}
	if !st.HandleStudioKey(nil, nil, myui.KeyEvent{Key: myui.KeyM}) || !st.Snapshot().Muted {
		t.Fatalf("M should mute")
	}
	if !st.HandleStudioKey(nil, nil, myui.KeyEvent{Key: myui.KeyR}) || !st.Snapshot().Looping {
		t.Fatalf("R should toggle loop")
	}
	if !st.HandleStudioKey(nil, nil, myui.KeyEvent{Key: myui.KeyF}) || !st.layout.TheaterMode || st.Snapshot().InspectorOpen || st.Snapshot().LeftPaneOpen {
		t.Fatalf("F should enter TheaterMode and hide both side panes")
	}
	if !st.HandleStudioKey(nil, nil, myui.KeyEvent{Key: myui.KeyEscape}) || st.layout.TheaterMode || !st.Snapshot().InspectorOpen || !st.Snapshot().LeftPaneOpen {
		t.Fatalf("Esc should exit TheaterMode and restore both side panes")
	}
	_, scroll, _ := st.LivePlayhead()
	if !st.HandleStudioKey(nil, nil, myui.KeyEvent{Key: myui.KeyEqual}) || st.Snapshot().TimelineZoom <= 1.0 {
		t.Fatalf("= should zoom timeline anchored around playhead at 30s (zoom=%v)", st.Snapshot().TimelineZoom)
	}
	_, scroll, _ = st.LivePlayhead()
	if scroll <= 0 {
		t.Fatalf("= should advance anchored timeline scroll past 0, got %v", scroll)
	}
	if !st.HandleStudioKey(nil, nil, myui.KeyEvent{Key: myui.KeyBracketRight}) || st.Snapshot().ActiveProject != "film-2" {
		t.Fatalf("] should switch to adjacent film-2, got %q", st.Snapshot().ActiveProject)
	}

	// Test I / O / X Work-Area Range & loop clamping.
	st.transport.mu.Lock()
	st.transport.CurrentTime = 4.0
	st.transport.mu.Unlock()
	if !st.HandleStudioKey(nil, nil, myui.KeyEvent{Key: myui.KeyI}) {
		t.Fatalf("I should set In point")
	}
	st.transport.mu.Lock()
	st.transport.CurrentTime = 8.0
	st.transport.mu.Unlock()
	if !st.HandleStudioKey(nil, nil, myui.KeyEvent{Key: myui.KeyO}) {
		t.Fatalf("O should set Out point")
	}
	inS, outS, active := st.WorkRange(30.0)
	if !active || inS != 4.0 || outS != 8.0 {
		t.Fatalf("WorkRange = (%v, %v, %v), want (4, 8, true)", inS, outS, active)
	}
	st.transport.mu.Lock()
	st.transport.Looping = true
	st.transport.setPlayingLocked(true)
	st.transport.CurrentTime = 8.05
	st.transport.lastPlayTick = time.Now().Add(-16 * time.Millisecond)
	st.transport.mu.Unlock()
	wrapped, still := st.AdvancePlaybackTick(nil, p2)
	if !still || wrapped != 4.0 {
		t.Fatalf("expected work-area loop wrap to 4.0, got (%v, still=%v)", wrapped, still)
	}
	if !st.HandleStudioKey(nil, nil, myui.KeyEvent{Key: myui.KeyX}) {
		t.Fatalf("X should clear WorkRange")
	}
	if _, _, stillActive := st.WorkRange(30.0); stillActive {
		t.Fatalf("expected WorkRange cleared after X")
	}
}

func TestAudioPlaybackGraceScrubPitchAndLoopAuthority(t *testing.T) {
	// 2 seconds of silent stereo PCM at 48kHz in memory (no CoreAudio hardware required).
	snd := audio.NewSound(48000, 2, make([]float32, 48000*2*2))
	pl := snd.NewPlayer()
	defer pl.Close()

	st := New()
	proj := &motionCatalogEntry{
		ID:           "aud-test",
		Name:         "Audio Test",
		FPS:          60,
		DurationSecs: 5.0,
		PosterTime:   2.5,
	}

	// Normal openProject starts at 0.0s, while openProjectAt preserves explicit hover timestamp.
	st.openProject(nil, proj)
	if cur, _, _ := st.LivePlayhead(); cur != 0 {
		t.Fatalf("openProject CurrentTime = %v, want 0", cur)
	}
	st.openProjectAt(nil, proj, 1.75)
	if cur, _, _ := st.LivePlayhead(); cur != 1.75 {
		t.Fatalf("openProjectAt CurrentTime = %v, want 1.75", cur)
	}

	// Attach player, verify settings: single loop authority (player.Loop() == false) and pitch preservation.
	st.transport.mu.Lock()
	st.transport.audioPlayer = pl
	st.transport.Looping = true
	st.transport.PlaybackRate = 2.0
	st.transport.applyAudioPlayerSettingsLocked()
	if pl.Loop() {
		st.transport.mu.Unlock()
		t.Fatalf("expected low-level audioPlayer.Loop() == false so AdvancePlaybackTick owns looping")
	}
	if !pl.PreservesPitch() {
		st.transport.mu.Unlock()
		t.Fatalf("expected PreservesPitch() == true at 2.0x speed")
	}
	st.transport.PlaybackRate = 1.0
	st.transport.applyAudioPlayerSettingsLocked()
	if pl.PreservesPitch() {
		st.transport.mu.Unlock()
		t.Fatalf("expected PreservesPitch() == false at 1.0x speed")
	}

	// Grace window: even if audio position lags at 0.0s right after Play, CurrentTime must advance monotonically.
	st.transport.setPlayingLocked(true)
	st.transport.CurrentTime = 0.50
	st.transport.lastPlayTick = time.Now().Add(-20 * time.Millisecond)
	st.transport.audioGraceUntil = time.Now().Add(300 * time.Millisecond)
	st.transport.mu.Unlock()

	t1, still := st.AdvancePlaybackTick(nil, proj)
	if !still || t1 <= 0.50 {
		t.Fatalf("expected monotonic advance during audio grace window, got t1=%v still=%v", t1, still)
	}

	// Scrubbing while playing transitions Phase -> TransportScrubbing (never Playing && Scrubbing),
	// pauses audio, and cleanly restores TransportPlaying on release.
	st.seekLive(nil, proj, 1.25, true)
	if !st.IsScrubbing() {
		t.Fatalf("expected IsScrubbing()=true during active drag")
	}
	if _, _, livePlaying := st.LivePlayhead(); livePlaying {
		t.Fatalf("TransportPhase must never report Playing=true while Scrubbing")
	}
	tHold, _ := st.AdvancePlaybackTick(nil, proj)
	if tHold != 1.25 {
		t.Fatalf("expected AdvancePlaybackTick to hold at 1.25 while scrubbing, got %v", tHold)
	}
	if pl.Playing() {
		t.Fatalf("expected audio paused during active scrub drag")
	}
	st.seekLive(nil, proj, 1.50, false)
	if st.IsScrubbing() {
		t.Fatalf("expected IsScrubbing()=false after seekLive release")
	}
	cur, _, resumed := st.LivePlayhead()
	if cur != 1.50 || !resumed {
		t.Fatalf("expected CurrentTime=1.50 and resumed=true after seekLive release, got (%v, %v)", cur, resumed)
	}
	st.Close()
}

func TestStudioClickPlayAdvancesFramesOnRetainedStage(t *testing.T) {
	pg, sh := newTestVideoShell(t)
	proj := pg.Catalog[0]
	pg.openProject(sh, proj)

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			_ = sh.Rev.Get()
			pg.Render(sh)
		})
	}, 1440, 900)
	tester.Frame()

	if snap := pg.Snapshot(); snap.Playing || snap.CurrentTime != 0 {
		t.Fatalf("expected initial paused at 0s, got playing=%v t=%v", snap.Playing, snap.CurrentTime)
	}
	if err := tester.Click("video-play-btn"); err != nil {
		t.Fatalf("click video-play-btn: %v", err)
	}
	for range 3 {
		time.Sleep(20 * time.Millisecond)
		tester.Frame()
	}
	snap := pg.Snapshot()
	if !snap.Playing {
		t.Fatalf("expected Playing=true after clicking video-play-btn")
	}
	if snap.CurrentTime <= 0 {
		t.Fatalf("expected CurrentTime to advance on retained stage after clicking Play, got %v", snap.CurrentTime)
	}
}

func TestHoverPreviewGatedDuringPlaybackAndLookaheadWrap(t *testing.T) {
	st := New()
	defer st.Close()

	entry := &motionCatalogEntry{
		ID:           "busy-film",
		Name:         "Busy Film",
		Root:         t.TempDir(),
		FPS:          30,
		DurationSecs: 10.0,
	}
	cachedBM := myui.NewBitmap(image.NewRGBA(image.Rect(0, 0, 16, 9)))

	st.mu.Lock()
	st.Catalog = []*motionCatalogEntry{entry}
	st.ActiveProjectID = entry.ID
	st.mu.Unlock()

	st.transport.mu.Lock()
	st.transport.setPlayingLocked(true)
	st.transport.Looping = true
	st.transport.HasInPoint = true
	st.transport.InPointSecs = 2.0
	st.transport.HasOutPoint = true
	st.transport.OutPointSecs = 4.0
	st.transport.lastPlayTick = time.Now()
	st.transport.mu.Unlock()

	if !st.IsPlaybackBusy() {
		t.Fatal("expected IsPlaybackBusy() == true while Playing")
	}
	// Lookahead wraps back to work-area InPoint when crossing OutPoint in loop mode.
	if got := st.NextPlaybackLookahead(3.99, entry); got != 2.0 {
		t.Fatalf("NextPlaybackLookahead wrap = %v, want 2.0", got)
	}

	// Pre-populated hover cache still serves in O(1) during playback, while misses refuse background work.
	st.hoverThumbMu.Lock()
	st.hoverThumbCache = map[string]*myui.Bitmap{"busy-film:60": cachedBM}
	st.hoverThumbInFlight = make(map[string]bool)
	st.hoverThumbMu.Unlock()

	if got := st.HoverPreviewBitmap(nil, entry, 5.0, myui.Element{}); got != cachedBM {
		t.Fatal("expected warm hover thumbnail cache hit during playback")
	}
	if miss := st.HoverPreviewBitmap(nil, entry, 1.0, myui.Element{}); miss != nil {
		t.Fatal("expected nil on cold hover thumbnail during active playback")
	}
	st.hoverThumbMu.Lock()
	inFlight := len(st.hoverThumbInFlight)
	st.hoverThumbMu.Unlock()
	if inFlight != 0 {
		t.Fatalf("expected 0 hoverThumbInFlight jobs queued while playing, got %d", inFlight)
	}
}

func TestThreeTrackVideoStateIsolationAndLockSeparation(t *testing.T) {
	pg, sh := newTestVideoShell(t)
	proj := pg.Catalog[0]
	pg.openProject(sh, proj)

	shellRev0 := sh.Rev.Peek()
	catRev0 := pg.catalogRev.Peek()
	docRev0 := pg.docRev.Peek()
	tlRev0 := pg.timelineRev.Peek()

	// Track 1: Leaf signal toggles never bump Shell.Rev or unrelated page domains.
	pg.ExportMenuOpen.Set(true)
	if !pg.Snapshot().ExportMenuOpen {
		t.Fatal("expected ExportMenuOpen reflected directly from single-source Signal")
	}
	if sh.Rev.Peek() != shellRev0 || pg.docRev.Peek() != docRev0 || pg.timelineRev.Peek() != tlRev0 {
		t.Fatal("toggling Track 1 ExportMenuOpen signal polluted domain or shell revision signals")
	}

	// Track 2: Export progress updates wake ExportJobSig without bumping docRev, catalogRev, timelineRev, or Shell.Rev.
	pg.mu.Lock()
	gen := pg.exportJob.Begin("mp4")
	pg.exportJob.Advance(gen, 0.42)
	jobSnap := pg.exportJob
	pg.mu.Unlock()
	pg.publishExportJobOnUI(jobSnap)

	if got := pg.ExportJobSig.Peek(); !got.Running() || got.Progress != 0.42 {
		t.Fatalf("unexpected ExportJobSig state: %+v", got)
	}
	if sh.Rev.Peek() != shellRev0 || pg.catalogRev.Peek() != catRev0 || pg.docRev.Peek() != docRev0 || pg.timelineRev.Peek() != tlRev0 {
		t.Fatal("Track 2 ExportJobSig progress polluted unrelated domain or shell revision signals")
	}

	// Track 3: 60Hz TransportClock advances even while Page.mu is held by document/catalog work.
	pg.transport.mu.Lock()
	pg.transport.setPlayingLocked(true)
	pg.transport.CurrentTime = 0.5
	pg.transport.lastPlayTick = time.Now().Add(-16 * time.Millisecond)
	pg.transport.mu.Unlock()

	pg.mu.Lock()
	done := make(chan float64, 1)
	go func() {
		tNext, _ := pg.AdvancePlaybackTick(nil, proj)
		done <- tNext
	}()
	select {
	case tNext := <-done:
		pg.mu.Unlock()
		if tNext <= 0.5 {
			t.Fatalf("expected AdvancePlaybackTick to advance > 0.5 while Page.mu held, got %v", tNext)
		}
	case <-time.After(500 * time.Millisecond):
		pg.mu.Unlock()
		t.Fatal("Track 3 AdvancePlaybackTick deadlocked or blocked behind Page.mu")
	}
}

func BenchmarkVideoScrub_LiveRepaint(b *testing.B) {
	st := New()
	b.ReportAllocs()
	for i := range b.N {
		st.transport.mu.Lock()
		st.transport.CurrentTime = float64(i%7200) / 60.0
		st.transport.mu.Unlock()
		st.RepaintPlayhead()
	}
}
