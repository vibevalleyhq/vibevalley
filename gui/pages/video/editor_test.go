package video_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/gui/pages/video"
	"vibevalley.dev/vibevalley/pkg/motion"
)

func TestTimelineStatePureKeyframeAndSeekOperations(t *testing.T) {
	st := &video.TimelineState{
		DurationSecs: 10.0,
		FPS:          30,
		NextKFSeq:    1,
	}

	if got := st.Seek(-2); got != 0 {
		t.Fatalf("expected Seek(-2) clamped to 0, got %v", got)
	}
	if got := st.Seek(12); got != 10 {
		t.Fatalf("expected Seek(12) clamped to 10, got %v", got)
	}
	st.Seek(2.5)
	st.StepFrame(15) // +0.5s at 30fps
	if st.CurrentTime != 3.0 {
		t.Fatalf("expected CurrentTime=3.0 after +15 frames, got %v", st.CurrentTime)
	}

	kf2 := st.AddKeyframe("camera.zoom", 1.2)
	st.Seek(1.0)
	kf1 := st.AddKeyframe("camera.zoom", 1.0)
	if len(st.Keyframes) != 2 || st.Keyframes[0].ID != kf1.ID || st.Keyframes[1].ID != kf2.ID {
		t.Fatalf("expected keyframes sorted by TimeSecs: %+v", st.Keyframes)
	}
	if !st.NudgeSelectedKeyframe(0.25) || st.Keyframes[0].Value != 1.25 {
		t.Fatalf("expected selected keyframe nudged to 1.25, got %+v", st.Keyframes[0])
	}

	if !st.RemoveSelectedKeyframe() || len(st.Keyframes) != 1 {
		t.Fatalf("expected RemoveSelectedKeyframe to remove kf1")
	}
}

