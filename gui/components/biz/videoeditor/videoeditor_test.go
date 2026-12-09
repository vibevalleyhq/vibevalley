package videoeditor_test

import (
	"testing"

	myui "github.com/egoist/mygo/ui"
	"vibevalley.dev/vibevalley/gui/components/biz/videoeditor"
	"vibevalley.dev/vibevalley/gui/design"
	"vibevalley.dev/vibevalley/kit/dolly"
)

func TestTimelineStatePureKeyframeAndSeekOperations(t *testing.T) {
	st := &videoeditor.TimelineState{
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

	spec := &dolly.DollySceneSpec{Root: dolly.DollyNode{ID: "root"}}
	st.SyncDollyTracks(spec)
	if len(spec.Tracks) != 1 || len(spec.Tracks[0].Keyframes) != 2 {
		t.Fatalf("expected SyncDollyTracks to populate 1 scale track with 2 keyframes, got %+v", spec.Tracks)
	}
	if !st.RemoveSelectedKeyframe() || len(st.Keyframes) != 1 {
		t.Fatalf("expected RemoveSelectedKeyframe to remove kf1")
	}
}

func TestPropStepperClickCallbacks(t *testing.T) {
	val := 10.0
	tester := myui.NewTester(func() {
		videoeditor.PropStepper(design.LightPalette, videoeditor.PropStepperProps{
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
		videoeditor.TimelineBar(design.LightPalette, videoeditor.TimelineBarProps{
			CurrentTime:  1.0,
			DurationSecs: 8.0,
			FPS:          30,
			PlaybackRate: 1.0,
			TimelineZoom: 1.0,
			SelectedKFID: "kf-1",
			Scenes: []videoeditor.SceneTrack{
				{ID: "sc-1", Label: "Intro", StartSecs: 0, DurationSecs: 4},
				{ID: "sc-2", Label: "Demo", StartSecs: 4, DurationSecs: 4},
			},
			AudioTracks: []videoeditor.AudioTrack{
				{ID: "aud-1", Label: "BGM", Gain: 0.8},
			},
			Keyframes: []videoeditor.KeyframeItem{
				{ID: "kf-1", Track: "camera.zoom", TimeSecs: 1.0, Value: 1.0},
			},
			OnTogglePlay:      func() { playHits++ },
			OnStepFrame:       func(d int) { stepDelta += d },
			OnZoomIn:          func() { zoomInHits++ },
			OnCycleRate:       func() { rateHits++ },
			OnToggleLoop:      func() { loopHits++ },
			OnSelectScene:     func(sc videoeditor.SceneTrack) { selectedScene = sc.ID },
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

	rows := []videoeditor.InspectorOutlineRow{
		{ID: "root", Kind: "group", Summary: "1280x720", Depth: 0, X: 0, Y: 0, W: 1280, H: 720, Opacity: 1.0},
		{ID: "title", Kind: "txt", Summary: "Hero Title", Depth: 1, X: 40, Y: 80, W: 400, H: 60, Opacity: 0.9, FillHex: "#7B5CE8", TextOrLabel: "Hero Title"},
	}

	tester := myui.NewTester(func() {
		myui.Dynamic(func() {
			videoeditor.InspectorPanel(design.LightPalette, videoeditor.InspectorProps{
				ActiveTab:      activeTab.Get(),
				OnSelectTab:    func(next string) { activeTab.Set(next) },
				OutlineSearch:  searchSig,
				PropFillInput:  fillSig,
				PropTextInput:  textSig,
				ReadRows:       func() []videoeditor.InspectorOutlineRow { return rows },
				SelectedNodeID: "title",
				OnSelectNode:   func(row videoeditor.InspectorOutlineRow) { selectedNode = row.ID },
				OnStepX:        func(_ videoeditor.InspectorOutlineRow, delta float64) { stepXDelta += delta },
				OnApplyFill:    func(_ videoeditor.InspectorOutlineRow, hex string) { appliedFill = hex },
				OnApplyText:    func(_ videoeditor.InspectorOutlineRow, text string) { appliedText = text },
				ActiveFile:     "scenes/main.js",
				ScriptLang:     "javascript",
				ActiveScript:   "export default { duration: 4 };",
				OnEvaluateScript: func() {
					evalHits++
				},
				ExportDigest: "abcdef0123456789deadbeef",
				ExportBytes:  4096,
				ActivityLogs: []videoeditor.InspectorActivityEntry{
					{Message: "Evaluated scene", AtSecs: 1.25},
				},
				OnSeekActivity: func(atSecs float64) { seekSecs = atSecs },
			})
		})
	}, 360, 760)
	defer tester.Close()
	tester.Frame()

	for _, lbl := range []string{"dolly-node-root", "video-prop-x-inc", "video-prop-apply-fill", "video-prop-apply-text"} {
		if err := tester.Click(lbl); err != nil {
			t.Fatalf("click %s: %v", lbl, err)
		}
	}
	if selectedNode != "root" || stepXDelta != 1 || appliedFill != "#7B5CE8" || appliedText != "Hero Title" {
		t.Fatalf("unexpected inspector callbacks: node=%q dx=%v fill=%q text=%q", selectedNode, stepXDelta, appliedFill, appliedText)
	}

	if err := tester.Click("Dolly Script"); err != nil {
		t.Fatalf("click Dolly Script: %v", err)
	}
	tester.Frame()
	if err := tester.Click("video-eval-script"); err != nil {
		t.Fatalf("click video-eval-script: %v", err)
	}
	if evalHits != 1 {
		t.Fatalf("expected evalHits=1, got %d", evalHits)
	}

	if err := tester.Click("Dolly Activity"); err != nil {
		t.Fatalf("click Dolly Activity: %v", err)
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