func TestPropStepperClickCallbacks(t *testing.T) {
	val := 10.0
	tester := myui.NewTester(func() {
		video.PropStepper(design.LightPalette, video.PropStepperProps{
			Label:     "Scale",
			ValueText: "10.0",
			BaseID:    "prop-scale",
			OnStep:    func(d float64) { val += d },
		})
	}, 320, 80)
	defer tester.Close()
	tester.Frame()

	if err := tester.Click("prop-scale-inc"); err != nil {
		t.Fatalf("click prop-scale-inc: %v", err)
	}
	if err := tester.Click("prop-scale-dec"); err != nil {
		t.Fatalf("click prop-scale-dec: %v", err)
	}
	if err := tester.Click("prop-scale-dec"); err != nil {
		t.Fatalf("click prop-scale-dec second time: %v", err)
	}
	if val != 9.0 {
		t.Fatalf("expected val=9.0 after +1 -1 -1, got %v", val)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestTimelineBarTransportAndKeyframeControls(t *testing.T) {
	var playHits, stepDelta, zoomInHits, rateHits, loopHits, addKFHits int
	var selectedScene string
	var nudgeDelta float64

	tester := myui.NewTester(func() {
		video.TimelineBar(design.LightPalette, video.TimelineBarProps{
			Initial: video.TimelineLiveState{
				CurrentTime:  1.0,
				DurationSecs: 8.0,
				FPS:          30,
				PlaybackRate: 1.0,
				TimelineZoom: 1.0,
				SelectedKFID: "kf-1",
				Scenes: []video.SceneTrack{
					{ID: "sc-1", Label: "Intro", StartSecs: 0, DurationSecs: 4},
					{ID: "sc-2", Label: "Demo", StartSecs: 4, DurationSecs: 4},
				},
				AudioTracks: []video.AudioTrack{
					{ID: "aud-1", Label: "BGM", Gain: 0.8},
				},
				Keyframes: []video.KeyframeItem{
					{ID: "kf-1", Track: "camera.zoom", TimeSecs: 1.0, Value: 1.0},
				},
			},
			OnTogglePlay:      func() { playHits++ },
			OnStepFrame:       func(d int) { stepDelta += d },
			OnZoomIn:          func() { zoomInHits++ },
			OnCycleRate:       func() { rateHits++ },
			OnToggleLoop:      func() { loopHits++ },
			OnSelectScene:     func(sc video.SceneTrack) { selectedScene = sc.ID },
			OnAddKeyframe:     func() { addKFHits++ },
			OnNudgeSelectedKF: func(d float64) { nudgeDelta += d },
		})
	}, 1100, 260)
	defer tester.Close()
	tester.Frame()

	for _, lbl := range []string{
		"video-play-btn",
		"video-step-fwd-btn",
		"video-tl-zoom-in",
		"video-rate-btn",
		"video-loop-btn",
		"video-scene-sc-2",
		"video-add-keyframe",
		"video-kf-inc",
	} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
	}
	if playHits != 1 || stepDelta != 1 || zoomInHits != 1 || rateHits != 1 || loopHits != 1 || selectedScene != "sc-2" || addKFHits != 1 || nudgeDelta != 0.1 {
		t.Fatalf("unexpected callback results: play=%d step=%d zoom=%d rate=%d loop=%d scene=%q addKF=%d nudge=%v",
			playHits, stepDelta, zoomInHits, rateHits, loopHits, selectedScene, addKFHits, nudgeDelta)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestInspectorPanelTabsNodeSelectionAndSteppers(t *testing.T) {
	activeTab := myui.NewSignal("inspector")
	searchSig := myui.NewSignal("")
	fillSig := myui.NewSignal("#7B5CE8")
	textSig := myui.NewSignal("Hero Title")

	var selectedNode, appliedFill, appliedText string
	var stepXDelta, seekSecs float64
	evalHits := 0

	rows := []video.InspectorOutlineRow{
		{ID: "root", Kind: "group", Summary: "1280x720", Depth: 0, X: 0, Y: 0, W: 1280, H: 720, Opacity: 1.0},
		{ID: "title", Kind: "txt", Summary: "Hero Title", Depth: 1, X: 40, Y: 80, W: 400, H: 60, Opacity: 0.9, FillHex: "#7B5CE8", TextOrLabel: "Hero Title"},
	}

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			video.InspectorPanel(design.LightPalette, video.InspectorProps{
				ActiveTab:      activeTab.Get(),
				OnSelectTab:    func(next string) { activeTab.Set(next) },
				OutlineSearch:  searchSig,
				PropFillInput:  fillSig,
				PropTextInput:  textSig,
				ReadRows:       func() []video.InspectorOutlineRow { return rows },
				SelectedNodeID: "title",
				OnSelectNode:   func(row video.InspectorOutlineRow) { selectedNode = row.ID },
				OnStepX:        func(_ video.InspectorOutlineRow, delta float64) { stepXDelta += delta },
				OnApplyFill:    func(_ video.InspectorOutlineRow, hex string) { appliedFill = hex },
				OnApplyText:    func(_ video.InspectorOutlineRow, text string) { appliedText = text },
				ActiveFile:     "scenes/main.js",
				ScriptLang:     "javascript",
				ActiveScript:   "export default { duration: 4 };",
				OnEvaluateScript: func() {
					evalHits++
				},
				ExportDigest: "abcdef0123456789deadbeef",
				ExportBytes:  4096,
				ActivityLogs: []video.InspectorActivityEntry{
					{Message: "Evaluated scene", AtSecs: 1.25},
				},
				OnSeekActivity: func(atSecs float64) { seekSecs = atSecs },
			})
		})
	}, 360, 760)
	defer tester.Close()
	tester.Frame()

	for _, lbl := range []string{"motion-node-root", "video-prop-x-inc", "video-prop-apply-fill", "video-prop-apply-text"} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
	}
	if selectedNode != "root" || stepXDelta != 1 || appliedFill != "#7B5CE8" || appliedText != "Hero Title" {
		t.Fatalf("unexpected inspector callbacks: node=%q dx=%v fill=%q text=%q", selectedNode, stepXDelta, appliedFill, appliedText)
	}

	if err := tester.Click("Motion Script"); err != nil {
		t.Fatalf("click Motion Script: %v", err)
	}
	tester.Frame()
	if err := tester.Click("video-eval-script"); err != nil {
		t.Fatalf("click video-eval-script: %v", err)
	}
	if evalHits != 1 {
		t.Fatalf("expected evalHits=1, got %d", evalHits)
	}

	if err := tester.Click("Motion Activity"); err != nil {
		t.Fatalf("click Motion Activity: %v", err)
	}
	tester.Frame()
	if err := tester.Click("video-activity-0"); err != nil {
		t.Fatalf("click video-activity-0: %v", err)
	}
	if seekSecs != 1.25 {
		t.Fatalf("expected seekSecs=1.25, got %v", seekSecs)
	}
	if u := tester.Untracked(); len(u) > 0 {
		t.Fatalf("unexpected untracked reads: %v", u)
	}
	if s := tester.StaticEffects(); len(s) > 0 {
		t.Fatalf("unexpected static effects: %v", s)
	}
}

func TestViewportAndProportionalTimelineMath(t *testing.T) {
	// Dynamic aspect-fit fills container cleanly instead of fixed 640x360.
	fit := video.ComputePictureRect(myui.Rect{X: 0, Y: 0, W: 1000, H: 600}, 1920, 1080, "fit", 0, 0)
	if fit.W < 950 || fit.H < 530 {
		t.Fatalf("expected responsive fit rect near 968x544, got %.0fx%.0f", fit.W, fit.H)
	}
	fill := video.ComputePictureRect(myui.Rect{X: 0, Y: 0, W: 1000, H: 600}, 1920, 1080, "fill", 0, 0)
	if fill.H < 600 || fill.W < 1000 {
		t.Fatalf("expected fill rect to cover 1000x600, got %.0fx%.0f", fill.W, fill.H)
	}

	// Hit-testing ignores full-page root and picks smallest area child.
	items := []motion.OutlineItem{
		{ID: "root", Kind: "group", Depth: 0, X: 0, Y: 0, W: 1920, H: 1080},
		{ID: "card", Kind: "rect", Depth: 1, X: 100, Y: 100, W: 600, H: 400},
		{ID: "badge", Kind: "rect", Depth: 2, X: 140, Y: 140, W: 120, H: 40},
	}
	hit := video.HitTestOutlineNode(items, 1920, 1080, 180, 160)
	if hit == nil || hit.ID != "badge" {
		t.Fatalf("expected hit badge, got %+v", hit)
	}

	// Adaptive ruler step, scene row packing, dB loudness, and 6pt magnetic snap.
	if step := video.RulerStep(550, 1000, 100); step != 60 {
		t.Fatalf("expected 60s ruler step for 550s over 1000px, got %.2f", step)
	}
	rows, nRows := video.PackSceneRows([]video.SceneTrack{
		{ID: "s1", StartSecs: 0, DurationSecs: 10},
		{ID: "s2", StartSecs: 10, DurationSecs: 10},
		{ID: "ov", StartSecs: 0, DurationSecs: 20},
	})
	if nRows != 2 || rows[0] != 0 || rows[1] != 0 || rows[2] != 1 {
		t.Fatalf("unexpected packed rows=%v nRows=%d", rows, nRows)
	}
	if lv := video.DBLevel(1.0); lv < 0.99 {
		t.Fatalf("expected DBLevel(1.0)=1.0, got %.3f", lv)
	}
	if lv := video.DBLevel(0.0); lv != 0 {
		t.Fatalf("expected DBLevel(0.0)=0.0, got %.3f", lv)
	}
	snapped, ok := video.SnapTimelineSecs(10.03, []video.SceneTrack{{ID: "s2", StartSecs: 10, DurationSecs: 10}}, nil, 100, 1000, 6)
	if !ok || snapped != 10 {
		t.Fatalf("expected magnetic snap to 10.0, got %.3f ok=%v", snapped, ok)
	}
	if got := video.AspectLabel(1920, 1080); got != "16:9" {
		t.Fatalf("expected 16:9 aspect, got %q", got)
	}
}

func TestTimelineLeftClickMovesPlayhead(t *testing.T) {
	p := design.LightPalette
	var dragged, ended []float64
	tester := myui.NewTester(func() {
		video.TimelineBar(p, video.TimelineBarProps{
			Initial: video.TimelineLiveState{
				CurrentTime:  0,
				DurationSecs: 20.0,
				FPS:          60,
				TimelineZoom: 1.0,
				Scenes: []video.SceneTrack{
					{ID: "sc-main", Label: "flashreel", StartSecs: 0, DurationSecs: 20.0},
				},
				AudioTracks: []video.AudioTrack{
					{ID: "aud-1", Label: "Master", Peaks: []float32{0.2, 0.8, 0.5, 0.9}},
				},
			},
			OnSeekDrag: func(secs float64) { dragged = append(dragged, secs) },
			OnSeekEnd:  func(secs float64) { ended = append(ended, secs) },
		})
	}, 1000, 240)
	defer tester.Close()
	tester.Frame()

	r, ok := tester.Find("video-scrub-bar")
	if !ok {
		t.Fatal("video-scrub-bar not found")
	}
	targets := []struct {
		name           string
		pt             myui.Point
		minSec, maxSec float64
	}{
		{"ruler-50%", myui.Point{X: r.X + r.W*0.50, Y: r.Y + 12}, 8.0, 11.5},
		{"scenes-75%", myui.Point{X: r.X + r.W*0.75, Y: r.Y + 68}, 13.5, 16.5},
		{"audio-25%", myui.Point{X: r.X + r.W*0.25, Y: r.Y + 125}, 3.5, 6.5},
	}
	for i, tc := range targets {
		tester.ClickAt(tc.pt)
		if len(dragged) <= i || len(ended) <= i {
			t.Fatalf("%s: expected left-click to trigger OnSeekDrag & OnSeekEnd, got dragged=%v ended=%v", tc.name, dragged, ended)
		}
		got := ended[i]
		if got < tc.minSec || got > tc.maxSec {
			t.Fatalf("%s: playhead sought to %.2fs, want [%.1f, %.1f]", tc.name, got, tc.minSec, tc.maxSec)
		}
	}
}
